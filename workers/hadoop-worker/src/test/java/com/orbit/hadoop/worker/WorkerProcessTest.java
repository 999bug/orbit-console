package com.orbit.hadoop.worker;

import com.orbit.hadoop.config.WorkerProperties;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.job.KuduJobHandler;
import com.orbit.hadoop.model.ClusterConnectionConfig;
import com.orbit.hadoop.model.EnrollmentResponse;
import com.orbit.hadoop.model.JobCluster;
import com.orbit.hadoop.model.JobResult;
import com.orbit.hadoop.model.WorkerInfo;
import com.orbit.hadoop.model.WorkerJob;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.ArgumentCaptor;
import org.mockito.InOrder;
import org.mockito.Mock;
import org.mockito.junit.jupiter.MockitoExtension;

import java.time.Clock;
import java.time.Duration;
import java.time.Instant;
import java.time.ZoneOffset;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.ScheduledFuture;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicReference;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.doAnswer;
import static org.mockito.Mockito.doThrow;
import static org.mockito.Mockito.inOrder;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.times;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

@ExtendWith(MockitoExtension.class)
class WorkerProcessTest {

    @Mock
    private ControlPlaneClient client;
    @Mock
    private KuduJobHandler handler;
    @Mock
    private WorkerCredentialStore credentialStore;

    @Test
    void enrollsHeartbeatsAndPollsUntilStopped() {
        WorkerProperties properties = properties();
        when(client.enroll(eq("enroll-token"), eq("worker-1"), eq(List.of("kudu")), any(WorkerInfo.class)))
                .thenReturn(new EnrollmentResponse("7", "worker-token"));
        WorkerProcess process = new WorkerProcess(properties, client, handler, credentialStore, clock(), duration -> true);
        when(client.nextJob("worker-token")).thenAnswer(invocation -> {
            process.stop();
            return Optional.empty();
        });

        process.run();

        InOrder order = inOrder(client);
        order.verify(client).enroll(eq("enroll-token"), eq("worker-1"), eq(List.of("kudu")), any(WorkerInfo.class));
        order.verify(client).heartbeat(eq("worker-token"), any(WorkerInfo.class));
        order.verify(client).nextJob("worker-token");
        verify(handler, never()).handle(any());
        verify(credentialStore).save(properties.getServer(), "worker-1", "7", "worker-token");
    }

    @Test
    void resumesPersistedCredentialsWithoutEnrollingAgain() {
        WorkerProperties properties = properties();
        properties.setServer("https://console.example.test");
        when(credentialStore.load("https://console.example.test", "worker-1"))
                .thenReturn(Optional.of(new WorkerCredentialStore.Credentials(
                        "https://console.example.test", "worker-1", "7", "persisted-token")));
        WorkerProcess process = new WorkerProcess(properties, client, handler, credentialStore, clock(), duration -> true);
        when(client.nextJob("persisted-token")).thenAnswer(invocation -> {
            process.stop();
            return Optional.empty();
        });

        process.run();

        verify(client, never()).enroll(any(), any(), any(), any());
        verify(client).heartbeat(eq("persisted-token"), any(WorkerInfo.class));
        verify(client).nextJob("persisted-token");
    }

    @Test
    void rejectedPersistedCredentialsFallBackToEnrollment() {
        WorkerProperties properties = properties();
        properties.setServer("https://console.example.test");
        when(credentialStore.load("https://console.example.test", "worker-1"))
                .thenReturn(Optional.of(new WorkerCredentialStore.Credentials(
                        "https://console.example.test", "worker-1", "7", "rejected-token")));
        doThrow(new ControlPlaneException("invalid worker credentials", 401, false))
                .when(client).heartbeat(eq("rejected-token"), any(WorkerInfo.class));
        when(client.enroll(eq("enroll-token"), eq("worker-1"), eq(List.of("kudu")), any(WorkerInfo.class)))
                .thenReturn(new EnrollmentResponse("7", "new-worker-token"));
        WorkerProcess process = new WorkerProcess(properties, client, handler, credentialStore, clock(), duration -> true);
        when(client.nextJob("new-worker-token")).thenAnswer(invocation -> {
            process.stop();
            return Optional.empty();
        });

        process.run();

        verify(credentialStore).clear();
        verify(client).enroll(eq("enroll-token"), eq("worker-1"), eq(List.of("kudu")), any(WorkerInfo.class));
        verify(credentialStore).save("https://console.example.test", "worker-1", "7", "new-worker-token");
    }

