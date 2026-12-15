package com.orbit.hadoop.service;

import com.orbit.hadoop.kudu.TableNameUtil;
import com.orbit.hadoop.model.TestActionSpec;
import com.orbit.hadoop.model.WorkerException;

import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;

/** 测试动作的纯前置校验。 */
public final class TestActionRules {

    public static final int MAX_TABLES = 50;

    private TestActionRules() {
    }

    public static TestActionSpec normalize(TestActionSpec raw) {
        return raw == null ? new TestActionSpec(false, null, false, null, false, null, null).normalized()
                : raw.normalized();
    }

    public static void validate(TestActionSpec raw) {
        TestActionSpec spec = normalize(raw);
        if (spec.enabledActions() == 0) {
            throw WorkerException.badRequest("at least one test action is required");
        }
        if (Boolean.TRUE.equals(spec.deleteRows())) {
            checkCount(spec.deleteCount(), "delete");
        }
        if (Boolean.TRUE.equals(spec.addRows())) {
            checkCount(spec.addCount(), "add");
        }
        if (Boolean.TRUE.equals(spec.addColumn())) {
            if (!TestActionSpec.COLUMN_TYPES.contains(spec.columnType())) {
                throw WorkerException.badRequest("column type must be one of "
                        + String.join("/", TestActionSpec.COLUMN_TYPES));
            }
            if (!TestActionSpec.COLUMN_MODES.contains(spec.columnMode())) {
                throw WorkerException.badRequest("column mode must be REPLACE or ONCE");
            }
        }
        if (Boolean.TRUE.equals(spec.createTables())) {
            if (spec.createTableCount() == null || spec.createTableCount() < 1
                    || spec.createTableCount() > TestActionSpec.MAX_CREATE_TABLE_COUNT) {
                throw WorkerException.badRequest("create_table_count must be between 1 and "
                        + TestActionSpec.MAX_CREATE_TABLE_COUNT);
            }
            if (spec.createTableRows() == null || spec.createTableRows() < 1
                    || spec.createTableRows() > TestActionSpec.MAX_CREATE_TABLE_ROWS) {
                throw WorkerException.badRequest("create_table_rows must be between 1 and "
                        + TestActionSpec.MAX_CREATE_TABLE_ROWS);
            }
            if (spec.createTableDatabase() != null && !spec.createTableDatabase().isEmpty()
                    && !spec.createTableDatabase().matches("[A-Za-z0-9_-]{1,100}")) {
                throw WorkerException.badRequest("invalid create_table_database");
            }
            if (spec.createTablePrefix() != null && !spec.createTablePrefix().isEmpty()
                    && !spec.createTablePrefix().matches("[A-Za-z0-9_-]{1,100}")) {
                throw WorkerException.badRequest("invalid create_table_prefix");
            }
        }
    }

    public static List<String> normalizeTables(List<String> tables) {
        if (tables == null || tables.isEmpty()) {
            throw WorkerException.badRequest("at least one table is required");
        }
        LinkedHashSet<String> unique = new LinkedHashSet<>();
        for (String raw : tables) {
            if (raw == null || raw.isBlank()) {
                continue;
            }
            String table = raw.trim();
            if (TableNameUtil.isSystemTable(table)) {
                throw WorkerException.badRequest("system tables are read-only: " + table);
            }
            unique.add(table);
        }
        if (unique.isEmpty()) {
            throw WorkerException.badRequest("at least one table is required");
        }
        if (unique.size() > MAX_TABLES) {
            throw WorkerException.badRequest("at most " + MAX_TABLES + " distinct tables are allowed");
        }
        return new ArrayList<>(unique);
    }

    private static void checkCount(int count, String action) {
        if (count < 1 || count > TestActionSpec.MAX_COUNT) {
            throw WorkerException.badRequest(action + " count must be in 1.." + TestActionSpec.MAX_COUNT);
        }
    }
}
