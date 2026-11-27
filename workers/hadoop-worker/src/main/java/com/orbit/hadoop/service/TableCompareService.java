package com.orbit.hadoop.service;

import com.orbit.hadoop.config.KuduProperties;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.kudu.KuduErrors;
import com.orbit.hadoop.kudu.TableNameUtil;
import com.orbit.hadoop.model.BatchCompareResult;
import com.orbit.hadoop.model.ClusterConfig;
import com.orbit.hadoop.model.TableCompareRequest;
import com.orbit.hadoop.model.TableCompareResult;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.Schema;
import org.apache.kudu.client.AsyncKuduScanner;
import org.apache.kudu.client.KuduScanner;
import org.apache.kudu.client.KuduTable;
import org.apache.kudu.client.RowResult;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/** 同步的双集群表/库/前缀比对；作业线程可取消，结果不携带全表数据。 */
public class TableCompareService {

    private static final Logger log = LoggerFactory.getLogger(TableCompareService.class);
    private static final int DEFAULT_MAX_ROWS = 200_000;
    private static final int MAX_ROWS_LIMIT = 1_000_000;
    private static final int DEFAULT_SAMPLE_LIMIT = 10;
    private static final int MAX_SAMPLE_LIMIT = 50;

    private final KuduProperties props;

    public TableCompareService(KuduProperties props) {
        this.props = props;
    }

    public Object compare(KuduConnectionManager left, KuduConnectionManager right,
                          ClusterConfig leftCluster, ClusterConfig rightCluster,
                          TableCompareRequest raw, JobProgress progress) {
        Validated spec = validate(raw, leftCluster, rightCluster);
        progress.checkCanceled();
        Context context = new Context(left, right, leftCluster, rightCluster);
        long started = System.currentTimeMillis();
        if (spec.batch()) {
            return compareBatch(context, spec, progress, started);
        }
        TableCompareResult result = comparePair(context, spec.leftTable(), spec.rightTable(), spec, progress, started);
        progress.message(result.message());
        return result;
    }

    private BatchCompareResult compareBatch(Context context, Validated spec, JobProgress progress, long started) {
        List<String> leftTables = BatchComparePlanner.tablesOfDb(context.left().listTables(), spec.leftDb());
        List<String> rightTables = BatchComparePlanner.tablesOfDb(context.right().listTables(), spec.rightDb());
        List<BatchComparePlanner.Pair> pairs = BatchComparePlanner.plan(leftTables, rightTables);
        progress.totalEstimate(pairs.size());
        List<BatchCompareResult.Item> items = new ArrayList<>(pairs.size());
        int consistent = 0;
        int inconsistent = 0;
        int failed = 0;
        for (int index = 0; index < pairs.size(); index++) {
            progress.checkCanceled();
            BatchComparePlanner.Pair pair = pairs.get(index);
            progress.message("comparing " + (index + 1) + "/" + pairs.size() + ": " + pair.shortName());
            BatchCompareResult.Item item = compareOne(context, pair, spec, progress);
            items.add(item);
            switch (item.state()) {
                case "CONSISTENT" -> consistent++;
                case "FAILED" -> {
                    failed++;
                    progress.addFailed(1);
                }
                default -> inconsistent++;
            }
            progress.addProcessed(1);
        }
        String message = pairs.isEmpty()
                ? "no tables to compare"
                : "total " + pairs.size() + ": consistent " + consistent + ", inconsistent " + inconsistent
                        + (failed == 0 ? "" : ", failed " + failed)
                        + (spec.compareData() ? "" : " (schema only)");
        progress.message(message);
        return new BatchCompareResult(spec.mode(), context.leftConfig().id(), context.leftConfig().name(),
                context.rightConfig().id(), context.rightConfig().name(), spec.leftDb(), spec.rightDb(), spec.prefix(),
                inconsistent == 0 && failed == 0, message, pairs.size(), consistent, inconsistent, failed,
                List.copyOf(items), System.currentTimeMillis() - started);
    }

