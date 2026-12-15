package com.orbit.hadoop.worker;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.annotation.JsonProperty;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.config.WorkerProperties;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.model.EnrollmentResponse;
import com.orbit.hadoop.model.JobResult;
import com.orbit.hadoop.model.WorkerInfo;
import com.orbit.hadoop.model.WorkerJob;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.stereotype.Component;

import java.io.IOException;
import java.net.URI;
import java.net.URLEncoder;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Optional;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

@Component
public class ControlPlaneClient {

    private static final int MAX_RESPONSE_BYTES = 2 * 1024 * 1024;

    private final HttpClient httpClient;
    private final ObjectMapper mapper;
    private final URI server;
    private final Duration requestTimeout;

    @Autowired
    public ControlPlaneClient(WorkerProperties properties, ObjectMapper mapper) {
        this(properties, mapper, HttpClient.newBuilder()
                .connectTimeout(properties.getConnectTimeout())
                .followRedirects(HttpClient.Redirect.NEVER)
                .build(), normalizeServer(properties.getServer()));
    }

    ControlPlaneClient(WorkerProperties properties, ObjectMapper mapper, HttpClient httpClient, URI server) {
        this.httpClient = httpClient;
        this.mapper = mapper;
        this.server = server;
        this.requestTimeout = properties.getRequestTimeout();
    }

    public EnrollmentResponse enroll(String enrollmentToken, String name, List<String> capabilities,
                                     WorkerInfo info) {
        Map<String, Object> body = new LinkedHashMap<>();
        body.put("enrollment_token", enrollmentToken);
        body.put("name", name);
        body.put("capabilities", capabilities);
        body.put("version", info.version());
        body.put("hostname", info.hostname());
        body.put("os", info.os());
        body.put("arch", info.arch());
        if (info.platform() != null && !info.platform().isBlank()) {
            body.put("platform", info.platform());
        }
        Response response = send("POST", "/api/worker/enroll", null, body);
        requireStatus(response, "enroll", 200);
        EnrollmentResponse enrollment = readBody(response, EnrollmentResponse.class, "enroll");
        if (enrollment.workerId() == null || enrollment.workerId().isBlank()
                || enrollment.workerToken() == null || enrollment.workerToken().isBlank()) {
            throw new ControlPlaneException("control plane returned incomplete enrollment credentials", 200, false);
        }
        return enrollment;
    }

    public void heartbeat(String workerToken, WorkerInfo info) {
        Response response = send("POST", "/api/worker/heartbeat", workerToken, info);
        requireStatus(response, "heartbeat", 200);
    }

    public Optional<WorkerJob> nextJob(String workerToken) {
        Response response = send("GET", "/api/worker/jobs/next", workerToken, null);
        if (response.statusCode() == 204) {
            if (!response.body().isEmpty()) {
                throw new ControlPlaneException("control plane returned a body with no-job status", 204, false);
            }
            return Optional.empty();
        }
        requireStatus(response, "next job", 200);
        return Optional.of(readBody(response, WorkerJob.class, "next job"));
    }

    public boolean reportProgress(String workerToken, String jobId, JobProgress.Snapshot snapshot) {
        if (jobId == null || jobId.isBlank() || snapshot == null) {
            throw new ControlPlaneException("job id and progress are required", 0, false);
        }
        Map<String, Object> body = new LinkedHashMap<>();
        body.put("dispatch_token", snapshot.dispatchToken());
        body.put("processed", snapshot.processed());
        body.put("deleted", snapshot.deleted());
        body.put("failed", snapshot.failed());
        body.put("total_estimate", snapshot.totalEstimate());
        body.put("message", snapshot.message());
        String encodedId = URLEncoder.encode(jobId, StandardCharsets.UTF_8).replace("+", "%20");
        Response response = send("PATCH", "/api/worker/jobs/" + encodedId + "/progress", workerToken, body);
        requireStatus(response, "report progress", 200);
        ProgressResponse progress = readBody(response, ProgressResponse.class, "progress");
        return progress.cancelRequested();
    }

    public void submitResult(String workerToken, String jobId, JobResult result) {
        if (jobId == null || jobId.isBlank()) {
            throw new ControlPlaneException("job id is required for result submission", 0, false);
        }
        String encodedId = URLEncoder.encode(jobId, StandardCharsets.UTF_8).replace("+", "%20");
        Response response = send("POST", "/api/worker/jobs/" + encodedId + "/result",
                workerToken, result);
        requireStatus(response, "submit result", 200);
    }

