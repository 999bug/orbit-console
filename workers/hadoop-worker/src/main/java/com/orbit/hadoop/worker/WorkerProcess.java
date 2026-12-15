package com.orbit.hadoop.worker;

import com.orbit.hadoop.config.WorkerProperties;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.job.JobHandler;
import com.orbit.hadoop.config.ProfileConfig;
import com.orbit.hadoop.platform.PlatformProfile;
import com.orbit.hadoop.model.EnrollmentResponse;
import com.orbit.hadoop.model.JobResult;
import com.orbit.hadoop.model.WorkerError;
import com.orbit.hadoop.model.WorkerInfo;
import com.orbit.hadoop.model.WorkerJob;
import jakarta.annotation.PreDestroy;
import org.springframework.beans.factory.annotation.Autowired;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.stereotype.Component;

import java.time.Clock;
import java.time.Duration;
import java.time.Instant;
import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Optional;
import java.util.Set;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.Executors;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.ScheduledFuture;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;

// 顺序执行作业；网络失败采用有上限的退避，停止时唤醒等待而不强制终止线程。
@Component
public class WorkerProcess {

    private static final Logger log = LoggerFactory.getLogger(WorkerProcess.class);
    private static final Duration HEARTBEAT_INTERVAL = Duration.ofSeconds(15);
    private static final Duration PROGRESS_INTERVAL = Duration.ofSeconds(2);
    private static final Duration MAX_BACKOFF = Duration.ofSeconds(30);
    private static final Duration MIN_POLL_INTERVAL = Duration.ofMillis(50);

    private final WorkerProperties properties;
    private final ControlPlaneClient client;
    private final JobHandler handler;
    private final WorkerCredentialStore credentialStore;
    private final Clock clock;
    private final Waiter waiter;
    private final ScheduledExecutorService progressScheduler;
    private final AtomicBoolean running = new AtomicBoolean(true);
    private final CountDownLatch stopLatch = new CountDownLatch(1);

    @Autowired
    public WorkerProcess(WorkerProperties properties, ControlPlaneClient client, JobHandler handler,
                         WorkerCredentialStore credentialStore) {
        this.properties = properties;
        this.client = client;
        this.handler = handler;
        this.credentialStore = credentialStore;
        this.clock = Clock.systemUTC();
        this.waiter = this::awaitStop;
        this.progressScheduler = newProgressScheduler();
    }

    private boolean awaitStop(Duration duration) throws InterruptedException {
        return !stopLatch.await(duration.toNanos(), java.util.concurrent.TimeUnit.NANOSECONDS);
    }

    WorkerProcess(WorkerProperties properties, ControlPlaneClient client, JobHandler handler,
                  WorkerCredentialStore credentialStore, Clock clock, Waiter waiter) {
        this.properties = properties;
        this.client = client;
        this.handler = handler;
        this.credentialStore = credentialStore;
        this.clock = clock;
        this.waiter = waiter;
        this.progressScheduler = newProgressScheduler();
    }

    WorkerProcess(WorkerProperties properties, ControlPlaneClient client, JobHandler handler,
                  WorkerCredentialStore credentialStore, Clock clock, Waiter waiter,
                  ScheduledExecutorService progressScheduler) {
        this.properties = properties;
        this.client = client;
        this.handler = handler;
        this.credentialStore = credentialStore;
        this.clock = clock;
        this.waiter = waiter;
        this.progressScheduler = progressScheduler;
    }

    private static ScheduledExecutorService newProgressScheduler() {
        return Executors.newSingleThreadScheduledExecutor(runnable -> {
            Thread thread = new Thread(runnable, "orbit-worker-progress");
            thread.setDaemon(true);
            return thread;
        });
    }

    public void run() {
        Settings settings = validateSettings();
        WorkerInfo info = WorkerInfo.detect(settings.version(), settings.platform());
        String workerToken = resumeOrEnroll(settings, info);
        log.info("worker ready: name={}", settings.name());

        Instant nextHeartbeat = clock.instant().plus(HEARTBEAT_INTERVAL);
        Duration backoff = settings.pollInterval();
        while (running.get()) {
            if (!clock.instant().isBefore(nextHeartbeat)) {
                heartbeatWithRetry(workerToken, info);
                nextHeartbeat = clock.instant().plus(HEARTBEAT_INTERVAL);
            }
            try {
                WorkerJob job = client.nextJob(workerToken).orElse(null);
                backoff = settings.pollInterval();
                if (job == null) {
                    if (!wait(settings.pollInterval())) {
                        break;
                    }
                    continue;
                }
                log.info("executing job {} operation {}", job.id(), job.operation());
                JobResult result = executeWithProgress(workerToken, job);
                submitWithRetry(workerToken, job.id(), result);
            } catch (ControlPlaneException e) {
                if (!e.isRetryable()) {
                    throw new IllegalStateException(e.getMessage(), e);
                }
                log.warn("transient control plane failure: {}", e.getMessage());
                if (!wait(backoff)) {
                    break;
                }
                backoff = nextBackoff(backoff);
            }
        }
        log.info("worker stopped");
    }