    @Test
    void continuesPollingAfterEmptyResponse() {
        when(client.enroll(any(), any(), any(), any())).thenReturn(new EnrollmentResponse("7", "worker-token"));
        WorkerProcess process = new WorkerProcess(properties(), client, handler, credentialStore);
        AtomicInteger polls = new AtomicInteger();
        when(client.nextJob("worker-token")).thenAnswer(invocation -> {
            if (polls.incrementAndGet() == 3) {
                process.stop();
            }
            return Optional.empty();
        });

        process.run();

        verify(client, times(3)).nextJob("worker-token");
    }

    @Test
    void shutdownWakesDefaultPollingWait() throws Exception {
        WorkerProperties properties = properties();
        properties.setPollInterval(Duration.ofSeconds(30));
        when(client.enroll(any(), any(), any(), any())).thenReturn(new EnrollmentResponse("7", "worker-token"));
        CountDownLatch polled = new CountDownLatch(1);
        when(client.nextJob("worker-token")).thenAnswer(invocation -> {
            polled.countDown();
            return Optional.empty();
        });
        WorkerProcess process = new WorkerProcess(properties, client, handler, credentialStore);
        ExecutorService executor = Executors.newSingleThreadExecutor();
        try {
            Future<?> execution = executor.submit(process::run);
            assertTrue(polled.await(2, TimeUnit.SECONDS));

            process.stop();

            execution.get(2, TimeUnit.SECONDS);
        } finally {
            process.stop();
            executor.shutdownNow();
        }
    }

    @Test
    void executesJobAndSubmitsHandlerResult() {
        WorkerProperties properties = properties();
        when(client.enroll(any(), any(), any(), any())).thenReturn(new EnrollmentResponse("7", "worker-token"));
        WorkerJob job = job();
        JobResult expected = JobResult.success(java.util.Map.of("ok", true), "dispatch-1");
        when(client.nextJob("worker-token")).thenReturn(Optional.of(job));
        when(handler.handle(eq(job), any(JobProgress.class))).thenReturn(expected);
        WorkerProcess process = new WorkerProcess(properties, client, handler, credentialStore, clock(), duration -> true);
        doAnswer(invocation -> {
            process.stop();
            return null;
        }).when(client).submitResult("worker-token", "job-1", expected);

        process.run();

        verify(handler).handle(eq(job), any(JobProgress.class));
        verify(client).submitResult("worker-token", "job-1", expected);
    }

    @Test
    void reportsProgressEveryTwoSecondsAndCancelsFinalResult() {
        WorkerProperties properties = properties();
        ScheduledExecutorService scheduler = mock(ScheduledExecutorService.class);
        ScheduledFuture<?> future = mock(ScheduledFuture.class);
        AtomicReference<Runnable> heartbeat = new AtomicReference<>();
        when(scheduler.scheduleAtFixedRate(any(Runnable.class), eq(2000L), eq(2000L), eq(TimeUnit.MILLISECONDS)))
                .thenAnswer(invocation -> {
                    heartbeat.set(invocation.getArgument(0));
                    return future;
                });
        when(client.enroll(any(), any(), any(), any())).thenReturn(new EnrollmentResponse("7", "worker-token"));
        WorkerJob job = job();
        when(client.nextJob("worker-token")).thenReturn(Optional.of(job));
        when(client.reportProgress(eq("worker-token"), any(), any())).thenReturn(true);
        when(handler.handle(eq(job), any(JobProgress.class))).thenAnswer(invocation -> {
            JobProgress progress = invocation.getArgument(1);
            progress.addProcessed(9);
            progress.addDeleted(7);
            progress.addFailed(2);
            progress.totalEstimate(10);
            progress.message("deleting");
            heartbeat.get().run();
            return JobResult.success(Map.of("ok", true), "dispatch-1");
        });
        WorkerProcess process = new WorkerProcess(properties, client, handler, credentialStore, clock(),
                duration -> true, scheduler);
        doAnswer(invocation -> {
            JobResult result = invocation.getArgument(2);
            assertEquals("canceled", result.status());
            assertEquals("JOB_CANCELED", ((com.orbit.hadoop.model.WorkerError) result.result()).code());
            process.stop();
            return null;
        }).when(client).submitResult(eq("worker-token"), eq("job-1"), any(JobResult.class));

        process.run();

        ArgumentCaptor<JobProgress.Snapshot> snapshot = ArgumentCaptor.forClass(JobProgress.Snapshot.class);
        verify(client).reportProgress(eq("worker-token"), eq("job-1"), snapshot.capture());
        assertEquals(9, snapshot.getValue().processed());
        assertEquals(7, snapshot.getValue().deleted());
        assertEquals(2, snapshot.getValue().failed());
        assertEquals(10, snapshot.getValue().totalEstimate());
        assertEquals("deleting", snapshot.getValue().message());
        verify(future).cancel(false);
    }

