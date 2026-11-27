package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonInclude;

import java.util.List;

/** 按库/前缀比对的汇总；不携带行级数据。 */
@JsonInclude(JsonInclude.Include.NON_NULL)
public record BatchCompareResult(
        String mode,
        String leftCluster,
        String leftClusterName,
        String rightCluster,
        String rightClusterName,
        String leftDb,
        String rightDb,
        String prefix,
        boolean allConsistent,
        String message,
        int totalTables,
        int consistentTables,
        int inconsistentTables,
        int failedTables,
        List<Item> items,
        long elapsedMs
) {

    @JsonInclude(JsonInclude.Include.NON_NULL)
        public record Item(String leftTable, String rightTable, String state, String message,
                       Boolean schemaEqual, Long leftRows, Long rightRows, Long missing,
                       Long extra, Long mismatch, long elapsedMs) {
    }
}
