package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonAlias;
import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.annotation.JsonInclude;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.annotation.JsonNaming;

import java.util.List;
import java.util.Locale;

/** 备份测试动作：按删除随机行、替换测试列、生成行的固定顺序执行。 */
@JsonInclude(JsonInclude.Include.NON_NULL)
@JsonIgnoreProperties(ignoreUnknown = true)
@JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
public record TestActionSpec(
        @JsonAlias("deleteRows") Boolean deleteRows,
        @JsonAlias("deleteCount") Integer deleteCount,
        @JsonAlias("addRows") Boolean addRows,
        @JsonAlias("addCount") Integer addCount,
        @JsonAlias("addColumn") Boolean addColumn,
        @JsonAlias("columnType") String columnType,
        @JsonAlias("columnMode") String columnMode
) {

    public static final int DEFAULT_COUNT = 5;
    public static final int MAX_COUNT = 100;
    public static final String DEFAULT_COLUMN_TYPE = "STRING";
    public static final String MODE_REPLACE = "REPLACE";
    public static final String MODE_ONCE = "ONCE";
    public static final List<String> COLUMN_TYPES = List.of("STRING", "INT32", "INT64", "DOUBLE", "BOOL");
    public static final List<String> COLUMN_MODES = List.of(MODE_REPLACE, MODE_ONCE);

    public TestActionSpec normalized() {
        return new TestActionSpec(
                Boolean.TRUE.equals(deleteRows),
                countOr(deleteCount),
                Boolean.TRUE.equals(addRows),
                countOr(addCount),
                Boolean.TRUE.equals(addColumn),
                textOr(columnType, DEFAULT_COLUMN_TYPE),
                textOr(columnMode, MODE_REPLACE));
    }

    public int enabledActions() {
        return (Boolean.TRUE.equals(deleteRows) ? 1 : 0)
                + (Boolean.TRUE.equals(addColumn) ? 1 : 0)
                + (Boolean.TRUE.equals(addRows) ? 1 : 0);
    }

    private static int countOr(Integer value) {
        return value == null ? DEFAULT_COUNT : value;
    }

    private static String textOr(String value, String fallback) {
        return value == null || value.isBlank() ? fallback : value.trim().toUpperCase(Locale.ROOT);
    }
}
