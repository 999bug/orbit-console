package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonInclude;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.annotation.JsonNaming;

@JsonInclude(JsonInclude.Include.NON_NULL)
@JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
public record JobResult(String status, Object result, String error, String dispatchToken) {

    public static JobResult success(Object result, String dispatchToken) {
        return new JobResult("success", result, null, dispatchToken);
    }

    public static JobResult failure(WorkerError error, String dispatchToken) {
        return new JobResult("failed", error, error.message(), dispatchToken);
    }

    public static JobResult canceled(WorkerError error, String dispatchToken) {
        return new JobResult("canceled", error, error.message(), dispatchToken);
    }
}
