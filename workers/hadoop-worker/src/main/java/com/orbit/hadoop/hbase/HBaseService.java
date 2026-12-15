package com.orbit.hadoop.hbase;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.annotation.JsonNaming;
import com.orbit.hadoop.config.DataSourceProperties;
import com.orbit.hadoop.job.ErrorTranslator;
import com.orbit.hadoop.job.JobJson;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.job.TestRunResponse;
import com.orbit.hadoop.job.TestTargetResult;
import com.orbit.hadoop.model.WorkerException;
import org.apache.hadoop.hbase.Cell;
import org.apache.hadoop.hbase.CellUtil;
import org.apache.hadoop.hbase.ClusterMetrics;
import org.apache.hadoop.hbase.NamespaceDescriptor;
import org.apache.hadoop.hbase.TableName;
import org.apache.hadoop.hbase.client.Admin;
import org.apache.hadoop.hbase.client.ColumnFamilyDescriptor;
import org.apache.hadoop.hbase.client.ColumnFamilyDescriptorBuilder;
import org.apache.hadoop.hbase.client.Connection;
import org.apache.hadoop.hbase.client.Delete;
import org.apache.hadoop.hbase.client.Get;
import org.apache.hadoop.hbase.client.Put;
import org.apache.hadoop.hbase.client.Result;
import org.apache.hadoop.hbase.client.ResultScanner;
import org.apache.hadoop.hbase.client.Scan;
import org.apache.hadoop.hbase.client.Table;
import org.apache.hadoop.hbase.client.TableDescriptor;
import org.apache.hadoop.hbase.client.TableDescriptorBuilder;
import org.apache.hadoop.hbase.io.compress.Compression;
import org.apache.hadoop.hbase.regionserver.BloomType;
import org.apache.hadoop.hbase.util.Bytes;

import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Base64;
import java.util.Collections;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Random;
import java.util.Set;
import java.util.UUID;
import java.util.regex.Pattern;

public class HBaseService {

    private static final Pattern NAMESPACE_PATTERN = Pattern.compile("^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$");
    private static final Pattern TABLE_PATTERN = Pattern.compile("^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$");
    private static final Pattern FAMILY_PATTERN = Pattern.compile("^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$");
    private static final Random RANDOM = new Random();

    private final HBaseConnectionManager connection;
    private final HBaseConfig config;
    private final DataSourceProperties.Hbase props;

    public HBaseService(HBaseConnectionManager connection, HBaseConfig config, DataSourceProperties.Hbase props) {
        this.connection = connection;
        this.config = config;
        this.props = props == null ? new DataSourceProperties.Hbase() : props;
    }

    public HBaseProbe probe() {
        long start = System.currentTimeMillis();
        return connection.withConnection(conn -> {
            try (Admin admin = conn.getAdmin()) {
                String version = "";
                try {
                    ClusterMetrics metrics = admin.getClusterMetrics();
                    if (metrics != null && metrics.getHBaseVersion() != null) {
                        version = metrics.getHBaseVersion();
                    }
                } catch (Exception e) {
                    version = "unknown";
                }
                int namespaces = admin.listNamespaceDescriptors().length;
                return new HBaseProbe(true, version, namespaces, System.currentTimeMillis() - start);
            }
        });
    }

    public NamespaceList listNamespaces() {
        return connection.withConnection(conn -> {
            try (Admin admin = conn.getAdmin()) {
                List<String> names = new ArrayList<>();
                for (NamespaceDescriptor descriptor : admin.listNamespaceDescriptors()) {
                    if (config.isNamespaceInScope(descriptor.getName())) {
                        names.add(descriptor.getName());
                    }
                }
                Collections.sort(names);
                return new NamespaceList(names);
            }
        });
    }

    public OperationResult createNamespace(JsonNode request) {
        String namespace = requireNamespace(JobJson.requiredText(request, "namespace"));
        return connection.withConnection(conn -> {
            try (Admin admin = conn.getAdmin()) {
                if (containsNamespace(admin, namespace)) {
                    throw WorkerException.conflict("RESOURCE_EXISTS", "namespace already exists: " + namespace);
                }
                admin.createNamespace(NamespaceDescriptor.create(namespace).build());
                return new OperationResult(namespace, true, 0);
            }
        });
    }

