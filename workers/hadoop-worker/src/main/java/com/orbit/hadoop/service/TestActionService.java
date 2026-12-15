package com.orbit.hadoop.service;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.orbit.hadoop.config.KuduProperties;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.kudu.KuduErrors;
import com.orbit.hadoop.kudu.KuduSessionTemplate;
import com.orbit.hadoop.kudu.KuduValueConverter;
import com.orbit.hadoop.kudu.TestRowGenerator;
import com.orbit.hadoop.model.AutoCreateTableRequest;
import com.orbit.hadoop.model.AutoCreateTableResult;
import com.orbit.hadoop.model.ColumnDef;
import com.orbit.hadoop.model.MutationResult;
import com.orbit.hadoop.model.TestActionSpec;
import com.orbit.hadoop.model.TestRunRequest;
import com.orbit.hadoop.model.TestRunResult;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.client.AsyncKuduScanner;
import org.apache.kudu.client.KuduScanner;
import org.apache.kudu.client.KuduTable;
import org.apache.kudu.client.RowResult;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.ThreadLocalRandom;

/** 按表执行固定顺序的备份测试动作；单表失败不阻断其余表。 */
public class TestActionService {

    private static final Logger log = LoggerFactory.getLogger(TestActionService.class);
    private static final int DELETE_SCAN_LIMIT = 5000;
    private static final String TEST_COLUMN_PREFIX = "bk_test_";

    private final KuduConnectionManager connection;
    private final DdlService ddl;
    private final KuduSessionTemplate session;
    private final KuduProperties props;
    private final AutoTableService autoTables;

    public TestActionService(KuduConnectionManager connection, DdlService ddl,
                             KuduSessionTemplate session, KuduProperties props) {
        this.connection = connection;
        this.ddl = ddl;
        this.session = session;
        this.props = props;
        this.autoTables = new AutoTableService(connection, ddl, session);
    }

    public TestRunResult run(TestRunRequest raw, JobProgress progress) {
        if (raw == null) {
            throw WorkerException.badRequest("test request must not be null");
        }
        TestActionSpec spec = TestActionRules.normalize(raw.actions());
        TestActionRules.validate(spec);
        boolean hasTableActions = spec.enabledTableActions() > 0;
        List<String> tables;
        if (raw.tables() == null || raw.tables().isEmpty()) {
            if (hasTableActions) {
                throw WorkerException.badRequest("at least one table is required");
            }
            tables = List.of();
        } else {
            tables = TestActionRules.normalizeTables(raw.tables());
        }
        progress.checkCanceled();
        long estimate = (long) tables.size() * spec.enabledTableActions();
        if (Boolean.TRUE.equals(spec.createTables()) && spec.createTableCount() != null) {
            estimate += spec.createTableCount();
        }
        progress.totalEstimate(estimate);
        List<TestRunResult.TestTableResult> results = new ArrayList<>(tables.size() + (spec.createTables() == null ? 0 : 1));
        for (String table : tables) {
            progress.checkCanceled();
            progress.message("testing " + table);
            try {
                results.add(runTable(table, spec, progress));
            } catch (Exception e) {
                if (isCanceled(e)) {
                    throw asWorkerException(e);
                }
                int failed = 1;
                progress.addFailed(1);
                progress.addProcessed(spec.enabledTableActions());
                results.add(new TestRunResult.TestTableResult(table, 0, 0, null, failed, safeMessage(e)));
                log.warn("test action failed for table {}: {}", table, safeMessage(e));
            }
        }
        if (Boolean.TRUE.equals(spec.createTables())) {
            progress.checkCanceled();
            AutoCreateTableRequest request = new AutoCreateTableRequest(
                    spec.createTableDatabase(), spec.createTablePrefix(),
                    spec.createTableCount(), spec.createTableRows(), null);
            var created = autoTables.create(request, progress);
            for (AutoCreateTableResult.CreatedTable item : created.tables()) {
                results.add(new TestRunResult.TestTableResult(item.table(), 0, item.rows(), null,
                        item.failed(), item.message()));
            }
        }
        progress.message("test actions complete for " + results.size() + " table(s)");
        return new TestRunResult(List.copyOf(results));
    }

