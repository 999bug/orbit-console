package com.orbit.hadoop.worker;

/**
 * 控制面传输失败；不携带响应正文、令牌或堆栈到作业结果。
 */
public class ControlPlaneException extends RuntimeException {

    private final int statusCode;
    private final boolean retryable;

    public ControlPlaneException(String message, int statusCode, boolean retryable, Throwable cause) {
        super(message, cause);
        this.statusCode = statusCode;
        this.retryable = retryable;
    }

    public ControlPlaneException(String message, int statusCode, boolean retryable) {
        this(message, statusCode, retryable, null);
    }

    public int getStatusCode() {
        return statusCode;
    }

    public boolean isRetryable() {
        return retryable;
    }
}