    private JobResult executeWithProgress(String workerToken, WorkerJob job) {
        if (job.id() == null || job.id().isBlank() || job.dispatchToken() == null
                || job.dispatchToken().isBlank()) {
            return executeSafely(job, null);
        }
        JobProgress progress = new JobProgress(job.id(), job.dispatchToken());
        ScheduledFuture<?> heartbeat = null;
        try {
            heartbeat = progressScheduler.scheduleAtFixedRate(
                    () -> reportProgress(workerToken, progress), PROGRESS_INTERVAL.toMillis(),
                    PROGRESS_INTERVAL.toMillis(), TimeUnit.MILLISECONDS);
        } catch (RejectedExecutionException e) {
            log.debug("progress heartbeat scheduler is stopped: {}", e.getMessage());
        }
        try {
            JobResult result = executeSafely(job, progress);
            if (progress.cancelRequested() && !"canceled".equals(result.status())) {
                return JobResult.canceled(new WorkerError("JOB_CANCELED", "job was canceled", false),
                        job.dispatchToken());
            }
            return result;
        } finally {
            if (heartbeat != null) {
                heartbeat.cancel(false);
            }
        }
    }

    private void reportProgress(String workerToken, JobProgress progress) {
        JobProgress.Snapshot snapshot = progress.snapshot();
        try {
            if (client.reportProgress(workerToken, snapshot.jobId(), snapshot)) {
                progress.requestCancel();
            }
        } catch (ControlPlaneException e) {
            log.warn("could not report progress for job {}: {}", snapshot.jobId(), e.getMessage());
        } catch (RuntimeException e) {
            log.warn("unexpected progress reporting failure for job {}: {}",
                    snapshot.jobId(), e.getMessage());
        }
    }

    private JobResult executeSafely(WorkerJob job, JobProgress progress) {
        try {
            JobResult result = progress == null ? handler.handle(job) : handler.handle(job, progress);
            if (result == null || !List.of("success", "failed", "canceled").contains(result.status())) {
                throw new IllegalStateException("job handler returned an invalid result");
            }
            if (result.dispatchToken() == null || !result.dispatchToken().equals(job.dispatchToken())) {
                throw new IllegalStateException("job handler returned a mismatched dispatch token");
            }
            return result;
        } catch (Exception e) {
            if (progress != null && progress.cancelRequested()) {
                return JobResult.canceled(new WorkerError("JOB_CANCELED", "job was canceled", false),
                        job.dispatchToken());
            }
            log.error("unexpected handler failure for job {}", job.id(), e);
            return JobResult.failure(new WorkerError("INTERNAL", "worker could not execute the job", false),
                    job.dispatchToken());
        }
    }

    private String resumeOrEnroll(Settings settings, WorkerInfo info) {
        Optional<WorkerCredentialStore.Credentials> stored = credentialStore.load(settings.server(), settings.name());
        if (stored.isPresent()) {
            String token = stored.get().workerToken();
            try {
                heartbeatWithRetry(token, info);
                log.info("resumed worker credentials: id={} name={}", stored.get().workerId(), settings.name());
                return token;
            } catch (IllegalStateException error) {
                if (!(error.getCause() instanceof ControlPlaneException failure)
                        || failure.getStatusCode() != 401 && failure.getStatusCode() != 403) {
                    throw error;
                }
                credentialStore.clear();
                log.warn("stored worker credentials were rejected; attempting enrollment");
            }
        }
        EnrollmentResponse enrollment = enrollWithRetry(settings, info);
        credentialStore.save(settings.server(), settings.name(), enrollment.workerId(), enrollment.workerToken());
        heartbeatWithRetry(enrollment.workerToken(), info);
        return enrollment.workerToken();
    }

    private EnrollmentResponse enrollWithRetry(Settings settings, WorkerInfo info) {
        Duration backoff = Duration.ofSeconds(1);
        while (running.get()) {
            try {
                return client.enroll(settings.enrollmentToken(), settings.name(), settings.capabilities(), info);
            } catch (ControlPlaneException e) {
                if (!e.isRetryable()) {
                    throw new IllegalStateException("worker enrollment failed: " + e.getMessage(), e);
                }
                log.warn("transient enrollment failure: {}", e.getMessage());
                if (!wait(backoff)) {
                    throw new IllegalStateException("worker stopped before enrollment completed");
                }
                backoff = nextBackoff(backoff);
            }
        }
        throw new IllegalStateException("worker stopped before enrollment completed");
    }

