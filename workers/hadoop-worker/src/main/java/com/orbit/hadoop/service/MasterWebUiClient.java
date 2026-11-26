package com.orbit.hadoop.service;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.config.KuduProperties;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.model.ClusterConfig;
import com.orbit.hadoop.service.MasterPageParser.MasterRow;
import com.orbit.hadoop.service.MasterPageParser.TableStatsRow;
import com.orbit.hadoop.service.MasterPageParser.TabletServerSnapshot;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * 读取 Kudu master Web UI 的 HTML 与 metrics；探测失败时降级，不影响 Kudu RPC 主路径。
 */
public class MasterWebUiClient {

    private static final Logger log = LoggerFactory.getLogger(MasterWebUiClient.class);
    private static final long SNAPSHOT_TTL_MS = 5000;
    private static final long TOTAL_BUDGET_MS = 7000;

    private final KuduProperties props;
    private final ClusterConfig config;
    private final KuduConnectionManager connection;
    private final ObjectMapper mapper;
    private final HttpClient http;
    private volatile Snapshot cached;
    private volatile long cachedAt;

    public MasterWebUiClient(ClusterConfig config, KuduConnectionManager connection,
                             KuduProperties props, ObjectMapper mapper) {
        this.config = config;
        this.connection = connection;
        this.props = props;
        this.mapper = mapper;
        this.http = HttpClient.newBuilder()
                .connectTimeout(Duration.ofMillis(props.getWebUi().getConnectTimeoutMs()))
                .followRedirects(HttpClient.Redirect.NORMAL)
                .build();
    }

    public record Snapshot(boolean available, String leaderWebUrl, List<MasterRow> masters,
                           TabletServerSnapshot tabletServers, Map<String, TableStatsRow> tableStats,
                           String error) {

        public static Snapshot unavailable(String error) {
            return new Snapshot(false, null, List.of(), null, Map.of(), error);
        }
    }

    public Snapshot snapshot() {
        if (!config.webUi(props.getWebUi().isEnabled())) {
            return Snapshot.unavailable("Kudu master Web UI is disabled for this cluster");
        }
        Snapshot local = cached;
        if (local != null && System.currentTimeMillis() - cachedAt < SNAPSHOT_TTL_MS) {
            return local;
        }
        synchronized (this) {
            if (cached != null && System.currentTimeMillis() - cachedAt < SNAPSHOT_TTL_MS) {
                return cached;
            }
            Snapshot fresh = load();
            cached = fresh;
            cachedAt = System.currentTimeMillis();
            return fresh;
        }
    }

    public Map<String, TableStatsRow> tableStats() {
        return snapshot().tableStats();
    }

    private Snapshot load() {
        long started = System.currentTimeMillis();
        List<String> candidates = candidates();
        if (candidates.isEmpty()) {
            return Snapshot.unavailable("no Kudu master Web UI address is available");
        }
        String lastError = null;
        String base = null;
        List<MasterRow> masters = List.of();
        for (String candidate : candidates) {
            if (System.currentTimeMillis() - started > TOTAL_BUDGET_MS) {
                lastError = "Kudu master Web UI probe timed out";
                break;
            }
            try {
                List<MasterRow> parsed = MasterPageParser.parseMasters(get(candidate + "/masters"));
                if (!parsed.isEmpty()) {
                    base = candidate;
                    masters = parsed;
                    break;
                }
                lastError = "unable to parse the Kudu /masters page";
            } catch (Exception e) {
                lastError = shortMessage(e);
            }
        }
        if (base == null) {
            return Snapshot.unavailable(lastError == null ? "Kudu master Web UI is unavailable" : lastError);
        }

        String scheme = config.webUiScheme(props.getWebUi().getScheme());
        String leaderUrl = base;
        for (MasterRow master : masters) {
            if ("LEADER".equalsIgnoreCase(master.role()) && master.httpAddress() != null) {
                leaderUrl = scheme + "://" + master.httpAddress();
                break;
            }
        }

        TabletServerSnapshot tabletServers = null;
        try {
            tabletServers = MasterPageParser.parseTabletServers(get(leaderUrl + "/tablet-servers"));
        } catch (Exception e) {
            log.debug("failed to read Kudu tablet servers: {}", shortMessage(e));
        }

        Map<String, TableStatsRow> stats = new LinkedHashMap<>();
        try {
            stats = MasterPageParser.parseTableMetrics(get(leaderUrl + "/metrics?raw"), mapper);
        } catch (Exception e) {
            log.debug("failed to read Kudu table metrics: {}", shortMessage(e));
        }
        return new Snapshot(true, leaderUrl, masters, tabletServers, stats, null);
    }

    private List<String> candidates() {
        String scheme = config.webUiScheme(props.getWebUi().getScheme());
        List<String> result = new ArrayList<>();
        for (String raw : config.webUiBaseUrls(props.getWebUi().getBaseUrls())) {
            if (raw == null || raw.isBlank()) {
                continue;
            }
            String url = raw.trim();
            if (!url.startsWith("http://") && !url.startsWith("https://")) {
                url = scheme + "://" + url;
            }
            while (url.endsWith("/")) {
                url = url.substring(0, url.length() - 1);
            }
            result.add(url);
        }
        for (String master : KuduConnectionManager.normalize(connection.masters())) {
            int separator = master.lastIndexOf(':');
            String host = master.substring(0, separator);
            int port;
            try {
                port = Integer.parseInt(master.substring(separator + 1));
            } catch (NumberFormatException e) {
                continue;
            }
            String url = scheme + "://" + host + ":"
                    + (port + config.webUiPortOffset(props.getWebUi().getPortOffset()));
            if (!result.contains(url)) {
                result.add(url);
            }
        }
        return result;
    }

    private String get(String url) throws Exception {
        HttpRequest request = HttpRequest.newBuilder(URI.create(url))
                .timeout(Duration.ofMillis(props.getWebUi().getReadTimeoutMs()))
                .header("Accept", "text/html,application/json;q=0.9,*/*;q=0.8")
                .GET()
                .build();
        HttpResponse<String> response = http.send(request, HttpResponse.BodyHandlers.ofString(StandardCharsets.UTF_8));
        if (response.statusCode() != 200) {
            throw new IllegalStateException("Kudu Web UI returned HTTP " + response.statusCode());
        }
        return response.body();
    }

    private static String shortMessage(Throwable throwable) {
        Throwable cause = throwable;
        while (cause.getCause() != null && cause.getCause() != cause) {
            cause = cause.getCause();
        }
        String message = cause.getMessage();
        if (message == null || message.isBlank()) {
            message = cause.getClass().getSimpleName();
        }
        String normalized = message.replace('\r', ' ').replace('\n', ' ').trim();
        return normalized.length() > 160 ? normalized.substring(0, 160) : normalized;
    }
}
