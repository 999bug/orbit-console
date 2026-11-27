package com.orbit.hadoop.service;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.orbit.hadoop.config.KuduProperties;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.kudu.KuduErrors;
import com.orbit.hadoop.kudu.KuduSessionTemplate;
import com.orbit.hadoop.kudu.KuduValueConverter;
import com.orbit.hadoop.kudu.TableNameUtil;
import com.orbit.hadoop.kudu.TablePrefixMatcher;
import com.orbit.hadoop.kudu.TableSuffixMatcher;
import com.orbit.hadoop.model.MaintenanceRequest;
import com.orbit.hadoop.model.MaintenanceResult;
import com.orbit.hadoop.model.MutationResult;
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
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/** Kudu truncate（主键扫描后分批 DELETE）与批量删表，不依赖内存 JobRegistry。 */
public class MaintenanceService {

    private static final Logger log = LoggerFactory.getLogger(MaintenanceService.class);
    private static final int MAX_ERRORS = 200;

    private final KuduConnectionManager connection;
    private final KuduProperties props;
    private final DdlService ddl;
    private final KuduSessionTemplate session;

    public MaintenanceService(KuduConnectionManager connection, KuduProperties props) {
        this(connection, props, new DdlService(connection), new KuduSessionTemplate(connection, props));
    }

    MaintenanceService(KuduConnectionManager connection, KuduProperties props, DdlService ddl,
                       KuduSessionTemplate session) {
        this.connection = connection;
        this.props = props;
        this.ddl = ddl;
        this.session = session;
    }

    public MaintenanceResult truncate(MaintenanceRequest.Truncate raw, JobProgress progress) {
        ValidatedTruncate validated = validateTruncate(raw);
        int configuredMax = props.getTruncate().getMaxRows();
        int maxRows = validated.maxRows() == null
                ? configuredMax : validated.maxRows();
        if (maxRows < 1) {
            throw WorkerException.badRequest("configured truncate max_rows must be positive");
        }
        ValidatedTruncate spec = new ValidatedTruncate(validated.table(), maxRows);
        progress.checkCanceled();
        if (!connection.tableExists(spec.table())) {
            throw WorkerException.notFound("table does not exist: " + spec.table());
        }
        KuduTable table = connection.table(spec.table());
        Schema schema = table.getSchema();
        List<String> keys = schema.getPrimaryKeyColumns().stream().map(ColumnSchema::getName).toList();
        progress.message("checking row limit for " + spec.table());
        progress.totalEstimate(maxRows);

        // 先只扫描并计数 maxRows+1；超限时尚未创建 session，也尚未执行任何 DELETE。
        long rowCount = countForPreflight(table, keys, spec.maxRows(), progress);
        progress.checkCanceled();
        if (rowCount > spec.maxRows()) {
            throw WorkerException.badRequest("table row count exceeds max_rows " + spec.maxRows());
        }
        progress.totalEstimate(rowCount);
        progress.message("deleting rows from " + spec.table());

        int batchSize = Math.min(5000, Math.max(1, props.getTruncate().getBatchSize()));
        long processed = 0;
        long deleted = 0;
        long failed = 0;
        List<MaintenanceResult.TableError> errors = new ArrayList<>();
        List<Map<String, JsonNode>> batch = new ArrayList<>(batchSize);
        KuduScanner scanner = null;
        try {
            scanner = scanner(table, keys, rowCount, props.getQuery().getBatchBytes());
            while (scanner.hasMoreRows()) {
                progress.checkCanceled();
                for (RowResult row : scanner.nextRows()) {
                    progress.checkCanceled();
                    batch.add(keyMap(row, schema));
                    processed++;
                    progress.addProcessed(1);
                    if (batch.size() >= batchSize) {
                        MutationResult result = session.apply(spec.table(), "DELETE", batch, false, progress);
                        deleted += result.applied();
                        failed += result.failed();
                        progress.addDeleted(result.applied());
                        progress.addFailed(result.failed());
                        addMutationErrors(errors, spec.table(), result);
                        batch.clear();
                    }
                }
            }
            if (!batch.isEmpty()) {
                MutationResult result = session.apply(spec.table(), "DELETE", batch, false, progress);
                deleted += result.applied();
                failed += result.failed();
                progress.addDeleted(result.applied());
                progress.addFailed(result.failed());
                addMutationErrors(errors, spec.table(), result);
            }
        } catch (Exception e) {
            throw KuduErrors.translate(e, "truncate table " + spec.table());
        } finally {
            close(scanner);
        }
        progress.message("truncate complete: deleted " + deleted + ", failed " + failed);
        return new MaintenanceResult("TRUNCATE", rowCount, processed, deleted, failed, rowCount,
                List.copyOf(errors));
    }