    private BatchCompareResult.Item compareOne(Context context, BatchComparePlanner.Pair pair, Validated spec,
                                               JobProgress progress) {
        long started = System.currentTimeMillis();
        if (pair.leftTable() == null) {
            return new BatchCompareResult.Item(null, pair.rightTable(), "MISSING_IN_LEFT",
                    "table is missing in the left database", null, null, null, null, null, null, 0);
        }
        if (pair.rightTable() == null) {
            return new BatchCompareResult.Item(pair.leftTable(), null, "MISSING_IN_RIGHT",
                    "table is missing in the right database", null, null, null, null, null, null, 0);
        }
        try {
            TableCompareResult result = comparePair(context, pair.leftTable(), pair.rightTable(), spec, progress, started);
            if (!result.schemaEqual() || !result.primaryKeyEqual()) {
                return new BatchCompareResult.Item(pair.leftTable(), pair.rightTable(), "SCHEMA_DIFF", result.message(),
                        result.schemaEqual(), result.left().rows(), result.right().rows(), null, null, null,
                        System.currentTimeMillis() - started);
            }
            if (result.data() == null) {
                return new BatchCompareResult.Item(pair.leftTable(), pair.rightTable(), "CONSISTENT", result.message(),
                        true, result.left().rows(), result.right().rows(), null, null, null,
                        System.currentTimeMillis() - started);
            }
            TableCompareResult.DataDiff data = result.data();
            String state = data.missing() == 0 && data.extra() == 0 && data.mismatch() == 0
                    ? "CONSISTENT" : "DATA_DIFF";
            return new BatchCompareResult.Item(pair.leftTable(), pair.rightTable(), state, result.message(),
                    true, result.left().rows(), result.right().rows(), data.missing(), data.extra(), data.mismatch(),
                    System.currentTimeMillis() - started);
        } catch (Exception e) {
            if (isCanceled(e)) {
                throw asWorkerException(e);
            }
            return new BatchCompareResult.Item(pair.leftTable(), pair.rightTable(), "FAILED", safeMessage(e),
                    null, null, null, null, null, null, System.currentTimeMillis() - started);
        }
    }

    private TableCompareResult comparePair(Context context, String leftName, String rightName, Validated spec,
                                           JobProgress progress, long started) {
        progress.checkCanceled();
        boolean leftExists = context.left().tableExists(leftName);
        boolean rightExists = context.right().tableExists(rightName);
        if (!leftExists || !rightExists) {
            String message = !leftExists && !rightExists ? "both tables are missing"
                    : !leftExists ? "left table does not exist: " + leftName
                    : "right table does not exist: " + rightName;
            return result(false, message,
                    new TableCompareResult.TableSide(context.leftConfig().id(), context.leftConfig().name(),
                            leftName, leftExists, 0, null),
                    new TableCompareResult.TableSide(context.rightConfig().id(), context.rightConfig().name(),
                            rightName, rightExists, 0, null),
                    false, List.of(), List.of(), List.of(), false, List.of(), List.of(), null, started);
        }

        KuduTable leftTable = context.left().table(leftName);
        KuduTable rightTable = context.right().table(rightName);
        Schema leftSchema = leftTable.getSchema();
        Schema rightSchema = rightTable.getSchema();
        Map<String, String> leftSignatures = TableCompareSupport.signatureMap(leftSchema);
        Map<String, String> rightSignatures = TableCompareSupport.signatureMap(rightSchema);
        boolean schemaEqual = leftSignatures.equals(rightSignatures);
        List<TableCompareResult.ColumnDiff> columnDiffs = diffColumns(leftSignatures, rightSignatures);
        List<String> leftPrimaryKey = TableCompareSupport.primaryKeyNames(leftSchema);
        List<String> rightPrimaryKey = TableCompareSupport.primaryKeyNames(rightSchema);
        boolean primaryKeyEqual = leftPrimaryKey.equals(rightPrimaryKey);
        List<String> leftSignature = TableCompareSupport.schemaSignature(leftSchema);
        List<String> rightSignature = TableCompareSupport.schemaSignature(rightSchema);
        TableCompareResult.TableSide leftSide = new TableCompareResult.TableSide(context.leftConfig().id(),
                context.leftConfig().name(), leftName, true, leftSchema.getColumnCount(), null);
        TableCompareResult.TableSide rightSide = new TableCompareResult.TableSide(context.rightConfig().id(),
                context.rightConfig().name(), rightName, true, rightSchema.getColumnCount(), null);

        if (!schemaEqual) {
            return result(false, "schema differs in " + columnDiffs.size() + " column(s); data comparison skipped",
                    leftSide, rightSide, false, leftSignature, rightSignature, columnDiffs,
                    primaryKeyEqual, leftPrimaryKey, rightPrimaryKey, null, started);
        }
        if (!spec.compareData()) {
            String message = primaryKeyEqual ? "schemas match (data comparison disabled)"
                    : "schemas match but primary key order differs";
            return result(primaryKeyEqual, message, leftSide, rightSide, true, leftSignature, rightSignature,
                    columnDiffs, primaryKeyEqual, leftPrimaryKey, rightPrimaryKey, null, started);
        }

        progress.message("scanning left table " + leftName);
        Map<String, StoredRow> leftRows = scanLeft(context.left(), leftTable, leftSchema, spec.maxRows(),
                spec.sampleLimit(), progress);
        progress.checkCanceled();
        progress.message("scanning right table " + rightName);
        DataAccumulator data = scanRight(context.right(), rightTable, rightSchema, leftRows, spec, progress);
        progress.checkCanceled();

        long missing = leftRows.size();
        data.collectMissing(leftRows, spec.sampleLimit());
        boolean dataEqual = missing == 0 && data.extra == 0 && data.mismatch == 0;
        boolean consistent = primaryKeyEqual && dataEqual;
        String detail = "missing " + missing + ", extra " + data.extra + ", mismatch " + data.mismatch;
        String message;
        if (!primaryKeyEqual && !dataEqual) {
            message = "primary key order differs; data differs: " + detail;
        } else if (!primaryKeyEqual) {
            message = "primary key order differs";
        } else if (!dataEqual) {
            message = "data differs: " + detail;
        } else {
            message = data.matched + " row(s) match";
        }
        return result(consistent, message,
                new TableCompareResult.TableSide(context.leftConfig().id(), context.leftConfig().name(), leftName,
                        true, leftSchema.getColumnCount(), (long) data.matched + missing + data.mismatch),
                new TableCompareResult.TableSide(context.rightConfig().id(), context.rightConfig().name(), rightName,
                        true, rightSchema.getColumnCount(), data.rightCount),
                true, leftSignature, rightSignature, columnDiffs, primaryKeyEqual, leftPrimaryKey, rightPrimaryKey,
                new TableCompareResult.DataDiff(data.matched, missing, data.extra, data.mismatch,
                        List.copyOf(data.missingSamples), List.copyOf(data.extraSamples), List.copyOf(data.mismatchSamples)),
                started);
    }

