package com.orbit.hadoop.worker;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.config.WorkerProperties;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.model.EnrollmentResponse;
import com.orbit.hadoop.model.JobResult;
import com.orbit.hadoop.model.WorkerInfo;
import com.orbit.hadoop.model.WorkerJob;
import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.io.IOException;
import java.net.InetSocketAddress;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.List;
import java.util.Map;
import java.util.concurrent.atomic.AtomicReference;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class ControlPlaneClientTest {

    private final ObjectMapper mapper = new ObjectMapper();
    private HttpServer server;
    private ControlPlaneClient client;
    private WorkerProperties properties;

    @BeforeEach
    void setUp() throws IOException {
        server = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
        server.start();
        properties = new WorkerProperties();
        properties.setServer("http://127.0.0.1:" + server.getAddress().getPort() + "/base/");
        properties.setConnectTimeout(Duration.ofSeconds(2));
        properties.setRequestTimeout(Duration.ofSeconds(2));
        client = new ControlPlaneClient(properties, mapper);
    }

    @AfterEach
    void tearDown() {
        server.stop(0);
    }

    @Test
    void enrollSendsRequiredEnvelopeAndReadsCredentials() {
        AtomicReference<JsonNode> body = new AtomicReference<>();
        AtomicReference<String> contentType = new AtomicReference<>();
        server.createContext("/base/api/worker/enroll", exchange -> {
            body.set(readJson(exchange));
            contentType.set(exchange.getRequestHeaders().getFirst("Content-Type"));
            assertEquals("POST", exchange.getRequestMethod());
            assertEquals("application/json", exchange.getRequestHeaders().getFirst("Accept"));
            assertNull(exchange.getRequestHeaders().getFirst("X-Worker-Token"));
            respond(exchange, 200, "{\"worker_id\":7,\"worker_token\":\"worker-token\",\"server_time\":\"ignored\"}");
        });
        WorkerInfo info = new WorkerInfo("1.0.0", "host-1", "Linux", "amd64");

        EnrollmentResponse result = client.enroll("enroll-token", "worker-1", List.of("kudu"), info);

        assertEquals("7", result.workerId());
        assertEquals("worker-token", result.workerToken());
        assertEquals("application/json", contentType.get());
        assertEquals("enroll-token", body.get().get("enrollment_token").asText());
        assertEquals("worker-1", body.get().get("name").asText());
        assertEquals("kudu", body.get().get("capabilities").get(0).asText());
        assertEquals("1.0.0", body.get().get("version").asText());
        assertEquals("host-1", body.get().get("hostname").asText());
        assertEquals("Linux", body.get().get("os").asText());
        assertEquals("amd64", body.get().get("arch").asText());
    }

    @Test
    void heartbeatSendsTokenAndFlattenedWorkerInfo() {
        AtomicReference<JsonNode> body = new AtomicReference<>();
        server.createContext("/base/api/worker/heartbeat", exchange -> {
            assertEquals("worker-token", exchange.getRequestHeaders().getFirst("X-Worker-Token"));
            body.set(readJson(exchange));
            respond(exchange, 200, "{\"ok\":true}");
        });

        client.heartbeat("worker-token", new WorkerInfo("1.0.0", "host-1", "Linux", "amd64"));

        assertEquals(4, body.get().size());
        assertEquals("host-1", body.get().get("hostname").asText());
        assertFalse(body.get().has("worker_token"));
    }

    @Test
    void nextJobTreats204AsNoWork() {
        server.createContext("/base/api/worker/jobs/next", exchange -> {
            assertEquals("GET", exchange.getRequestMethod());
            assertEquals("worker-token", exchange.getRequestHeaders().getFirst("X-Worker-Token"));
            respond(exchange, 204, null);
        });

        assertTrue(client.nextJob("worker-token").isEmpty());
    }

    @Test
    void nextJobDeserializesExplicitClusterEnvelope() {
        server.createContext("/base/api/worker/jobs/next", exchange -> respond(exchange, 200, """
                {"id":"job-1","cluster_id":1,"operation":"kudu.tables.list",
                 "payload":{"cluster":{"id":1,"name":"demo","type":"kudu",
                   "config":{"masters":"master:7051"}},"request":{}},
                 "dispatch_token":"dispatch-1","expires_at":"2026-01-01T01:00:00Z"}
                """));

        WorkerJob job = client.nextJob("worker-token").orElseThrow();

        assertEquals("job-1", job.id());
        assertEquals(1L, job.clusterId());
        assertEquals("kudu.tables.list", job.operation());
        assertEquals("1", job.payload().cluster().id());
        assertEquals("master:7051", job.payload().cluster().config().masters());
        assertEquals("dispatch-1", job.dispatchToken());
        assertEquals("2026-01-01T01:00:00Z", job.expiresAt());
    }

    @Test
    void submitsResultWithDispatchToken() {
        AtomicReference<JsonNode> body = new AtomicReference<>();
        AtomicReference<String> path = new AtomicReference<>();
        server.createContext("/base/api/worker/jobs/job-1/result", exchange -> {
            path.set(exchange.getRequestURI().getRawPath());
            assertEquals("worker-token", exchange.getRequestHeaders().getFirst("X-Worker-Token"));
            body.set(readJson(exchange));
            respond(exchange, 200, "{\"ok\":true}");
        });

        client.submitResult("worker-token", "job-1", JobResult.success(Map.of("totalTables", 2), "dispatch-1"));

        assertEquals("/base/api/worker/jobs/job-1/result", path.get());
        assertEquals("success", body.get().get("status").asText());
        assertEquals("dispatch-1", body.get().get("dispatch_token").asText());
        assertEquals(2, body.get().get("result").get("totalTables").asInt());
        assertFalse(body.get().has("error"));
    }

    @Test
    void nextJobReadsOptionalTargetClusterWithoutBreakingOldEnvelope() {
        server.createContext("/base/api/worker/jobs/next", exchange -> respond(exchange, 200, """
                {"id":"job-1","cluster_id":1,"operation":"kudu.compare.run",
                 "payload":{"cluster":{"id":"1","name":"left","type":"kudu",
                   "config":{"masters":"left:7051"}},"request":{}},
                 "target_cluster":{"id":"2","name":"right","type":"kudu",
                   "config":{"masters":"right:7051"}},
                 "dispatch_token":"dispatch-1","expires_at":"2026-01-01T01:00:00Z"}
                """));

        WorkerJob job = client.nextJob("worker-token").orElseThrow();

        assertEquals("2", job.targetCluster().id());
        assertEquals("right:7051", job.targetCluster().config().masters());
    }

    @Test
    void progressUsesPatchAndReadsCancellationResponse() {
        AtomicReference<JsonNode> body = new AtomicReference<>();
        AtomicReference<String> path = new AtomicReference<>();
        server.createContext("/base/api/worker/jobs/", exchange -> {
            path.set(exchange.getRequestURI().getRawPath());
            assertEquals("PATCH", exchange.getRequestMethod());
            assertEquals("worker-token", exchange.getRequestHeaders().getFirst("X-Worker-Token"));
            body.set(readJson(exchange));
            respond(exchange, 200, "{\"cancel_requested\":true,\"ignored\":true}");
        });
        JobProgress progress = new JobProgress("job x", "dispatch-1");
        progress.addProcessed(12);
        progress.addDeleted(10);
        progress.addFailed(2);
        progress.totalEstimate(20);
        progress.message("deleting");

        assertTrue(client.reportProgress("worker-token", "job x", progress.snapshot()));

        assertEquals("/base/api/worker/jobs/job%20x/progress", path.get());
        assertEquals(6, body.get().size());
        assertEquals("dispatch-1", body.get().get("dispatch_token").asText());
        assertEquals(12, body.get().get("processed").asLong());
        assertEquals(10, body.get().get("deleted").asLong());
        assertEquals(2, body.get().get("failed").asLong());
        assertEquals(20, body.get().get("total_estimate").asLong());
        assertEquals("deleting", body.get().get("message").asText());
        assertFalse(body.get().has("job_id"));
    }

    @Test
    void serverFailuresAreRetryableAndDoNotExposeResponseBody() {
        server.createContext("/base/api/worker/jobs/next", exchange ->
                respond(exchange, 503, "database password=secret"));

        ControlPlaneException error = assertThrows(ControlPlaneException.class,
                () -> client.nextJob("worker-token"));

        assertEquals(503, error.getStatusCode());
        assertTrue(error.isRetryable());
        assertFalse(error.getMessage().contains("secret"));
    }

    @Test
    void authenticationFailuresAreNotRetryable() {
        server.createContext("/base/api/worker/heartbeat", exchange ->
                respond(exchange, 401, "invalid token detail"));

        ControlPlaneException error = assertThrows(ControlPlaneException.class,
                () -> client.heartbeat("worker-token", new WorkerInfo("1", "host", "Linux", "amd64")));

        assertEquals(401, error.getStatusCode());
        assertFalse(error.isRetryable());
        assertTrue(error.getMessage().contains("credentials"));
        assertFalse(error.getMessage().contains("invalid token detail"));
    }

    @Test
    void malformedJobResponseIsAProtocolFailure() {
        server.createContext("/base/api/worker/jobs/next", exchange -> respond(exchange, 200, "not-json"));

        ControlPlaneException error = assertThrows(ControlPlaneException.class,
                () -> client.nextJob("worker-token"));

        assertEquals(200, error.getStatusCode());
        assertFalse(error.isRetryable());
        assertTrue(error.getMessage().contains("invalid JSON"));
    }

    @Test
    void incompleteEnrollmentResponseIsRejected() {
        server.createContext("/base/api/worker/enroll", exchange ->
                respond(exchange, 200, "{\"worker_id\":7}"));

        ControlPlaneException error = assertThrows(ControlPlaneException.class,
                () -> client.enroll("enroll-token", "worker-1", List.of("kudu"),
                        new WorkerInfo("1", "host", "Linux", "amd64")));

        assertEquals(200, error.getStatusCode());
        assertFalse(error.isRetryable());
        assertTrue(error.getMessage().contains("incomplete"));
    }

    @Test
    void serverUrlMustBeHttpWithoutCredentialsOrQuery() {
        assertEquals(URI.create("http://localhost:8080/base"), ControlPlaneClient.normalizeServer(
                " http://localhost:8080/base/ "));
        assertThrows(IllegalArgumentException.class, () -> ControlPlaneClient.normalizeServer("file:///tmp/server"));
        assertThrows(IllegalArgumentException.class, () -> ControlPlaneClient.normalizeServer("http://user@localhost"));
        assertThrows(IllegalArgumentException.class, () -> ControlPlaneClient.normalizeServer("http://localhost?x=1"));
        assertThrows(IllegalArgumentException.class, () -> ControlPlaneClient.normalizeServer(null));
    }

    private static JsonNode readJson(HttpExchange exchange) throws IOException {
        return new ObjectMapper().readTree(exchange.getRequestBody().readAllBytes());
    }

    private static void respond(HttpExchange exchange, int status, String body) throws IOException {
        byte[] bytes = body == null ? new byte[0] : body.getBytes(StandardCharsets.UTF_8);
        exchange.getResponseHeaders().set("Content-Type", "application/json");
        exchange.sendResponseHeaders(status, status == 204 ? -1 : bytes.length);
        if (bytes.length > 0 && status != 204) {
            exchange.getResponseBody().write(bytes);
        }
        exchange.close();
    }
}
