package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonInclude;

import java.util.List;

/** 两张表的比对结果；响应字段保持源控制台的 camelCase 契约。 */
@JsonInclude(JsonInclude.Include.NON_NULL)
public record TableCompareResult(
        boolean consistent,
        String message,
        TableSide left,
        TableSide right,
        boolean schemaEqual,
        List<String> leftSchema,
        List<String> rightSchema,
        List<ColumnDiff> columnDiffs,
        boolean primaryKeyEqual,
        List<String> leftPrimaryKey,
        List<String> rightPrimaryKey,
        DataDiff data,
        long elapsedMs
) {

    @JsonInclude(JsonInclude.Include.NON_NULL)
        public record TableSide(String clusterId, String clusterName, String table, boolean exists,
                            int columns, Long rows) {
    }

    @JsonInclude(JsonInclude.Include.NON_NULL)
        public record ColumnDiff(String kind, String name, String left, String right) {
    }

    @JsonInclude(JsonInclude.Include.NON_NULL)
        public record DataDiff(long matched, long missing, long extra, long mismatch,
                           List<DiffSample> missingSamples, List<DiffSample> extraSamples,
                           List<DiffSample> mismatchSamples) {
    }

    @JsonInclude(JsonInclude.Include.NON_NULL)
        public record DiffSample(String key, String leftRow, String rightRow) {
    }
}