    private Map<String, StoredRow> scanLeft(KuduConnectionManager connection, KuduTable table, Schema schema,
                                            int maxRows, int sampleLimit, JobProgress progress) {
        Map<String, StoredRow> rows = new HashMap<>();
        // 每个哈希桶最多保留 sampleLimit 条短样本，避免为样本保存全表行，同时覆盖分散的差异。
        Map<Integer, Integer> samplesPerBucket = new HashMap<>();
        KuduScanner scanner = null;
        long count = 0;
        try {
            scanner = scanner(connection, table, (long) maxRows + 1L);
            while (scanner.hasMoreRows()) {
                progress.checkCanceled();
                for (RowResult row : scanner.nextRows()) {
                    progress.checkCanceled();
                    count++;
                    progress.addProcessed(1);
                    if (count > maxRows) {
                        throw WorkerException.badRequest("left table row count exceeds max_rows " + maxRows);
                    }
                    String key = TableCompareSupport.canonicalKey(row, schema);
                    String canonical = TableCompareSupport.canonicalRow(row, schema);
                    int bucket = key.hashCode() & 255;
                    int retained = samplesPerBucket.getOrDefault(bucket, 0);
                    String sample = retained < sampleLimit ? TableCompareSupport.abbrev(canonical) : null;
                    if (sample != null) {
                        samplesPerBucket.put(bucket, retained + 1);
                    }
                    rows.put(key, new StoredRow(digest(canonical), sample));
                }
            }
            return rows;
        } catch (Exception e) {
            throw KuduErrors.translate(e, "scan left table " + table.getName());
        } finally {
            close(scanner);
        }
    }

    private DataAccumulator scanRight(KuduConnectionManager connection, KuduTable table, Schema schema,
                                      Map<String, StoredRow> leftRows, Validated spec, JobProgress progress) {
        DataAccumulator data = new DataAccumulator(spec.sampleLimit());
        KuduScanner scanner = null;
        long count = 0;
        try {
            scanner = scanner(connection, table, (long) spec.maxRows() + 1L);
            while (scanner.hasMoreRows()) {
                progress.checkCanceled();
                for (RowResult row : scanner.nextRows()) {
                    progress.checkCanceled();
                    count++;
                    progress.addProcessed(1);
                    if (count > spec.maxRows()) {
                        throw WorkerException.badRequest("right table row count exceeds max_rows " + spec.maxRows());
                    }
                    String key = TableCompareSupport.canonicalKey(row, schema);
                    String canonical = TableCompareSupport.canonicalRow(row, schema);
                    StoredRow source = leftRows.remove(key);
                    if (source == null) {
                        data.extra++;
                        data.addExtra(new TableCompareResult.DiffSample(TableCompareSupport.abbrev(key), null,
                                TableCompareSupport.abbrev(canonical)));
                    } else if (!source.digest().equals(digest(canonical))) {
                        data.mismatch++;
                        data.addMismatch(new TableCompareResult.DiffSample(TableCompareSupport.abbrev(key),
                                source.sample() == null ? "[left row sample not retained]" : source.sample(),
                                TableCompareSupport.abbrev(canonical)));
                    } else {
                        data.matched++;
                    }
                }
            }
            data.rightCount = count;
            return data;
        } catch (Exception e) {
            throw KuduErrors.translate(e, "scan right table " + table.getName());
        } finally {
            close(scanner);
        }
    }