    private void heartbeatWithRetry(String workerToken, WorkerInfo info) {
        Duration backoff = Duration.ofSeconds(1);
        while (running.get()) {
            try {
                client.heartbeat(workerToken, info);
                return;
            } catch (ControlPlaneException e) {
                if (!e.isRetryable()) {
                    throw new IllegalStateException("worker heartbeat failed: " + e.getMessage(), e);
                }
                log.warn("transient heartbeat failure: {}", e.getMessage());
                if (!wait(backoff)) {
                    return;
                }
                backoff = nextBackoff(backoff);
            }
        }
    }

    private void submitWithRetry(String workerToken, String jobId, JobResult result) {
        Duration backoff = Duration.ofSeconds(1);
        while (running.get()) {
            try {
                client.submitResult(workerToken, jobId, result);
                return;
            } catch (ControlPlaneException e) {
                if (!e.isRetryable()) {
                    log.error("could not submit result for job {}: {}", jobId, e.getMessage());
                    return;
                }
                log.warn("transient result submission failure for job {}: {}", jobId, e.getMessage());
                if (!wait(backoff)) {
                    return;
                }
                backoff = nextBackoff(backoff);
            }
        }
    }

    private boolean wait(Duration duration) {
        try {
            return running.get() && waiter.await(duration);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            running.set(false);
            return false;
        }
    }

    private static Duration nextBackoff(Duration current) {
        if (current.compareTo(MAX_BACKOFF) >= 0) {
            return MAX_BACKOFF;
        }
        try {
            Duration doubled = current.multipliedBy(2);
            return doubled.compareTo(MAX_BACKOFF) > 0 ? MAX_BACKOFF : doubled;
        } catch (ArithmeticException e) {
            return MAX_BACKOFF;
        }
    }

    private Settings validateSettings() {
        if (properties.getEnrollmentToken() == null || properties.getEnrollmentToken().isBlank()) {
            throw new IllegalStateException("ORBIT_WORKER_ENROLLMENT_TOKEN is required");
        }
        if (properties.getPollInterval() == null || properties.getPollInterval().compareTo(MIN_POLL_INTERVAL) < 0) {
            throw new IllegalStateException("ORBIT_WORKER_POLL_INTERVAL must be at least 50ms");
        }
        if (properties.getConnectTimeout() == null || properties.getConnectTimeout().isNegative()
                || properties.getConnectTimeout().isZero()
                || properties.getRequestTimeout() == null || properties.getRequestTimeout().isNegative()
                || properties.getRequestTimeout().isZero()) {
            throw new IllegalStateException("worker HTTP timeouts must be positive");
        }
        WorkerInfo detected = WorkerInfo.detect(properties.getVersion());
        String name = properties.getName() == null || properties.getName().isBlank()
                ? detected.hostname() : properties.getName().trim();
        if (name.length() > 100) {
            throw new IllegalStateException("ORBIT_WORKER_NAME must not exceed 100 characters");
        }
        Set<String> allowedCapabilities = Set.of("kudu", "hdfs", "hive", "hbase");
        Set<String> capabilities = new LinkedHashSet<>();
        for (String capability : properties.getCapabilities() == null ? List.<String>of() : properties.getCapabilities()) {
            String normalized = capability == null ? "" : capability.trim().toLowerCase(java.util.Locale.ROOT);
            if (!allowedCapabilities.contains(normalized)) {
                throw new IllegalStateException("unsupported worker capability: " + capability);
            }
            capabilities.add(normalized);
        }
        if (capabilities.isEmpty()) {
            throw new IllegalStateException("ORBIT_WORKER_CAPABILITIES must include at least one data source capability");
        }
        String platform = resolvePlatform(properties.getPlatform());
        return new Settings(properties.getServer(), properties.getEnrollmentToken().trim(), name, new ArrayList<>(capabilities),
                properties.getVersion(), properties.getPollInterval(), platform);
    }

    @PreDestroy
    public void stop() {
        running.set(false);
        stopLatch.countDown();
        progressScheduler.shutdownNow();
    }

    private static String resolvePlatform(String raw) {
        if (raw == null || raw.isBlank()) {
            return ProfileConfig.profileType();
        }
        PlatformProfile profile = PlatformProfile.fromNullable(raw);
        if (profile == null) {
            throw new IllegalStateException("unsupported worker platform: " + raw);
        }
        return profile.id();
    }

    private record Settings(String server, String enrollmentToken, String name, List<String> capabilities, String version,
                            Duration pollInterval, String platform) {
    }

    @FunctionalInterface
    interface Waiter {
        boolean await(Duration duration) throws InterruptedException;
    }
}
