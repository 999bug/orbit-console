package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonAlias;
import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.annotation.JsonInclude;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.annotation.JsonNaming;

import java.util.List;
import java.util.Locale;

/** 备份测试动作：按删除随机行、替换测试列、生成行、自动创建测试表的固定顺序执行。 */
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
        @JsonAlias("columnMode") String columnMode,
        @JsonAlias("createTables") Boolean createTables,
        @JsonAlias("createTableDatabase") String createTableDatabase,
        @JsonAlias("createTablePrefix") String createTablePrefix,
        @JsonAlias("createTableCount") Integer createTableCount,
        @JsonAlias("createTableRows") Integer createTableRows
) {

    public static final int DEFAULT_COUNT = 5;
    public static final int MAX_COUNT = 100;
    public static final int DEFAULT_CREATE_TABLE_COUNT = 1;
    public static final int MAX_CREATE_TABLE_COUNT = 20;
    public static final int DEFAULT_CREATE_TABLE_ROWS = 5;
    public static final int MAX_CREATE_TABLE_ROWS = 100;
    public static final String DEFAULT_COLUMN_TYPE = "STRING";
    public static final String MODE_REPLACE = "REPLACE";
    public static final String MODE_ONCE = "ONCE";
    public static final List<String> COLUMN_TYPES = List.of("STRING", "INT32", "INT64", "DOUBLE", "BOOL");
    public static final List<String> COLUMN_MODES = List.of(MODE_REPLACE, MODE_ONCE);

    /** 兼容既有调用方与测试的构造器（未启用自动建表）。 */
    public TestActionSpec(Boolean deleteRows, Integer deleteCount, Boolean addRows, Integer addCount,
                          Boolean addColumn, String columnType, String columnMode) {
        this(deleteRows, deleteCount, addRows, addCount, addColumn, columnType, columnMode,
                null, null, null, null, null);
    }

    public TestActionSpec normalized() {
        boolean enabledCreate = Boolean.TRUE.equals(createTables);
        return new TestActionSpec(
                Boolean.TRUE.equals(deleteRows),
                countOr(deleteCount),
                Boolean.TRUE.equals(addRows),
                countOr(addCount),
                Boolean.TRUE.equals(addColumn),
                textOr(columnType, DEFAULT_COLUMN_TYPE),
                textOr(columnMode, MODE_REPLACE),
                enabledCreate,
                enabledCreate ? trimOrEmpty(createTableDatabase) : null,
                enabledCreate ? trimOrEmpty(createTablePrefix) : null,
                enabledCreate ? countOrDefault(createTableCount, DEFAULT_CREATE_TABLE_COUNT) : null,
                enabledCreate ? countOrDefault(createTableRows, DEFAULT_CREATE_TABLE_ROWS) : null);
    }

    public int enabledActions() {
        return (Boolean.TRUE.equals(deleteRows) ? 1 : 0)
                + (Boolean.TRUE.equals(addColumn) ? 1 : 0)
                + (Boolean.TRUE.equals(addRows) ? 1 : 0)
                + (Boolean.TRUE.equals(createTables) ? 1 : 0);
    }

    public int enabledTableActions() {
        return (Boolean.TRUE.equals(deleteRows) ? 1 : 0)
                + (Boolean.TRUE.equals(addColumn) ? 1 : 0)
                + (Boolean.TRUE.equals(addRows) ? 1 : 0);
    }

    private static int countOr(Integer value) {
        return value == null ? DEFAULT_COUNT : value;
    }

    private static int countOrDefault(Integer value, int fallback) {
        return value == null ? fallback : value;
    }

    private static String textOr(String value, String fallback) {
        return value == null || value.isBlank() ? fallback : value.trim().toUpperCase(Locale.ROOT);
    }

    private static String trimOrEmpty(String value) {
        return value == null ? "" : value.trim();
    }
}