    private Response send(String method, String path, String workerToken, Object body) {
        if (workerToken != null && workerToken.isBlank()) {
            throw new ControlPlaneException("worker token must not be blank", 0, false);
        }
        URI uri = URI.create(server.toString() + "/" + (path.startsWith("/") ? path.substring(1) : path));
        HttpRequest.Builder builder = HttpRequest.newBuilder(uri)
                .timeout(requestTimeout)
                .header("Accept", "application/json");
        if (workerToken != null) {
            builder.header("X-Worker-Token", workerToken);
        }
        if (body != null) {
            try {
                builder.header("Content-Type", "application/json");
                builder.method(method, HttpRequest.BodyPublishers.ofByteArray(mapper.writeValueAsBytes(body)));
            } catch (IOException e) {
                throw new ControlPlaneException("worker could not encode a control plane request", 0, false, e);
            }
        } else {
            builder.GET();
        }
        try {
            HttpResponse<byte[]> response = httpClient.sendAsync(builder.build(), HttpResponse.BodyHandlers.ofByteArray())
                    .get(requestTimeout.toMillis(), TimeUnit.MILLISECONDS);
            byte[] bytes = response.body();
            if (bytes.length > MAX_RESPONSE_BYTES) {
                throw new ControlPlaneException("control plane response exceeded the worker size limit",
                        response.statusCode(), false);
            }
            return new Response(response.statusCode(), new String(bytes, StandardCharsets.UTF_8));
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new ControlPlaneException("worker interrupted while contacting the control plane", 0, false, e);
        } catch (TimeoutException e) {
            throw new ControlPlaneException("control plane request timed out", 0, true, e);
        } catch (ExecutionException e) {
            throw new ControlPlaneException("worker could not contact the control plane", 0, true, e);
        }
    }

    private <T> T readBody(Response response, Class<T> type, String operation) {
        if (response.body() == null || response.body().isBlank()) {
            throw new ControlPlaneException("control plane returned an empty " + operation + " response",
                    response.statusCode(), false);
        }
        try {
            T value = mapper.readValue(response.body(), type);
            if (value == null) {
                throw new ControlPlaneException("control plane returned an empty " + operation + " response",
                        response.statusCode(), false);
            }
            return value;
        } catch (IOException e) {
            throw new ControlPlaneException("control plane returned invalid JSON for " + operation,
                    response.statusCode(), false, e);
        }
    }

    private static void requireStatus(Response response, String operation, int expected) {
        if (response.statusCode() == expected) {
            return;
        }
        int status = response.statusCode();
        boolean retryable = status == 408 || status == 425 || status == 429 || status >= 500;
        String message = "control plane rejected " + operation + " with HTTP " + status;
        if (status == 401 || status == 403) {
            message = "control plane rejected worker credentials during " + operation;
        }
        throw new ControlPlaneException(message, status, retryable);
    }

    static URI normalizeServer(String value) {
        if (value == null || value.isBlank()) {
            throw new IllegalArgumentException("ORBIT_WORKER_SERVER is required");
        }
        final URI uri;
        try {
            uri = URI.create(value.trim());
        } catch (IllegalArgumentException e) {
            throw new IllegalArgumentException("ORBIT_WORKER_SERVER must be an HTTP(S) URL");
        }
        String scheme = uri.getScheme() == null ? "" : uri.getScheme().toLowerCase(Locale.ROOT);
        if ((!"http".equals(scheme) && !"https".equals(scheme)) || uri.getHost() == null
                || uri.getUserInfo() != null || uri.getQuery() != null || uri.getFragment() != null) {
            throw new IllegalArgumentException("ORBIT_WORKER_SERVER must be an HTTP(S) URL without credentials or query");
        }
        String path = uri.getPath();
        while (path != null && path.endsWith("/")) {
            path = path.substring(0, path.length() - 1);
        }
        try {
            return new URI(scheme, null, uri.getHost(), uri.getPort(), path, null, null);
        } catch (Exception e) {
            throw new IllegalArgumentException("ORBIT_WORKER_SERVER must be a valid HTTP(S) URL", e);
        }
    }

    @JsonIgnoreProperties(ignoreUnknown = true)
    private record ProgressResponse(@JsonProperty("cancel_requested") boolean cancelRequested) {
    }

    private record Response(int statusCode, String body) {
    }
}
