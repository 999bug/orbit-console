package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonAlias;
import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.annotation.JsonNaming;

/** 单表/库/恢复前缀比对请求；左右集群由 WorkerJob envelope 提供。 */
@JsonIgnoreProperties(ignoreUnknown = true)
@JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
public record TableCompareRequest(
        String mode,
        @JsonAlias("leftTable") String leftTable,
        @JsonAlias("rightTable") String rightTable,
        @JsonAlias("leftDb") String leftDb,
        @JsonAlias("rightDb") String rightDb,
        String prefix,
        @JsonAlias("compareData") Boolean compareData,
        @JsonAlias("maxRows") Integer maxRows,
        @JsonAlias("sampleLimit") Integer sampleLimit
) {
}