    private TestRunResult.TestTableResult runTable(String table, TestActionSpec spec, JobProgress progress) {
        connection.table(table);
        int deleted = 0;
        int added = 0;
        int failed = 0;
        String column = null;
        List<String> notes = new ArrayList<>();

        if (Boolean.TRUE.equals(spec.deleteRows())) {
            try {
                progress.checkCanceled();
                MutationResult result = deleteRows(table, spec.deleteCount(), progress);
                deleted += result.applied();
                failed += result.failed();
                progress.addDeleted(result.applied());
                progress.addFailed(result.failed());
                if (result.failed() > 0) {
                    notes.add("delete: " + errorText(result));
                }
            } catch (Exception e) {
                if (isCanceled(e)) {
                    throw asWorkerException(e);
                }
                failed++;
                progress.addFailed(1);
                notes.add("delete failed: " + safeMessage(e));
            } finally {
                progress.addProcessed(1);
            }
        }

        if (Boolean.TRUE.equals(spec.addColumn())) {
            try {
                progress.checkCanceled();
                column = addTestColumn(table, spec, progress);
            } catch (Exception e) {
                if (isCanceled(e)) {
                    throw asWorkerException(e);
                }
                failed++;
                progress.addFailed(1);
                notes.add("add column failed: " + safeMessage(e));
            } finally {
                progress.addProcessed(1);
            }
        }

        if (Boolean.TRUE.equals(spec.addRows())) {
            try {
                progress.checkCanceled();
                MutationResult result = addRows(table, spec.addCount(), progress);
                added += result.applied();
                failed += result.failed();
                progress.addFailed(result.failed());
                if (result.failed() > 0) {
                    notes.add("add: " + errorText(result));
                }
            } catch (Exception e) {
                if (isCanceled(e)) {
                    throw asWorkerException(e);
                }
                failed++;
                progress.addFailed(1);
                notes.add("add rows failed: " + safeMessage(e));
            } finally {
                progress.addProcessed(1);
            }
        }
        return new TestRunResult.TestTableResult(table, deleted, added, column, failed,
                notes.isEmpty() ? null : limit(String.join("; ", notes), 1000));
    }

    private MutationResult deleteRows(String table, int count, JobProgress progress) {
        KuduTable kuduTable = connection.table(table);
        int scanLimit = Math.min(DELETE_SCAN_LIMIT, Math.max(1, props.getQuery().getMaxScanRows()));
        List<Map<String, JsonNode>> keys = scanKeys(kuduTable, scanLimit, progress);
        if (keys.isEmpty()) {
            return new MutationResult("DELETE", 0, 0, 0, List.of());
        }
        Collections.shuffle(keys, ThreadLocalRandom.current());
        List<Map<String, JsonNode>> target = new ArrayList<>(keys.subList(0, Math.min(count, keys.size())));
        return session.apply(table, "DELETE", target, false, progress);
    }

    private MutationResult addRows(String table, int count, JobProgress progress) {
        KuduTable kuduTable = connection.table(table);
        Schema schema = kuduTable.getSchema();
        List<Map<String, JsonNode>> existing = scanKeys(kuduTable,
                Math.max(1, props.getQuery().getMaxScanRows()), progress);
        long seed = System.currentTimeMillis() ^ (table.hashCode() * 31L);
        List<Map<String, JsonNode>> rows = TestRowGenerator.rows(schema, count, seed, existing);
        MutationResult result = session.apply(table, "INSERT", rows, false, progress);
        if (result.applied() == 0 && result.failed() > 0) {
            progress.checkCanceled();
            rows = TestRowGenerator.rows(schema, count, seed + 1_000_003L, existing);
            result = session.apply(table, "INSERT", rows, false, progress);
        }
        return result;
    }