    public OperationResult deleteNamespace(JsonNode request) {
        String namespace = requireNamespace(JobJson.requiredText(request, "namespace"));
        if ("default".equals(namespace) || "hbase".equals(namespace)) {
            throw WorkerException.badRequest("HBase system namespace cannot be deleted: " + namespace);
        }
        JobJson.requireConfirm(request, namespace);
        return connection.withConnection(conn -> {
            try (Admin admin = conn.getAdmin()) {
                if (!containsNamespace(admin, namespace)) {
                    throw WorkerException.notFound("namespace not found: " + namespace);
                }
                TableName[] tables = admin.listTableNamesByNamespace(namespace);
                if (tables != null && tables.length > 0) {
                    throw WorkerException.conflict("NAMESPACE_NOT_EMPTY",
                            "namespace still contains " + tables.length + " table(s)");
                }
                admin.deleteNamespace(namespace);
                return new OperationResult(namespace, true, 0);
            }
        });
    }

    public TableList listTables(JsonNode request) {
        String namespace = JobJson.optionalText(request, "namespace");
        final String filterNamespace = namespace == null || namespace.isEmpty() ? null : requireNamespace(namespace);
        return connection.withConnection(conn -> {
            try (Admin admin = conn.getAdmin()) {
                List<TableInfo> tables = new ArrayList<>();
                for (TableName name : admin.listTableNames()) {
                    if (!config.isNamespaceInScope(name.getNamespaceAsString())) {
                        continue;
                    }
                    if (filterNamespace != null && !filterNamespace.equals(name.getNamespaceAsString())) {
                        continue;
                    }
                    tables.add(new TableInfo(name.getNamespaceAsString(), name.getNameAsString(),
                            name.getNamespaceAsString() + ":" + name.getNameAsString()));
                }
                tables.sort(java.util.Comparator.comparing(TableInfo::fullName));
                return new TableList(filterNamespace, tables);
            }
        });
    }

    public TableDescribe describeTable(JsonNode request) {
        TableTarget target = tableTarget(request, true);
        return connection.withConnection(conn -> describeTable(conn, target));
    }

    private TableDescribe describeTable(Connection conn, TableTarget target) throws Exception {
        try (Admin admin = conn.getAdmin()) {
            TableDescriptor descriptor;
            try {
                descriptor = admin.getDescriptor(target.tableName());
            } catch (Exception e) {
                if (e.getClass().getSimpleName().contains("NotFound")) {
                    throw WorkerException.notFound("HBase table not found: " + target.fullName());
                }
                throw e;
            }
            List<FamilyInfo> families = new ArrayList<>();
            for (ColumnFamilyDescriptor family : descriptor.getColumnFamilies()) {
                families.add(toFamilyInfo(family));
            }
            return new TableDescribe(target.namespace(), target.table(), target.fullName(), families);
        }
    }

    public OperationResult createTable(JsonNode request) {
        TableTarget target = tableTarget(request, false);
        JsonNode familiesNode = JobJson.optionalNode(request, "column_families");
        if (familiesNode == null || !familiesNode.isArray() || familiesNode.isEmpty()) {
            throw WorkerException.badRequest("column_families must contain at least one column family");
        }
        List<ColumnFamilyDescriptor> families = new ArrayList<>();
        for (JsonNode familyNode : familiesNode) {
            if (!familyNode.isObject()) {
                throw WorkerException.badRequest("column family entries must be objects");
            }
            families.add(buildFamilyDescriptor(familyNode));
        }
        List<String> splitKeys = JobJson.optionalTextList(request, "split_keys");
        return connection.withConnection(conn -> {
            try (Admin admin = conn.getAdmin()) {
                if (tableExists(admin, target.tableName())) {
                    throw WorkerException.conflict("RESOURCE_EXISTS", "table already exists: " + target.fullName());
                }
                TableDescriptorBuilder builder = TableDescriptorBuilder.newBuilder(target.tableName());
                for (ColumnFamilyDescriptor family : families) {
                    builder.setColumnFamily(family);
                }
                TableDescriptor descriptor = builder.build();
                if (splitKeys.isEmpty()) {
                    admin.createTable(descriptor);
                } else {
                    byte[][] splits = new byte[splitKeys.size()][];
                    for (int index = 0; index < splitKeys.size(); index++) {
                        splits[index] = Bytes.toBytes(splitKeys.get(index));
                    }
                    admin.createTable(descriptor, splits);
                }
                return new OperationResult(target.fullName(), true, 0);
            }
        });
    }