    public MaintenanceResult drop(MaintenanceRequest.TablesDrop raw, JobProgress progress) {
        List<String> freshTables = connection.listTables();
        DropPlan plan = planDrop(raw, freshTables);
        progress.checkCanceled();
        if (plan.tables().isEmpty()) {
            throw WorkerException.notFound("no matching non-system tables");
        }
        progress.totalEstimate(plan.tables().size());
        long processed = 0;
        long deleted = 0;
        long failed = 0;
        List<MaintenanceResult.TableError> errors = new ArrayList<>();
        for (String table : plan.tables()) {
            progress.checkCanceled();
            progress.message("dropping " + table);
            try {
                // DdlService 会再次确认表存在并在成功后失效缓存；单表失败不阻断后续表。
                ddl.drop(table, table);
                deleted++;
                progress.addDeleted(1);
            } catch (Exception e) {
                if (isCanceled(e)) {
                    throw (WorkerException) e;
                }
                failed++;
                progress.addFailed(1);
                if (errors.size() < MAX_ERRORS) {
                    errors.add(new MaintenanceResult.TableError(table, safeMessage(e)));
                }
            }
            processed++;
            progress.addProcessed(1);
        }
        progress.message("drop complete: deleted " + deleted + ", failed " + failed);
        return new MaintenanceResult(plan.type(), plan.tables().size(), processed, deleted, failed,
                (long) plan.tables().size(), List.copyOf(errors));
    }

    public static ValidatedTruncate validateTruncate(MaintenanceRequest.Truncate raw) {
        if (raw == null) {
            throw WorkerException.badRequest("truncate request must not be null");
        }
        String table = raw.table() == null ? "" : raw.table().trim();
        DdlValidator.validateTableName(table);
        if (!table.equals(raw.confirm())) {
            throw WorkerException.conflict("CONFIRM_REQUIRED",
                    "confirm must equal the full table name: " + table);
        }
        if (!Boolean.TRUE.equals(raw.acknowledge())) {
            throw WorkerException.conflict("CONFIRM_REQUIRED", "acknowledge=true is required");
        }
        if (raw.maxRows() != null && raw.maxRows() < 1) {
            throw WorkerException.badRequest("max_rows must be positive");
        }
        return new ValidatedTruncate(table, raw.maxRows());
    }

