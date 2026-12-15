package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonAlias;
import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.annotation.JsonNaming;

/**
 * 自动建表请求；所有字段均可留空，由服务端按自动设置补齐。
 */
@JsonIgnoreProperties(ignoreUnknown = true)
@JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
public record AutoCreateTableRequest(
        @JsonAlias("db") String database,
        String prefix,
        Integer count,
        Integer rows,
        @JsonAlias("numReplicas") Integer numReplicas
) {
}
