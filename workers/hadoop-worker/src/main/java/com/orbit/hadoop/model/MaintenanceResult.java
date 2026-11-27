package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonInclude;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.annotation.JsonNaming;

import java.util.List;

/** truncate / 批量删表的统一维护结果。 */
@JsonInclude(JsonInclude.Include.NON_NULL)
@JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
public record MaintenanceResult(
        String type,
        long requested,
        long processed,
        long deleted,
        long failed,
        Long totalEstimate,
        List<TableError> errors
) {

    @JsonInclude(JsonInclude.Include.NON_NULL)
    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record TableError(String table, String message) {
    }
}