    private KuduScanner scanner(KuduConnectionManager connection, KuduTable table, long limit) {
        return connection.client().newScannerBuilder(table)
                .cacheBlocks(false)
                .batchSizeBytes(Math.max(65536, props.getQuery().getBatchBytes()))
                .readMode(AsyncKuduScanner.ReadMode.READ_LATEST)
                .scanRequestTimeout(connection.operationTimeoutMs())
                .limit(limit)
                .build();
    }

    public static Validated validate(TableCompareRequest raw, ClusterConfig leftCluster, ClusterConfig rightCluster) {
        if (raw == null || leftCluster == null || rightCluster == null) {
            throw WorkerException.badRequest("compare request and both cluster configs are required");
        }
        String mode = raw.mode() == null || raw.mode().isBlank()
                ? "table" : raw.mode().trim().toLowerCase(Locale.ROOT);
        int maxRows = raw.maxRows() == null ? DEFAULT_MAX_ROWS : raw.maxRows();
        if (maxRows < 1 || maxRows > MAX_ROWS_LIMIT) {
            throw WorkerException.badRequest("max_rows must be in 1.." + MAX_ROWS_LIMIT);
        }
        int sampleLimit = raw.sampleLimit() == null ? DEFAULT_SAMPLE_LIMIT : raw.sampleLimit();
        if (sampleLimit < 0 || sampleLimit > MAX_SAMPLE_LIMIT) {
            throw WorkerException.badRequest("sample_limit must be in 0.." + MAX_SAMPLE_LIMIT);
        }
        boolean compareData = raw.compareData() == null || raw.compareData();
        return switch (mode) {
            case "table" -> {
                String leftTable = requireTable(raw.leftTable(), "left_table");
                String rightTable = requireTable(raw.rightTable(), "right_table");
                requireDifferent(leftCluster, rightCluster, leftTable, rightTable);
                yield new Validated(mode, leftTable, rightTable, null, null, null, compareData, maxRows, sampleLimit);
            }
            case "database" -> {
                String leftDb = requireDb(raw.leftDb(), "left_db");
                String rightDb = requireDb(raw.rightDb(), "right_db");
                requireDifferent(leftCluster, rightCluster, leftDb, rightDb);
                yield new Validated(mode, null, null, leftDb, rightDb, null, compareData, maxRows, sampleLimit);
            }
            case "prefix" -> {
                String leftDb = requireDb(raw.leftDb(), "left_db");
                String prefix = requirePrefix(raw.prefix());
                String rightDb = prefix + leftDb;
                requireDifferent(leftCluster, rightCluster, leftDb, rightDb);
                yield new Validated(mode, null, null, leftDb, rightDb, prefix, compareData, maxRows, sampleLimit);
            }
            default -> throw WorkerException.badRequest("unsupported compare mode: " + raw.mode());
        };
    }

    private static void requireDifferent(ClusterConfig left, ClusterConfig right, String leftName, String rightName) {
        if (ObjectsEquals(left.id(), right.id()) && leftName.equalsIgnoreCase(rightName)) {
            throw WorkerException.badRequest("left and right compare targets are identical");
        }
    }

    private static boolean ObjectsEquals(String left, String right) {
        return left != null && left.equals(right);
    }

    private static String requireTable(String raw, String label) {
        String table = raw == null ? "" : raw.trim();
        DdlValidator.validateTableName(table);
        if (table.isEmpty()) {
            throw WorkerException.badRequest(label + " is required");
        }
        return table;
    }

    private static String requireDb(String raw, String label) {
        if (raw == null || raw.isBlank()) {
            throw WorkerException.badRequest(label + " is required");
        }
        String db = raw.trim();
        if (db.contains(".")) {
            throw WorkerException.badRequest(label + " must not contain a dot");
        }
        if (TableNameUtil.isSystemTable(db + ".table")) {
            throw WorkerException.badRequest("system databases cannot be compared");
        }
        return db;
    }