    @Test
    void retriesTransientEnrollmentFailure() {
        WorkerProperties properties = properties();
        when(client.enroll(any(), any(), any(), any()))
                .thenThrow(new ControlPlaneException("temporarily unavailable", 503, true))
                .thenReturn(new EnrollmentResponse("7", "worker-token"));
        WorkerProcess process = new WorkerProcess(properties, client, handler, credentialStore, clock(), duration -> true);
        when(client.nextJob("worker-token")).thenAnswer(invocation -> {
            process.stop();
            return Optional.empty();
        });

        process.run();

        verify(client, times(2)).enroll(any(), any(), any(), any());
    }

    @Test
    void retriesTransientPollingFailure() {
        WorkerProperties properties = properties();
        when(client.enroll(any(), any(), any(), any())).thenReturn(new EnrollmentResponse("7", "worker-token"));
        WorkerProcess process = new WorkerProcess(properties, client, handler, credentialStore, clock(), duration -> true);
        when(client.nextJob("worker-token"))
                .thenThrow(new ControlPlaneException("temporarily unavailable", 503, true))
                .thenAnswer(invocation -> {
                    process.stop();
                    return Optional.empty();
                });

        process.run();

        verify(client, times(2)).nextJob("worker-token");
    }

    @Test
    void retriesResultWithSameDispatchToken() {
        WorkerProperties properties = properties();
        when(client.enroll(any(), any(), any(), any())).thenReturn(new EnrollmentResponse("7", "worker-token"));
        WorkerJob job = job();
        JobResult result = JobResult.success(java.util.Map.of("ok", true), "dispatch-1");
        when(client.nextJob("worker-token")).thenReturn(Optional.of(job));
        when(handler.handle(eq(job), any(JobProgress.class))).thenReturn(result);
        WorkerProcess process = new WorkerProcess(properties, client, handler, credentialStore, clock(), duration -> true);
        doThrow(new ControlPlaneException("temporarily unavailable", 503, true))
                .doAnswer(invocation -> {
                    process.stop();
                    return null;
                }).when(client).submitResult("worker-token", "job-1", result);

        process.run();

        verify(client, times(2)).submitResult("worker-token", "job-1", result);
        verify(handler, times(1)).handle(eq(job), any(JobProgress.class));
    }

    @Test
    void invalidHandlerResultBecomesStructuredFailure() {
        WorkerProperties properties = properties();
        when(client.enroll(any(), any(), any(), any())).thenReturn(new EnrollmentResponse("7", "worker-token"));
        WorkerJob job = job();
        when(client.nextJob("worker-token")).thenReturn(Optional.of(job));
        when(handler.handle(eq(job), any(JobProgress.class))).thenReturn(null);
        WorkerProcess process = new WorkerProcess(properties, client, handler, credentialStore, clock(), duration -> true);
        doAnswer(invocation -> {
            JobResult result = invocation.getArgument(2);
            assertEquals("failed", result.status());
            assertEquals("INTERNAL", ((com.orbit.hadoop.model.WorkerError) result.result()).code());
            assertEquals("dispatch-1", result.dispatchToken());
            process.stop();
            return null;
        }).when(client).submitResult(eq("worker-token"), eq("job-1"), any(JobResult.class));

        process.run();

        verify(client).submitResult(eq("worker-token"), eq("job-1"), any(JobResult.class));
    }