    public OperationResult dropTable(JsonNode request) {
        TableTarget target = tableTarget(request, false);
        JobJson.requireConfirm(request, target.fullName());
        return connection.withConnection(conn -> {
            try (Admin admin = conn.getAdmin()) {
                if (!tableExists(admin, target.tableName())) {
                    throw WorkerException.notFound("HBase table not found: " + target.fullName());
                }
                if (admin.isTableEnabled(target.tableName())) {
                    admin.disableTable(target.tableName());
                }
                admin.deleteTable(target.tableName());
                return new OperationResult(target.fullName(), true, 0);
            }
        });
    }

    public OperationResult truncateTable(JsonNode request) {
        TableTarget target = tableTarget(request, false);
        JobJson.requireConfirm(request, target.fullName());
        return connection.withConnection(conn -> {
            try (Admin admin = conn.getAdmin()) {
                if (!tableExists(admin, target.tableName())) {
                    throw WorkerException.notFound("HBase table not found: " + target.fullName());
                }
                TableDescriptor descriptor = admin.getDescriptor(target.tableName());
                if (admin.isTableEnabled(target.tableName())) {
                    admin.disableTable(target.tableName());
                }
                admin.deleteTable(target.tableName());
                admin.createTable(descriptor);
                return new OperationResult(target.fullName(), true, 0);
            }
        });
    }

    public RowResult getRow(JsonNode request) {
        TableTarget target = tableTarget(request, true);
        String rowKey = JobJson.requiredText(request, "row_key");
        String encoding = normalizeEncoding(JobJson.optionalText(request, "encoding"));
        List<String> families = JobJson.optionalTextList(request, "families");
        return connection.withConnection(conn -> {
            try (Table table = conn.getTable(target.tableName())) {
                Get get = new Get(decode(rowKey, encoding));
                for (String family : families) {
                    get.addFamily(Bytes.toBytes(requireFamilyName(family)));
                }
                Result result = table.get(get);
                return new RowResult(rowKey, toCells(result));
            }
        });
    }

    public ScanResult scanRows(JsonNode request, JobProgress progress) {
        TableTarget target = tableTarget(request, true);
        String startRow = JobJson.optionalText(request, "start_row");
        String stopRow = JobJson.optionalText(request, "stop_row");
        String prefix = JobJson.optionalText(request, "prefix");
        int limit = JobJson.intInRange(request, "limit", 100, 1, props.getScanMaxRows());
        List<String> families = JobJson.optionalTextList(request, "families");
        return connection.withConnection(conn -> {
            try (Table table = conn.getTable(target.tableName())) {
                Scan scan = new Scan();
                if (prefix != null && !prefix.isEmpty()) {
                    scan.setRowPrefixFilter(Bytes.toBytes(prefix));
                } else {
                    if (startRow != null && !startRow.isEmpty()) {
                        scan.withStartRow(Bytes.toBytes(startRow));
                    }
                    if (stopRow != null && !stopRow.isEmpty()) {
                        scan.withStopRow(Bytes.toBytes(stopRow));
                    }
                }
                for (String family : families) {
                    scan.addFamily(Bytes.toBytes(requireFamilyName(family)));
                }
                scan.setCaching(Math.min(limit, 100));
                scan.setLimit(limit);
                List<RowResult> rows = new ArrayList<>();
                boolean truncated = false;
                long totalBytes = 0;
                try (ResultScanner scanner = table.getScanner(scan)) {
                    for (Result result : scanner) {
                        if (progress != null) {
                            progress.checkCanceled();
                        }
                        RowResult row = toRowResult(result);
                        for (CellInfo cell : row.cells()) {
                            totalBytes += cell.valueBase64().length();
                        }
                        rows.add(row);
                        if (rows.size() >= limit || totalBytes >= props.getScanMaxBytes()) {
                            truncated = rows.size() >= limit || totalBytes >= props.getScanMaxBytes();
                            break;
                        }
                    }
                }
                return new ScanResult(rows, rows.size(), truncated);
            }
        });
    }