    private static String requirePrefix(String raw) {
        if (raw == null || raw.isBlank()) {
            throw WorkerException.badRequest("prefix is required");
        }
        String prefix = raw.trim();
        if (prefix.contains(".") || !prefix.matches("\\S+")) {
            throw WorkerException.badRequest("prefix must not contain whitespace or a dot");
        }
        return prefix;
    }

    private static TableCompareResult result(boolean consistent, String message, TableCompareResult.TableSide left,
                                             TableCompareResult.TableSide right, boolean schemaEqual,
                                             List<String> leftSchema, List<String> rightSchema,
                                             List<TableCompareResult.ColumnDiff> diffs, boolean primaryKeyEqual,
                                             List<String> leftPrimaryKey, List<String> rightPrimaryKey,
                                             TableCompareResult.DataDiff data, long started) {
        return new TableCompareResult(consistent, message, left, right, schemaEqual, leftSchema, rightSchema, diffs,
                primaryKeyEqual, leftPrimaryKey, rightPrimaryKey, data, System.currentTimeMillis() - started);
    }

    private static List<TableCompareResult.ColumnDiff> diffColumns(Map<String, String> left, Map<String, String> right) {
        List<TableCompareResult.ColumnDiff> diffs = new ArrayList<>();
        for (Map.Entry<String, String> entry : left.entrySet()) {
            String other = right.get(entry.getKey());
            if (other == null) {
                diffs.add(new TableCompareResult.ColumnDiff("MISSING_IN_RIGHT", entry.getKey(), entry.getValue(), null));
            } else if (!other.equals(entry.getValue())) {
                diffs.add(new TableCompareResult.ColumnDiff("CHANGED", entry.getKey(), entry.getValue(), other));
            }
        }
        for (Map.Entry<String, String> entry : right.entrySet()) {
            if (!left.containsKey(entry.getKey())) {
                diffs.add(new TableCompareResult.ColumnDiff("EXTRA_IN_RIGHT", entry.getKey(), null, entry.getValue()));
            }
        }
        diffs.sort(Comparator.comparing(TableCompareResult.ColumnDiff::name));
        return diffs;
    }

    private static String digest(String value) {
        try {
            byte[] bytes = MessageDigest.getInstance("SHA-256").digest(value.getBytes(StandardCharsets.UTF_8));
            StringBuilder hex = new StringBuilder(bytes.length * 2);
            for (byte item : bytes) {
                hex.append(Character.forDigit((item >> 4) & 15, 16)).append(Character.forDigit(item & 15, 16));
            }
            return hex.toString();
        } catch (NoSuchAlgorithmException impossible) {
            throw new IllegalStateException(impossible);
        }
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
        return error instanceof WorkerException worker ? worker : WorkerException.canceled("job was canceled");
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

    private record Context(KuduConnectionManager left, KuduConnectionManager right,
                           ClusterConfig leftConfig, ClusterConfig rightConfig) {
    }

    public record Validated(String mode, String leftTable, String rightTable, String leftDb, String rightDb,
                            String prefix, boolean compareData, int maxRows, int sampleLimit) {
        public boolean batch() {
            return "database".equals(mode) || "prefix".equals(mode);
        }
    }

    private record StoredRow(String digest, String sample) {
    }

    private static final class DataAccumulator {
        private final int sampleLimit;
        private long matched;
        private long extra;
        private long mismatch;
        private long rightCount;
        private final List<TableCompareResult.DiffSample> missingSamples = new ArrayList<>();
        private final List<TableCompareResult.DiffSample> extraSamples = new ArrayList<>();
        private final List<TableCompareResult.DiffSample> mismatchSamples = new ArrayList<>();

        private DataAccumulator(int sampleLimit) {
            this.sampleLimit = sampleLimit;
        }

        private void addExtra(TableCompareResult.DiffSample sample) {
            if (extraSamples.size() < sampleLimit) {
                extraSamples.add(sample);
            }
        }

        private void addMismatch(TableCompareResult.DiffSample sample) {
            if (mismatchSamples.size() < sampleLimit) {
                mismatchSamples.add(sample);
            }
        }

        private void collectMissing(Map<String, StoredRow> leftover, int limit) {
            for (Map.Entry<String, StoredRow> entry : leftover.entrySet()) {
                if (missingSamples.size() >= limit) {
                    break;
                }
                if (entry.getValue().sample() != null) {
                    missingSamples.add(new TableCompareResult.DiffSample(TableCompareSupport.abbrev(entry.getKey()),
                            entry.getValue().sample(), null));
                }
            }
        }
    }
}