    public static DropPlan planDrop(MaintenanceRequest.TablesDrop raw, List<String> tables) {
        if (raw == null) {
            throw WorkerException.badRequest("drop request must not be null");
        }
        String mode = raw.mode() == null ? "" : raw.mode().trim().toUpperCase(Locale.ROOT);
        if (!List.of("DB", "PREFIX", "SUFFIX").contains(mode)) {
            throw WorkerException.badRequest("mode must be DB, PREFIX or SUFFIX");
        }
        String value = raw.value() == null ? "" : raw.value().trim();
        if (value.isEmpty()) {
            throw WorkerException.badRequest("value must not be blank");
        }
        if (!value.equals(raw.confirm())) {
            throw WorkerException.conflict("CONFIRM_REQUIRED", "confirm must equal value: " + value);
        }
        if (!Boolean.TRUE.equals(raw.acknowledge())) {
            throw WorkerException.conflict("CONFIRM_REQUIRED", "acknowledge=true is required");
        }
        if ("DB".equals(mode)) {
            if (value.contains(".")) {
                throw WorkerException.badRequest("DB value must be the first table-name segment");
            }
            if (TableNameUtil.isSystemTable(value + ".table")) {
                throw WorkerException.badRequest("system databases are read-only");
            }
        }

        LinkedHashSet<String> selected = new LinkedHashSet<>();
        for (String table : tables == null ? List.<String>of() : tables) {
            if (table == null || TableNameUtil.isSystemTable(table)) {
                continue;
            }
            boolean matches = switch (mode) {
                case "DB" -> TableNameUtil.dbOf(table).equalsIgnoreCase(value);
                case "PREFIX" -> TablePrefixMatcher.matches(value, table);
                case "SUFFIX" -> TableSuffixMatcher.matches(value, table);
                default -> false;
            };
            if (matches) {
                selected.add(table);
            }
        }
        List<String> sorted = new ArrayList<>(selected);
        sorted.sort(String.CASE_INSENSITIVE_ORDER);
        String type = switch (mode) {
            case "DB" -> "DROP_DB";
            case "PREFIX" -> "DROP_PREFIX";
            default -> "DROP_SUFFIX";
        };
        return new DropPlan(mode, value, type, List.copyOf(sorted));
    }

    private long countForPreflight(KuduTable table, List<String> keys, int maxRows, JobProgress progress) {
        KuduScanner scanner = null;
        long count = 0;
        try {
            scanner = scanner(table, keys, (long) maxRows + 1L, props.getQuery().getBatchBytes());
            while (scanner.hasMoreRows()) {
                progress.checkCanceled();
                for (RowResult ignored : scanner.nextRows()) {
                    progress.checkCanceled();
                    count++;
                    if (count > maxRows) {
                        return count;
                    }
                }
            }
            return count;
        } catch (Exception e) {
            throw KuduErrors.translate(e, "check row limit for " + table.getName());
        } finally {
            close(scanner);
        }
    }

    private KuduScanner scanner(KuduTable table, List<String> keys, long limit, int batchBytes) {
        return connection.client().newScannerBuilder(table)
                .setProjectedColumnNames(keys)
                .cacheBlocks(false)
                .batchSizeBytes(batchBytes)
                .readMode(AsyncKuduScanner.ReadMode.READ_LATEST)
                .scanRequestTimeout(connection.operationTimeoutMs())
                .limit(limit)
                .build();
    }

    private static Map<String, JsonNode> keyMap(RowResult row, Schema schema) {
        Map<String, JsonNode> values = new java.util.LinkedHashMap<>();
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

    private static void addMutationErrors(List<MaintenanceResult.TableError> errors, String table,
                                          MutationResult result) {
        for (MutationResult.RowError error : result.errors()) {
            if (errors.size() >= MAX_ERRORS) {
                return;
            }
            errors.add(new MaintenanceResult.TableError(table,
                    "row " + error.rowIndex() + " " + error.rowKey() + ": " + error.message()));
        }
    }

    private static boolean isCanceled(Throwable error) {
        return error instanceof WorkerException worker && "JOB_CANCELED".equals(worker.getCode());
    }

    private static String safeMessage(Throwable error) {
        String message = error.getMessage();
        String value = message == null || message.isBlank() ? error.getClass().getSimpleName() : message;
        String normalized = value.replace('\r', ' ').replace('\n', ' ').trim();
        return normalized.length() > 1000 ? normalized.substring(0, 1000) : normalized;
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

    public record ValidatedTruncate(String table, Integer maxRows) {
    }

    public record DropPlan(String mode, String value, String type, List<String> tables) {
    }
}