    public OperationResult putRows(JsonNode request, JobProgress progress) {
        TableTarget target = tableTarget(request, false);
        JobJson.requireConfirm(request, target.fullName());
        JsonNode rowsNode = JobJson.optionalNode(request, "rows");
        if (rowsNode == null || !rowsNode.isArray() || rowsNode.isEmpty()) {
            throw WorkerException.badRequest("rows must contain at least one row");
        }
        if (rowsNode.size() > 1000) {
            throw WorkerException.badRequest("at most 1000 rows can be written at once");
        }
        List<Put> puts = new ArrayList<>();
        for (JsonNode rowNode : rowsNode) {
            if (!rowNode.isObject()) {
                throw WorkerException.badRequest("each row must be a JSON object");
            }
            String rowKey = rowText(rowNode, "row_key", "rowKey");
            if (rowKey == null || rowKey.isEmpty()) {
                throw WorkerException.badRequest("row_key is required");
            }
            String rowEncoding = normalizeEncoding(JobJson.optionalText(rowNode, "encoding"));
            Put put = new Put(decode(rowKey, rowEncoding));
            JsonNode cellsNode = rowNode.get("cells");
            if (cellsNode == null || !cellsNode.isArray() || cellsNode.isEmpty()) {
                throw WorkerException.badRequest("each row requires at least one cell");
            }
            for (JsonNode cellNode : cellsNode) {
                if (!cellNode.isObject()) {
                    throw WorkerException.badRequest("cell entries must be objects");
                }
                String family = requireFamilyName(JobJson.requiredText(cellNode, "family"));
                String qualifier = JobJson.optionalText(cellNode, "qualifier");
                if (qualifier == null) {
                    qualifier = "";
                }
                String valueText = JobJson.optionalText(cellNode, "value");
                if (valueText == null) {
                    valueText = "";
                }
                String cellEncoding = normalizeEncoding(JobJson.optionalText(cellNode, "encoding"));
                long timestamp = JobJson.optionalLong(cellNode, "timestamp", 0L);
                byte[] value = decode(valueText, cellEncoding);
                if (timestamp > 0) {
                    put.addColumn(Bytes.toBytes(family), Bytes.toBytes(qualifier), timestamp, value);
                } else {
                    put.addColumn(Bytes.toBytes(family), Bytes.toBytes(qualifier), value);
                }
            }
            puts.add(put);
        }
        return connection.withConnection(conn -> {
            try (Table table = conn.getTable(target.tableName())) {
                int applied = 0;
                int batchSize = Math.max(1, props.getBatchSize());
                for (int start = 0; start < puts.size(); start += batchSize) {
                    if (progress != null) {
                        progress.checkCanceled();
                    }
                    List<Put> batch = puts.subList(start, Math.min(start + batchSize, puts.size()));
                    table.put(batch);
                    applied += batch.size();
                    if (progress != null) {
                        progress.addProcessed(batch.size());
                    }
                }
                return new OperationResult(target.fullName(), true, applied);
            }
        });
    }

    public OperationResult deleteRow(JsonNode request) {
        TableTarget target = tableTarget(request, false);
        JobJson.requireConfirm(request, target.fullName());
        String rowKey = JobJson.requiredText(request, "row_key");
        String encoding = normalizeEncoding(JobJson.optionalText(request, "encoding"));
        String family = JobJson.optionalText(request, "family");
        String qualifier = JobJson.optionalText(request, "qualifier");
        long timestamp = JobJson.optionalLong(request, "timestamp", 0L);
        return connection.withConnection(conn -> {
            try (Table table = conn.getTable(target.tableName())) {
                Delete delete = new Delete(decode(rowKey, encoding));
                if (family != null && !family.isEmpty()) {
                    byte[] familyBytes = Bytes.toBytes(requireFamilyName(family));
                    if (qualifier != null) {
                        byte[] qualifierBytes = Bytes.toBytes(qualifier);
                        if (timestamp > 0) {
                            delete.addColumn(familyBytes, qualifierBytes, timestamp);
                        } else {
                            delete.addColumns(familyBytes, qualifierBytes);
                        }
                    } else if (timestamp > 0) {
                        delete.addFamily(familyBytes, timestamp);
                    } else {
                        delete.addFamily(familyBytes);
                    }
                }
                table.delete(delete);
                return new OperationResult(target.fullName(), true, 1);
            }
        });
    }

