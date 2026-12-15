package com.orbit.hadoop.model;

public class WorkerException extends RuntimeException {

    private final String code;
    private final boolean retryable;

    public WorkerException(String code, String message, boolean retryable, Throwable cause) {
        super(message, cause);
        this.code = code;
        this.retryable = retryable;
    }

    public WorkerException(String code, String message, boolean retryable) {
        this(code, message, retryable, null);
    }

    public String getCode() {
        return code;
    }

    public boolean isRetryable() {
        return retryable;
    }

    public WorkerError toError() {
        return new WorkerError(code, getMessage(), retryable);
    }

    public static WorkerException badRequest(String message) {
        return new WorkerException("VALIDATION_FAILED", message, false);
    }

    public static WorkerException notFound(String message) {
        return new WorkerException("TABLE_NOT_FOUND", message, false);
    }

    public static WorkerException conflict(String code, String message) {
        return new WorkerException(code, message, false);
    }

    public static WorkerException unsupported(String message) {
        return new WorkerException("UNSUPPORTED", message, false);
    }

    public static WorkerException unavailable(String message, Throwable cause) {
        return new WorkerException("KUDU_UNAVAILABLE", message, true, cause);
    }

    public static WorkerException timeout(String message, Throwable cause) {
        return new WorkerException("KUDU_TIMEOUT", message, true, cause);
    }

    public static WorkerException internal(String message, Throwable cause) {
        return new WorkerException("INTERNAL", message, false, cause);
    }

    public static WorkerException canceled(String message) {
        return new WorkerException("JOB_CANCELED", message, false);
    }

    public static WorkerException kerberosAuthFailed(String message, Throwable cause) {
        return new WorkerException("KERBEROS_AUTH_FAILED", message, false, cause);
    }

    public static WorkerException outOfScope(String message) {
        return new WorkerException("RESOURCE_OUT_OF_SCOPE", message, false);
    }

    public static WorkerException confirmationRequired(String expected) {
        return new WorkerException("CONFIRMATION_REQUIRED", "confirm must match " + expected, false);
    }

    public static WorkerException datasourceUnavailable(String code, String message, Throwable cause) {
        return new WorkerException(code, message, true, cause);
    }

    public static WorkerException datasourceTimeout(String code, String message, Throwable cause) {
        return new WorkerException(code, message, true, cause);
    }

    public static WorkerException datasourceError(String code, String message, Throwable cause) {
        return new WorkerException(code, message, false, cause);
    }
}
