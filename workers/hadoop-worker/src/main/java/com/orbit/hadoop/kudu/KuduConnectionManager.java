package com.orbit.hadoop.kudu;

import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.client.KuduClient;
import org.apache.kudu.client.KuduTable;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.net.InetSocketAddress;
import java.net.Socket;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;

/**
 * 单个作业集群的连接持有者：懒建连、表对象缓存。
 * KuduClient / KuduTable 线程安全；KuduSession 的非线程安全语义由 KuduSessionTemplate 隔离。
 */
public class KuduConnectionManager {

    private static final Logger log = LoggerFactory.getLogger(KuduConnectionManager.class);
    private static final int TCP_PROBE_TIMEOUT_MS = 1500;

    private final String masters;
    private final int operationTimeoutMs;
    private final int adminTimeoutMs;
    private final int connectTimeoutMs;
    private final Map<String, KuduTable> tableCache = new ConcurrentHashMap<>();
    private volatile Conn current;

    public KuduConnectionManager(String masters, int operationTimeoutMs, int adminTimeoutMs, int connectTimeoutMs) {
        if (operationTimeoutMs <= 0 || adminTimeoutMs <= 0 || connectTimeoutMs <= 0) {
            throw WorkerException.badRequest("Kudu timeouts must be positive");
        }
        this.masters = masters;
        this.operationTimeoutMs = operationTimeoutMs;
        this.adminTimeoutMs = adminTimeoutMs;
        this.connectTimeoutMs = connectTimeoutMs;
    }

    public Conn conn() {
        Conn local = current;
        if (local == null) {
            synchronized (this) {
                local = current;
                if (local == null) {
                    local = build();
                    current = local;
                    log.info("kudu client created for {} master address(es)", local.masters().split(",").length);
                }
            }
        }
        return local;
    }

    public KuduClient client() {
        return conn().client();
    }

    public String masters() {
        return masters;
    }

    public int operationTimeoutMs() {
        return operationTimeoutMs;
    }

    public KuduTable table(String name) {
        KuduTable cached = tableCache.get(name);
        if (cached != null) {
            return cached;
        }
        try {
            KuduTable table = client().openTable(name);
            tableCache.put(name, table);
            return table;
        } catch (Exception e) {
            throw KuduErrors.translate(e, "open table " + name);
        }
    }

    public void invalidate(String name) {
        if (name != null) {
            tableCache.remove(name);
        }
    }

    public void invalidateAll() {
        tableCache.clear();
    }

    public boolean tableExists(String name) {
        try {
            return client().tableExists(name);
        } catch (Exception e) {
            throw KuduErrors.translate(e, "check table " + name);
        }
    }

    public List<String> listTables() {
        try {
            return new ArrayList<>(client().getTablesList().getTablesList());
        } catch (Exception e) {
            throw KuduErrors.translate(e, "list tables");
        }
    }

    private Conn build() {
        List<String> normalized = normalize(masters);
        if (normalized.isEmpty()) {
            throw WorkerException.badRequest("Kudu masters must use host:port[,host:port] format");
        }
        if (!tcpReachable(normalized, TCP_PROBE_TIMEOUT_MS)) {
            throw WorkerException.unavailable("Kudu master addresses are unreachable", null);
        }
        KuduClient client = builder(String.join(",", normalized));
        try {
            client.getTablesList();
        } catch (Exception e) {
            try {
                client.close();
            } catch (Exception closeFailure) {
                log.debug("failed to close kudu probe client: {}", closeFailure.getMessage());
            }
            throw KuduErrors.translate(e, "connect to Kudu");
        }
        return new Conn(client, String.join(",", normalized), System.currentTimeMillis());
    }

    public static ProbeResult probe(String masters, int operationTimeoutMs, int adminTimeoutMs,
                                    int connectTimeoutMs) {
        long started = System.currentTimeMillis();
        List<String> normalized = normalize(masters);
        if (normalized.isEmpty()) {
            return new ProbeResult(false, -1, 0, "Kudu masters must use host:port[,host:port] format");
        }
        if (!tcpReachable(normalized, TCP_PROBE_TIMEOUT_MS)) {
            return new ProbeResult(false, -1, System.currentTimeMillis() - started,
                    "Kudu master addresses are unreachable");
        }
        try (KuduClient probeClient = new KuduClient.KuduClientBuilder(String.join(",", normalized))
                .defaultOperationTimeoutMs(operationTimeoutMs)
                .defaultAdminOperationTimeoutMs(adminTimeoutMs)
                .connectionNegotiationTimeoutMs(connectTimeoutMs)
                .build()) {
            int tables = probeClient.getTablesList().getTablesList().size();
            return new ProbeResult(true, tables, System.currentTimeMillis() - started, null);
        } catch (Exception e) {
            if (e instanceof InterruptedException) {
                Thread.currentThread().interrupt();
            }
            WorkerException translated = KuduErrors.translate(e, "probe Kudu cluster");
            return new ProbeResult(false, -1, System.currentTimeMillis() - started, translated.getMessage());
        }
    }

    private static boolean tcpReachable(List<String> addresses, int timeoutMs) {
        for (String address : addresses) {
            int separator = address.lastIndexOf(':');
            if (separator <= 0) {
                continue;
            }
            String host = address.substring(0, separator);
            int port;
            try {
                port = Integer.parseInt(address.substring(separator + 1));
            } catch (NumberFormatException e) {
                continue;
            }
            try (Socket socket = new Socket()) {
                socket.connect(new InetSocketAddress(host, port), timeoutMs);
                return true;
            } catch (Exception e) {
                log.trace("kudu tcp probe failed for a candidate master: {}", e.getMessage());
            }
        }
        return false;
    }

    private KuduClient builder(String masters) {
        return new KuduClient.KuduClientBuilder(masters)
                .defaultOperationTimeoutMs(operationTimeoutMs)
                .defaultAdminOperationTimeoutMs(adminTimeoutMs)
                .connectionNegotiationTimeoutMs(connectTimeoutMs)
                .build();
    }

    public static List<String> normalize(String masters) {
        List<String> result = new ArrayList<>();
        if (masters == null) {
            return result;
        }
        for (String raw : masters.split("[,;\\s]+")) {
            String item = raw.trim();
            if (item.isEmpty()) {
                continue;
            }
            int separator = item.lastIndexOf(':');
            if (separator <= 0 || separator == item.length() - 1) {
                continue;
            }
            try {
                int port = Integer.parseInt(item.substring(separator + 1));
                if (port <= 0 || port > 65535) {
                    continue;
                }
            } catch (NumberFormatException e) {
                continue;
            }
            result.add(item);
        }
        return result;
    }

    public void shutdown() {
        Conn local = current;
        current = null;
        invalidateAll();
        if (local != null) {
            try {
                local.client().close();
            } catch (Exception e) {
                log.warn("failed to close kudu client: {}", e.getMessage());
            }
        }
    }

    public record Conn(KuduClient client, String masters, long createdAt) {
    }

    public record ProbeResult(boolean ok, int tableCount, long elapsedMs, String error) {
    }
}