    public TestRunResponse testRun(JsonNode request, JobProgress progress) {
        JsonNode actionsNode = JobJson.optionalNode(request, "actions");
        if (actionsNode == null || !actionsNode.isObject()) {
            throw WorkerException.badRequest("actions must be a JSON object");
        }
        List<String> targets = JobJson.optionalTextList(request, "targets");
        if (targets.isEmpty() || targets.size() > 20) {
            throw WorkerException.badRequest("targets must contain 1-20 tables");
        }
        HBaseTestActions spec = HBaseTestActions.from(actionsNode);
        spec.validate();
        if (progress != null) {
            progress.totalEstimate((long) targets.size() * spec.enabledActions());
        }
        return connection.withConnection(conn -> {
            List<TestTargetResult> results = new ArrayList<>();
            for (String rawTarget : targets) {
                if (progress != null) {
                    progress.checkCanceled();
                }
                String value = rawTarget.trim();
                String namespace = "default";
                String table = value;
                int colon = value.indexOf(':');
                if (colon >= 0) {
                    namespace = value.substring(0, colon);
                    table = value.substring(colon + 1);
                }
                namespace = requireNamespace(namespace);
                table = requireTableName(table);
                config.requireNamespaceInScope(namespace);
                TableTarget target = new TableTarget(namespace, table);
                if (progress != null) {
                    progress.message("testing " + target.fullName());
                }
                try {
                    results.add(testTarget(conn, target, spec, progress));
                } catch (WorkerException e) {
                    if ("JOB_CANCELED".equals(e.getCode())) {
                        throw e;
                    }
                    if (progress != null) {
                        progress.addFailed(1);
                    }
                    results.add(new TestTargetResult(target.fullName(), 0, 0, 0, null, 1, e.getMessage()));
                } catch (Exception e) {
                    if (progress != null) {
                        progress.addFailed(1);
                    }
                    results.add(new TestTargetResult(target.fullName(), 0, 0, 0, null, 1,
                            ErrorTranslator.safeMessage(e)));
                }
            }
            if (progress != null) {
                progress.message("HBase test actions complete for " + results.size() + " target(s)");
            }
            return new TestRunResponse(List.copyOf(results), "completed HBase test actions");
        });
    }