    @Test
    void nonRetryableEnrollmentFailureStopsProcess() {
        when(client.enroll(any(), any(), any(), any()))
                .thenThrow(new ControlPlaneException("invalid enrollment", 401, false));
        WorkerProcess process = new WorkerProcess(properties(), client, handler, credentialStore, clock(), duration -> true);

        IllegalStateException error = assertThrows(IllegalStateException.class, process::run);

        assertTrue(error.getMessage().contains("enrollment failed"));
        verify(client, never()).nextJob(any());
    }

    @Test
    void unsupportedCapabilityIsRejectedBeforeEnrollment() {
        WorkerProperties properties = properties();
        properties.setCapabilities(List.of("kudu", "spark"));
        WorkerProcess process = new WorkerProcess(properties, client, handler, credentialStore, clock(), duration -> true);

        assertThrows(IllegalStateException.class, process::run);

        verify(client, never()).enroll(any(), any(), any(), any());
    }

    @Test
    void enrollsDatasourceCapabilitiesAndReportsPlatform() {
        WorkerProperties properties = properties();
        properties.setCapabilities(new java.util.ArrayList<>(List.of("kudu", "hdfs", "hive", "hbase")));
        properties.setPlatform("cdh6");
        when(client.enroll(eq("enroll-token"), eq("worker-1"), eq(List.of("kudu", "hdfs", "hive", "hbase")), any(WorkerInfo.class)))
                .thenReturn(new EnrollmentResponse("7", "worker-token"));
        WorkerProcess process = new WorkerProcess(properties, client, handler, credentialStore, clock(), duration -> true);
        when(client.nextJob("worker-token")).thenAnswer(invocation -> {
            process.stop();
            return Optional.empty();
        });

        process.run();

        ArgumentCaptor<WorkerInfo> info = ArgumentCaptor.forClass(WorkerInfo.class);
        verify(client).enroll(eq("enroll-token"), eq("worker-1"), eq(List.of("kudu", "hdfs", "hive", "hbase")), info.capture());
        assertEquals("cdh6", info.getValue().platform());
    }

    @Test
    void unsupportedPlatformIsRejectedBeforeEnrollment() {
        WorkerProperties properties = properties();
        properties.setPlatform("unknown-platform");
        WorkerProcess process = new WorkerProcess(properties, client, handler, credentialStore, clock(), duration -> true);

        assertThrows(IllegalStateException.class, process::run);

        verify(client, never()).enroll(any(), any(), any(), any());
    }

    @Test
    void interruptionStopsPollingAndPreservesInterruptFlag() {
        when(client.enroll(any(), any(), any(), any())).thenReturn(new EnrollmentResponse("7", "worker-token"));
        when(client.nextJob("worker-token")).thenReturn(Optional.empty());
        WorkerProcess process = new WorkerProcess(properties(), client, handler, credentialStore, clock(), duration -> {
            throw new InterruptedException("shutdown");
        });

        try {
            process.run();
            assertTrue(Thread.currentThread().isInterrupted());
        } finally {
            Thread.interrupted();
        }

        verify(client, times(1)).nextJob("worker-token");
    }

    private static WorkerProperties properties() {
        WorkerProperties properties = new WorkerProperties();
        properties.setEnrollmentToken("enroll-token");
        properties.setServer("https://console.example.test");
        properties.setName("worker-1");
        properties.setCapabilities(new java.util.ArrayList<>(List.of("kudu")));
        properties.setVersion("1.0.0");
        properties.setPollInterval(Duration.ofMillis(50));
        properties.setConnectTimeout(Duration.ofSeconds(1));
        properties.setRequestTimeout(Duration.ofSeconds(1));
        return properties;
    }

    private static Clock clock() {
        return Clock.fixed(Instant.parse("2026-01-01T00:00:00Z"), ZoneOffset.UTC);
    }

    private static WorkerJob job() {
        JobCluster cluster = new JobCluster("1", "demo", "kudu",
                new ClusterConnectionConfig("master:7051", null, null, null, null, null, null, null));
        return new WorkerJob("job-1", 1L, "kudu.tables.list", new WorkerJob.Payload(cluster, null),
                "dispatch-1", "2026-01-01T01:00:00Z");
    }
}
