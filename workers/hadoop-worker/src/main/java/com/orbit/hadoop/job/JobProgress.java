package com.orbit.hadoop.job;

import com.fasterxml.jackson.annotation.JsonInclude;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.annotation.JsonNaming;
import com.orbit.hadoop.model.WorkerException;

import java.util.Objects;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicLong;

/**
 * 单次作业的线程安全进度与取消上下文。控制面心跳线程写取消标记，作业线程在扫描行/批边界读取。
 */
public final class JobProgress {

    private final String jobId;
    private final String dispatchToken;
    private final AtomicLong processed = new AtomicLong();
    private final AtomicLong deleted = new AtomicLong();
    private final AtomicLong failed = new AtomicLong();
    private final AtomicLong totalEstimate = new AtomicLong(-1);
    private final AtomicBoolean cancelRequested = new AtomicBoolean();
    private volatile String message;

    public JobProgress(String jobId, String dispatchToken) {
        this.jobId = Objects.requireNonNull(jobId, "jobId");
        this.dispatchToken = Objects.requireNonNull(dispatchToken, "dispatchToken");
    }

    public void checkCanceled() {
        if (cancelRequested.get()) {
            throw WorkerException.canceled("job was canceled");
        }
    }

    public boolean cancelRequested() {
        return cancelRequested.get();
    }

    public void requestCancel() {
        cancelRequested.set(true);
    }

    public void message(String value) {
        message = value;
    }

    public void totalEstimate(long value) {
        totalEstimate.set(value);
    }

    public void addProcessed(long value) {
        processed.addAndGet(value);
    }

    public void setProcessed(long value) {
        processed.set(value);
    }

    public void addDeleted(long value) {
        deleted.addAndGet(value);
    }

    public void addFailed(long value) {
        failed.addAndGet(value);
    }

    public Snapshot snapshot() {
        long estimate = totalEstimate.get();
        return new Snapshot(jobId, dispatchToken, processed.get(), deleted.get(), failed.get(),
                estimate < 0 ? null : estimate, message);
    }

    @JsonInclude(JsonInclude.Include.NON_NULL)
    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record Snapshot(String jobId, String dispatchToken, long processed, long deleted, long failed,
                           Long totalEstimate, String message) {
    }
}