    private TestTargetResult testTarget(Connection conn, TableTarget target, HBaseTestActions spec,
                                        JobProgress progress) throws Exception {
        TableDescribe describe = describeTable(conn, target);
        if (describe.columnFamilies().isEmpty()) {
            throw WorkerException.badRequest("table has no column families: " + target.fullName());
        }
        String primaryFamily = describe.columnFamilies().get(0).name();
        int added = 0;
        int modified = 0;
        int deleted = 0;
        int failed = 0;
        String addedFamily = null;
        List<String> notes = new ArrayList<>();
        if (spec.putRows) {
            if (progress != null) {
                progress.checkCanceled();
            }
            try {
                try (Table table = conn.getTable(target.tableName())) {
                    long unique = System.currentTimeMillis();
                    for (int index = 0; index < spec.putCount; index++) {
                        if (progress != null) {
                            progress.checkCanceled();
                        }
                        String rowKey = "bk_" + unique + "_" + index + "_" + randomSuffix();
                        Put put = new Put(Bytes.toBytes(rowKey));
                        put.addColumn(Bytes.toBytes(primaryFamily), Bytes.toBytes("v"),
                                Bytes.toBytes("bk_" + UUID.randomUUID().toString().replace("-", "").substring(0, 12)));
                        table.put(put);
                        added++;
                        if (progress != null) {
                            progress.addProcessed(1);
                        }
                    }
                }
            } catch (Exception e) {
                failed++;
                if (progress != null) {
                    progress.addFailed(1);
                }
                notes.add("put rows failed: " + ErrorTranslator.safeMessage(e));
            }
        }
        if (spec.deleteRows) {
            if (progress != null) {
                progress.checkCanceled();
            }
            try {
                List<String> rowKeys = sampleRowKeys(conn, target, Math.max(spec.deleteCount * 2, 20));
                if (rowKeys.isEmpty()) {
                    notes.add("delete rows skipped: no rows");
                    recordProcessed(progress, false);
                } else {
                    Collections.shuffle(rowKeys, RANDOM);
                    int limit = Math.min(spec.deleteCount, rowKeys.size());
                    try (Table table = conn.getTable(target.tableName())) {
                        List<Delete> deletes = new ArrayList<>();
                        for (int index = 0; index < limit; index++) {
                            if (progress != null) {
                                progress.checkCanceled();
                            }
                            deletes.add(new Delete(Bytes.toBytes(rowKeys.get(index))));
                        }
                        table.delete(deletes);
                    }
                    deleted += limit;
                    if (progress != null) {
                        progress.addProcessed(limit);
                        progress.addDeleted(limit);
                    }
                }
            } catch (Exception e) {
                failed++;
                if (progress != null) {
                    progress.addFailed(1);
                }
                notes.add("delete rows failed: " + ErrorTranslator.safeMessage(e));
            }
        }
        if (spec.addColumnFamily) {
            if (progress != null) {
                progress.checkCanceled();
            }
            try {
                String family = requireFamilyName(spec.columnFamily);
                boolean exists = describe.columnFamilies().stream().anyMatch(item -> item.name().equals(family));
                if (exists) {
                    notes.add("add column family skipped: already exists " + family);
                    recordProcessed(progress, false);
                } else {
                    try (Admin admin = conn.getAdmin()) {
                        admin.addColumnFamily(target.tableName(),
                                ColumnFamilyDescriptorBuilder.newBuilder(Bytes.toBytes(family)).build());
                    }
                    addedFamily = family;
                    modified++;
                    recordProcessed(progress, false);
                }
            } catch (Exception e) {
                failed++;
                recordProcessed(progress, true);
                notes.add("add column family failed: " + ErrorTranslator.safeMessage(e));
            }
        }
        String message = notes.isEmpty() ? null : String.join("; ", notes);
        if (message != null && message.length() > 1000) {
            message = message.substring(0, 1000);
        }
        return new TestTargetResult(target.fullName(), deleted, added, modified, addedFamily, failed, message);
    }

    private List<String> sampleRowKeys(Connection conn, TableTarget target, int limit) throws Exception {
        List<String> keys = new ArrayList<>();
        try (Table table = conn.getTable(target.tableName())) {
            Scan scan = new Scan();
            scan.setLimit(limit);
            scan.setCaching(Math.min(limit, 100));
            try (ResultScanner scanner = table.getScanner(scan)) {
                for (Result result : scanner) {
                    keys.add(Bytes.toString(result.getRow()));
                    if (keys.size() >= limit) {
                        break;
                    }
                }
            }
        }
        return keys;
    }

    private static List<CellInfo> toCells(Result result) {
        List<CellInfo> cells = new ArrayList<>();
        if (result == null || result.rawCells() == null) {
            return cells;
        }
        for (Cell cell : result.rawCells()) {
            byte[] family = CellUtil.cloneFamily(cell);
            byte[] qualifier = CellUtil.cloneQualifier(cell);
            byte[] value = CellUtil.cloneValue(cell);
            cells.add(new CellInfo(Bytes.toString(family), Bytes.toString(qualifier),
                    new String(value, StandardCharsets.UTF_8),
                    Base64.getEncoder().encodeToString(value), cell.getTimestamp()));
        }
        return cells;
    }

    private static RowResult toRowResult(Result result) {
        String rowKey = result.getRow() == null ? "" : Bytes.toString(result.getRow());
        return new RowResult(rowKey, toCells(result));
    }

    private TableTarget tableTarget(JsonNode request, boolean allowNamespaceFilter) {
        String namespace = JobJson.optionalText(request, "namespace");
        String table = JobJson.requiredText(request, "table");
        if (namespace == null || namespace.isEmpty()) {
            namespace = "default";
        }
        if (table.contains(":")) {
            String[] parts = table.split(":", 2);
            namespace = parts[0];
            table = parts[1];
        }
        namespace = requireNamespace(namespace);
        table = requireTableName(table);
        config.requireNamespaceInScope(namespace);
        return new TableTarget(namespace, table);
    }

