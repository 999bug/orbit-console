package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonInclude;

import java.util.List;

/** 自动建表并填充测试数据的结果。 */
@JsonInclude(JsonInclude.Include.NON_NULL)
public record AutoCreateTableResult(
        List<CreatedTable> tables,
        int requested,
        int created,
        int inserted,
        int failed,
        String message
) {

    @JsonInclude(JsonInclude.Include.NON_NULL)
    public record CreatedTable(String table, int rows, int failed, String message) {
    }
}
