package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;

import java.util.List;

/**
 * 查询请求。条件之间固定为 AND（Kudu 不支持 OR）。
 */
@JsonIgnoreProperties(ignoreUnknown = true)
public record QueryRequest(
        List<String> columns,
        List<FilterSpec> filters,
        Integer limit,
        Integer offset
) {
}