    private String requireNamespace(String raw) {
        String value = raw == null ? "" : raw.trim();
        if (!NAMESPACE_PATTERN.matcher(value).matches()) {
            throw WorkerException.badRequest("invalid HBase namespace: " + raw);
        }
        return value;
    }

    private static String requireTableName(String raw) {
        String value = raw == null ? "" : raw.trim();
        if (!TABLE_PATTERN.matcher(value).matches()) {
            throw WorkerException.badRequest("invalid HBase table name: " + raw);
        }
        return value;
    }

    private static String requireFamilyName(String raw) {
        String value = raw == null ? "" : raw.trim();
        if (!FAMILY_PATTERN.matcher(value).matches()) {
            throw WorkerException.badRequest("invalid HBase column family: " + raw);
        }
        return value;
    }

    private static boolean containsNamespace(Admin admin, String namespace) throws Exception {
        for (NamespaceDescriptor descriptor : admin.listNamespaceDescriptors()) {
            if (descriptor.getName().equals(namespace)) {
                return true;
            }
        }
        return false;
    }

    private static boolean tableExists(Admin admin, TableName tableName) throws Exception {
        Set<String> names = new HashSet<>();
        for (TableName name : admin.listTableNames()) {
            names.add(name.getNamespaceAsString() + ":" + name.getNameAsString());
        }
        return names.contains(tableName.getNamespaceAsString() + ":" + tableName.getNameAsString());
    }

    private FamilyInfo toFamilyInfo(ColumnFamilyDescriptor family) {
        return new FamilyInfo(family.getNameAsString(), family.getMaxVersions(), family.getMinVersions(),
                family.getTimeToLive(), family.getCompressionType() == null ? "" : family.getCompressionType().name(),
                family.getBloomFilterType() == null ? "" : family.getBloomFilterType().name(),
                family.getBlocksize(), family.isBlockCacheEnabled(), family.isInMemory());
    }

    private ColumnFamilyDescriptor buildFamilyDescriptor(JsonNode node) {
        if (node == null || !node.isObject()) {
            throw WorkerException.badRequest("column family entries must be objects");
        }
        String name = requireFamilyName(JobJson.requiredText(node, "name"));
        ColumnFamilyDescriptorBuilder builder = ColumnFamilyDescriptorBuilder.newBuilder(Bytes.toBytes(name));
        int maxVersions = JobJson.optionalInt(node, "max_versions", 1);
        if (maxVersions < 1 || maxVersions > 1000000) {
            throw WorkerException.badRequest("max_versions must be positive");
        }
        builder.setMaxVersions(maxVersions);
        int minVersions = JobJson.optionalInt(node, "min_versions", 0);
        if (minVersions < 0 || minVersions > maxVersions) {
            throw WorkerException.badRequest("min_versions must be between 0 and max_versions");
        }
        builder.setMinVersions(minVersions);
        int ttl = JobJson.optionalInt(node, "ttl", Integer.MAX_VALUE);
        if (ttl < 0) {
            throw WorkerException.badRequest("ttl must not be negative");
        }
        builder.setTimeToLive(ttl);
        String compression = JobJson.optionalText(node, "compression");
        if (compression != null && !compression.isEmpty()) {
            try {
                builder.setCompressionType(Compression.Algorithm.valueOf(compression.trim().toUpperCase(Locale.ROOT)));
            } catch (IllegalArgumentException e) {
                throw WorkerException.badRequest("unsupported compression: " + compression);
            }
        }
        String bloom = JobJson.optionalText(node, "bloom_filter");
        if (bloom != null && !bloom.isEmpty()) {
            try {
                builder.setBloomFilterType(BloomType.valueOf(bloom.trim().toUpperCase(Locale.ROOT)));
            } catch (IllegalArgumentException e) {
                throw WorkerException.badRequest("unsupported bloom_filter: " + bloom);
            }
        }
        int blockSize = JobJson.optionalInt(node, "block_size", 0);
        if (blockSize > 0) {
            builder.setBlocksize(blockSize);
        }
        JsonNode blockCache = node.get("block_cache");
        if (blockCache != null && !blockCache.isNull()) {
            if (!blockCache.isBoolean()) {
                throw WorkerException.badRequest("block_cache must be a boolean");
            }
            builder.setBlockCacheEnabled(blockCache.asBoolean());
        }
        JsonNode inMemory = node.get("in_memory");
        if (inMemory != null && !inMemory.isNull()) {
            if (!inMemory.isBoolean()) {
                throw WorkerException.badRequest("in_memory must be a boolean");
            }
            builder.setInMemory(inMemory.asBoolean());
        }
        return builder.build();
    }

