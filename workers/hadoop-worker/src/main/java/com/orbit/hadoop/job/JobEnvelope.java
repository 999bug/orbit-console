package com.orbit.hadoop.job;

import com.orbit.hadoop.model.JobCluster;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.model.WorkerJob;

import java.time.Instant;
import java.time.OffsetDateTime;
import java.time.format.DateTimeParseException;
import java.util.Locale;

/**
 * 新数据源作业的通用 envelope 校验。
 */
public final class JobEnvelope {

    private JobEnvelope() {
    }

    public static String validate(WorkerJob job, String expectedType) {
        if (job == null) {
            throw WorkerException.badRequest("job must not be null");
        }
        if (job.id() == null || job.id().isBlank()) {
            throw WorkerException.badRequest("job id must not be blank");
        }
        if (job.dispatchToken() == null || job.dispatchToken().isBlank()) {
            throw WorkerException.badRequest("dispatch token must not be blank");
        }
        if (job.operation() == null || job.operation().isBlank()) {
            throw WorkerException.badRequest("operation must not be blank");
        }
        String operation = job.operation().trim().toLowerCase(Locale.ROOT);
        if (!operation.startsWith(expectedType + ".")) {
            throw WorkerException.unsupported("unsupported operation: " + job.operation());
        }
        if (job.payload() == null || job.payload().cluster() == null) {
            throw WorkerException.badRequest("job cluster must not be null");
        }
        JobCluster cluster = job.payload().cluster();
        if (!expectedType.equalsIgnoreCase(cluster.type())) {
            throw WorkerException.unsupported("unsupported cluster type: " + cluster.type());
        }
        if (cluster.config() == null) {
            throw WorkerException.badRequest("job cluster config must not be null");
        }
        if (job.clusterId() == null || cluster.id() == null || cluster.id().isBlank()) {
            throw WorkerException.badRequest("job and payload cluster ids are required");
        }
        if (!String.valueOf(job.clusterId()).equals(cluster.id())) {
            throw WorkerException.badRequest("job and payload cluster ids do not match");
        }
        requireNotExpired(job.expiresAt());
        return operation;
    }

    public static void requireNotExpired(String expiresAt) {
        if (expiresAt == null || expiresAt.isBlank()) {
            throw WorkerException.badRequest("job expires_at is required");
        }
        Instant expiry;
        try {
            expiry = OffsetDateTime.parse(expiresAt).toInstant();
        } catch (DateTimeParseException e) {
            try {
                expiry = Instant.parse(expiresAt);
            } catch (DateTimeParseException second) {
                throw WorkerException.badRequest("job expires_at must be an RFC 3339 timestamp");
            }
        }
        if (!expiry.isAfter(Instant.now())) {
            throw WorkerException.conflict("JOB_EXPIRED", "job has expired and will not be executed");
        }
    }
}
