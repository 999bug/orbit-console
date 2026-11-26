package com.orbit.hadoop.model;

public record WorkerError(String code, String message, boolean retryable) {
}