    private static String normalizeEncoding(String raw) {
        if (raw == null || raw.isBlank()) {
            return "utf8";
        }
        String value = raw.trim().toLowerCase(Locale.ROOT);
        if (!"utf8".equals(value) && !"base64".equals(value)) {
            throw WorkerException.badRequest("encoding must be utf8 or base64");
        }
        return value;
    }

    private static byte[] decode(String value, String encoding) {
        if ("base64".equals(encoding)) {
            try {
                return Base64.getDecoder().decode(value);
            } catch (IllegalArgumentException e) {
                throw WorkerException.badRequest("value is not valid base64");
            }
        }
        return value.getBytes(StandardCharsets.UTF_8);
    }

    private static String rowText(JsonNode node, String field, String alias) {
        String value = JobJson.optionalText(node, field);
        if (value == null) {
            value = JobJson.optionalText(node, alias);
        }
        return value;
    }

    private static void recordProcessed(JobProgress progress, boolean failed) {
        if (progress == null) {
            return;
        }
        progress.addProcessed(1);
        if (failed) {
            progress.addFailed(1);
        }
    }

    private static String randomSuffix() {
        return Long.toHexString(RANDOM.nextLong() & Long.MAX_VALUE);
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record HBaseProbe(boolean ok, String version, int namespaceCount, long elapsedMs) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record NamespaceList(List<String> namespaces) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record TableInfo(String namespace, String name, String fullName) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record TableList(String namespace, List<TableInfo> tables) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record FamilyInfo(String name, int maxVersions, int minVersions, int timeToLive, String compression,
                             String bloomFilter, int blockSize, boolean blockCacheEnabled, boolean inMemory) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record TableDescribe(String namespace, String table, String fullName,
                                List<FamilyInfo> columnFamilies) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record CellInfo(String family, String qualifier, String value, String valueBase64, long timestamp) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record RowResult(String rowKey, List<CellInfo> cells) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record ScanResult(List<RowResult> rows, int count, boolean truncated) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record OperationResult(String target, boolean ok, int affected) {
    }

    private record TableTarget(String namespace, String table) {
        TableName tableName() {
            return TableName.valueOf(namespace, table);
        }

        String fullName() {
            return namespace + ":" + table;
        }
    }

    private static final class HBaseTestActions {
        boolean putRows;
        int putCount = 5;
        boolean deleteRows;
        int deleteCount = 5;
        boolean addColumnFamily;
        String columnFamily = "bk_test";

        static HBaseTestActions from(JsonNode node) {
            HBaseTestActions actions = new HBaseTestActions();
            actions.putRows = JobJson.optionalBool(node, "put_rows", false);
            actions.putCount = JobJson.optionalInt(node, "put_count", 5);
            actions.deleteRows = JobJson.optionalBool(node, "delete_rows", false);
            actions.deleteCount = JobJson.optionalInt(node, "delete_count", 5);
            actions.addColumnFamily = JobJson.optionalBool(node, "add_column_family", false);
            String family = JobJson.optionalText(node, "column_family");
            if (family != null && !family.isEmpty()) {
                actions.columnFamily = family;
            }
            return actions;
        }

        void validate() {
            if (!putRows && !deleteRows && !addColumnFamily) {
                throw WorkerException.badRequest("at least one HBase test action is required");
            }
            if (putRows && (putCount < 1 || putCount > 100)) {
                throw WorkerException.badRequest("put_count must be between 1 and 100");
            }
            if (deleteRows && (deleteCount < 1 || deleteCount > 100)) {
                throw WorkerException.badRequest("delete_count must be between 1 and 100");
            }
            if (addColumnFamily && !FAMILY_PATTERN.matcher(columnFamily).matches()) {
                throw WorkerException.badRequest("invalid column_family");
            }
        }

        int enabledActions() {
            int count = 0;
            if (putRows) count++;
            if (deleteRows) count++;
            if (addColumnFamily) count++;
            return count;
        }
    }
}