    private String addTestColumn(String table, TestActionSpec spec, JobProgress progress) {
        if (TestActionSpec.MODE_REPLACE.equals(spec.columnMode())) {
            KuduTable current = connection.table(table);
            List<String> previous = current.getSchema().getColumns().stream()
                    .map(ColumnSchema::getName)
                    .filter(name -> name.startsWith(TEST_COLUMN_PREFIX))
                    .toList();
            for (String name : previous) {
                progress.checkCanceled();
                ddl.dropColumn(table, name);
            }
        }
        progress.checkCanceled();
        String name = TEST_COLUMN_PREFIX + UUID.randomUUID().toString().replace("-", "");
        ddl.addColumn(table, new ColumnDef(name, spec.columnType(), false, true,
                null, null, null, null, null, null, null, "Orbit test action column"));
        progress.checkCanceled();
        return name;
    }

    private List<Map<String, JsonNode>> scanKeys(KuduTable table, int limit, JobProgress progress) {
        Schema schema = table.getSchema();
        List<String> keyNames = schema.getPrimaryKeyColumns().stream().map(ColumnSchema::getName).toList();
        List<Map<String, JsonNode>> rows = new ArrayList<>(Math.min(limit, 1000));
        KuduScanner scanner = null;
        try {
            scanner = connection.client().newScannerBuilder(table)
                    .setProjectedColumnNames(keyNames)
                    .cacheBlocks(false)
                    .batchSizeBytes(props.getQuery().getBatchBytes())
                    .readMode(AsyncKuduScanner.ReadMode.READ_LATEST)
                    .scanRequestTimeout(connection.operationTimeoutMs())
                    .limit(limit)
                    .build();
            while (scanner.hasMoreRows() && rows.size() < limit) {
                progress.checkCanceled();
                for (RowResult row : scanner.nextRows()) {
                    progress.checkCanceled();
                    rows.add(keyMap(row, schema));
                    if (rows.size() >= limit) {
                        break;
                    }
                }
            }
            return rows;
        } catch (Exception e) {
            throw KuduErrors.translate(e, "scan primary keys for " + table.getName());
        } finally {
            close(scanner);
        }
    }

    private static Map<String, JsonNode> keyMap(RowResult row, Schema schema) {
        Map<String, JsonNode> values = new LinkedHashMap<>();
        JsonNodeFactory nodes = JsonNodeFactory.instance;
        for (ColumnSchema key : schema.getPrimaryKeyColumns()) {
            Object value = KuduValueConverter.read(row, key);
            JsonNode node;
            if (value == null) {
                node = nodes.nullNode();
            } else if (value instanceof Number number) {
                node = numberNode(nodes, number);
            } else if (value instanceof Boolean bool) {
                node = nodes.booleanNode(bool);
            } else {
                node = nodes.textNode(value.toString());
            }
            values.put(key.getName(), node);
        }
        return values;
    }

    private static JsonNode numberNode(JsonNodeFactory nodes, Number number) {
        if (number instanceof Byte || number instanceof Short || number instanceof Integer) {
            return nodes.numberNode(number.intValue());
        }
        if (number instanceof Long) {
            return nodes.numberNode(number.longValue());
        }
        if (number instanceof Float) {
            return nodes.numberNode(number.floatValue());
        }
        return nodes.numberNode(number.doubleValue());
    }

    private static String errorText(MutationResult result) {
        List<String> errors = result.errors().stream().limit(2)
                .map(error -> "row " + error.rowIndex() + ": " + error.message()).toList();
        return String.join("; ", errors);
    }

    private static boolean isCanceled(Throwable error) {
        Throwable current = error;
        while (current != null) {
            if (current instanceof WorkerException worker && "JOB_CANCELED".equals(worker.getCode())) {
                return true;
            }
            current = current.getCause();
        }
        return false;
    }

    private static WorkerException asWorkerException(Throwable error) {
        if (error instanceof WorkerException worker) {
            return worker;
        }
        return WorkerException.canceled("job was canceled");
    }

    private static String safeMessage(Throwable error) {
        String message = error.getMessage();
        String value = message == null || message.isBlank() ? error.getClass().getSimpleName() : message;
        return limit(value.replace('\r', ' ').replace('\n', ' ').trim(), 1000);
    }

    private static String limit(String value, int max) {
        return value.length() <= max ? value : value.substring(0, max);
    }

    private static void close(KuduScanner scanner) {
        if (scanner != null) {
            try {
                scanner.close();
            } catch (Exception e) {
                log.debug("failed to close kudu scanner: {}", e.getMessage());
            }
        }
    }
}
