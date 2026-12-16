package com.orbit.hadoop.hive;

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

import java.math.BigDecimal;
import java.sql.Connection;
import java.sql.ResultSet;
import java.sql.ResultSetMetaData;
import java.sql.SQLException;
import java.sql.Statement;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.time.format.DateTimeFormatter;
import java.util.ArrayList;
import java.util.Base64;
import java.util.Collections;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Random;
import java.util.Set;
import java.util.UUID;
import java.util.regex.Pattern;

public class HiveService {

    private static final Pattern NUMBER_LITERAL = Pattern.compile("^[-+]?(\\d+(\\.\\d*)?|\\.\\d+)([eE][-+]?\\d+)?$");
    private static final Pattern LOCATION_PATTERN = Pattern.compile("^(/|hdfs://).*$");
    private static final Set<String> TABLE_FORMATS = Set.of(
            "TEXTFILE", "SEQUENCEFILE", "ORC", "PARQUET", "AVRO", "RCFILE", "JSONFILE");
    private static final DateTimeFormatter TIMESTAMP_FORMAT = DateTimeFormatter.ofPattern("yyyy-MM-dd HH:mm:ss");
    private static final Random RANDOM = new Random();

    private final HiveConnectionManager connection;
    private final HiveConfig config;
    private final DataSourceProperties.Hive props;

    public HiveService(HiveConnectionManager connection, HiveConfig config, DataSourceProperties.Hive props) {
        this.connection = connection;
        this.config = config;
        this.props = props == null ? new DataSourceProperties.Hive() : props;
    }

    public HiveProbe probe() {
        long start = System.currentTimeMillis();
        return connection.withConnection(conn -> {
            String version = "";
            try (Statement statement = conn.createStatement();
                 ResultSet resultSet = statement.executeQuery("SELECT version()")) {
                if (resultSet.next()) {
                    version = resultSet.getString(1);
                }
            } catch (SQLException e) {
                try (Statement statement = conn.createStatement();
                     ResultSet resultSet = statement.executeQuery("SELECT 1")) {
                    if (resultSet.next()) {
                        version = "unknown";
                    }
                }
            }
            int databaseCount = 0;
            try (Statement statement = conn.createStatement();
                 ResultSet resultSet = statement.executeQuery("SHOW DATABASES")) {
                while (resultSet.next()) {
                    databaseCount++;
                }
            }
            return new HiveProbe(true, version == null ? "" : version, databaseCount,
                    System.currentTimeMillis() - start);
        });
    }

    public DatabaseList listDatabases() {
        return connection.withConnection(conn -> {
            List<String> databases = new ArrayList<>();
            try (Statement statement = conn.createStatement();
                 ResultSet resultSet = statement.executeQuery("SHOW DATABASES")) {
                while (resultSet.next()) {
                    String name = resultSet.getString(1);
                    if (name != null && config.isDatabaseInScope(name)) {
                        databases.add(name);
                    }
                }
            }
            return new DatabaseList(databases);
        });
    }

    public TableList listTables(JsonNode request) {
        String database = requireDatabase(JobJson.requiredText(request, "database"));
        return connection.withConnection(conn -> {
            List<TableSummary> tables = new ArrayList<>();
            String sql = "SHOW TABLES IN " + quote(database, "database");
            try (Statement statement = newTimeoutStatement(conn);
                 ResultSet resultSet = statement.executeQuery(sql)) {
                while (resultSet.next()) {
                    tables.add(new TableSummary(resultSet.getString(1)));
                }
            }
            return new TableList(database, tables);
        });
    }

    public TableDescribe describeTable(JsonNode request) {
        String database = requireDatabase(JobJson.requiredText(request, "database"));
        String table = HiveSqlUtil.requireIdentifier(JobJson.requiredText(request, "table"), "table");
        return connection.withConnection(conn -> describeTable(conn, database, table));
    }

    public QueryResult queryTable(JsonNode request) {
        String database = requireDatabase(JobJson.requiredText(request, "database"));
        String table = HiveSqlUtil.requireIdentifier(JobJson.requiredText(request, "table"), "table");
        int limit = JobJson.intInRange(request, "limit", 100, 1, props.getMaxRows());
        int offset = JobJson.intInRange(request, "offset", 0, 0, 10000);
        return connection.withConnection(conn -> queryTable(conn, database, table, limit, offset));
    }

    public QueryResult readOnlyQuery(JsonNode request) {
        String sql = HiveSqlUtil.guardReadOnly(JobJson.requiredText(request, "sql"));
        int maxRows = JobJson.intInRange(request, "max_rows", props.getMaxReadOnlyRows(), 1, 2000);
        String database = JobJson.optionalText(request, "database");
        if (database != null && !database.isEmpty()) {
            database = requireDatabase(database);
        }
        final String selectedDatabase = database;
        return connection.withConnection(conn -> {
            if (selectedDatabase != null) {
                execute(conn, "USE " + quote(selectedDatabase, "database"));
            }
            return runQuery(conn, sql, maxRows);
        });
    }

    public OperationResult createDatabase(JsonNode request) {
        String database = HiveSqlUtil.requireIdentifier(JobJson.requiredText(request, "database"), "database");
        config.requireDatabaseInScope(database);
        String comment = JobJson.optionalText(request, "comment");
        String location = validateLocation(JobJson.optionalText(request, "location"));
        boolean ifNotExists = JobJson.optionalBool(request, "if_not_exists", false);
        StringBuilder sql = new StringBuilder("CREATE DATABASE ");
        if (ifNotExists) {
            sql.append("IF NOT EXISTS ");
        }
        sql.append(quote(database, "database"));
        if (comment != null && !comment.isEmpty()) {
            sql.append(" COMMENT ").append(HiveSqlUtil.quoteLiteral(comment));
        }
        if (location != null) {
            sql.append(" LOCATION ").append(HiveSqlUtil.quoteLiteral(location));
        }
        return executeOperation(sql.toString());
    }

    public OperationResult dropDatabase(JsonNode request) {
        String database = requireDatabase(JobJson.requiredText(request, "database"));
        rejectSystemDatabase(database);
        JobJson.requireConfirm(request, database);
        boolean cascade = JobJson.optionalBool(request, "cascade", false);
        String sql = "DROP DATABASE IF EXISTS " + quote(database, "database") + (cascade ? " CASCADE" : "");
        return executeOperation(sql);
    }

    public OperationResult createTable(JsonNode request) {
        String database = requireDatabase(JobJson.requiredText(request, "database"));
        String table = HiveSqlUtil.requireIdentifier(JobJson.requiredText(request, "table"), "table");
        JsonNode columnsNode = JobJson.optionalNode(request, "columns");
        if (columnsNode == null || !columnsNode.isArray() || columnsNode.isEmpty()) {
            throw WorkerException.badRequest("columns must contain at least one column");
        }
        List<ColumnInfo> columns = parseColumnList(columnsNode, "columns");
        List<ColumnInfo> partitionColumns = new ArrayList<>();
        JsonNode partitionsNode = JobJson.optionalNode(request, "partition_columns");
        if (partitionsNode != null) {
            if (!partitionsNode.isArray()) {
                throw WorkerException.badRequest("partition_columns must be an array");
            }
            partitionColumns = parseColumnList(partitionsNode, "partition_columns");
        }
        boolean external = JobJson.optionalBool(request, "external", false);
        boolean ifNotExists = JobJson.optionalBool(request, "if_not_exists", false);
        String location = validateLocation(JobJson.optionalText(request, "location"));
        String format = JobJson.optionalText(request, "format");
        if (format != null && !format.isEmpty()) {
            format = format.toUpperCase(Locale.ROOT);
            if (!TABLE_FORMATS.contains(format)) {
                throw WorkerException.badRequest("unsupported table format: " + format);
            }
        }
        StringBuilder sql = new StringBuilder("CREATE ");
        if (external) {
            sql.append("EXTERNAL ");
        }
        sql.append("TABLE ");
        if (ifNotExists) {
            sql.append("IF NOT EXISTS ");
        }
        sql.append(quote(database, "database")).append(".").append(quote(table, "table")).append(" (\n");
        for (int index = 0; index < columns.size(); index++) {
            ColumnInfo column = columns.get(index);
            sql.append("  ").append(quote(column.name(), "column name")).append(" ")
                    .append(HiveSqlUtil.normalizeType(column.type()));
            if (column.comment() != null && !column.comment().isEmpty()) {
                sql.append(" COMMENT ").append(HiveSqlUtil.quoteLiteral(column.comment()));
            }
            if (index + 1 < columns.size()) {
                sql.append(",");
            }
            sql.append("\n");
        }
        sql.append(")");
        if (!partitionColumns.isEmpty()) {
            sql.append("\nPARTITIONED BY (\n");
            for (int index = 0; index < partitionColumns.size(); index++) {
                ColumnInfo column = partitionColumns.get(index);
                sql.append("  ").append(quote(column.name(), "partition column name")).append(" ")
                        .append(HiveSqlUtil.normalizeType(column.type()));
                if (column.comment() != null && !column.comment().isEmpty()) {
                    sql.append(" COMMENT ").append(HiveSqlUtil.quoteLiteral(column.comment()));
                }
                if (index + 1 < partitionColumns.size()) {
                    sql.append(",");
                }
                sql.append("\n");
            }
            sql.append(")");
        }
        if (format != null && !format.isEmpty()) {
            sql.append("\nSTORED AS ").append(format);
        }
        if (location != null) {
            sql.append("\nLOCATION ").append(HiveSqlUtil.quoteLiteral(location));
        }
        return executeOperation(sql.toString());
    }

    public OperationResult dropTable(JsonNode request) {
        String database = requireDatabase(JobJson.requiredText(request, "database"));
        String table = HiveSqlUtil.requireIdentifier(JobJson.requiredText(request, "table"), "table");
        JobJson.requireConfirm(request, database + "." + table);
        boolean purge = JobJson.optionalBool(request, "purge", false);
        String sql = "DROP TABLE IF EXISTS " + quote(database, "database") + "." + quote(table, "table")
                + (purge ? " PURGE" : "");
        return executeOperation(sql);
    }

    public OperationResult renameTable(JsonNode request) {
        String database = requireDatabase(JobJson.requiredText(request, "database"));
        String table = HiveSqlUtil.requireIdentifier(JobJson.requiredText(request, "table"), "table");
        JobJson.requireConfirm(request, database + "." + table);
        String newName = HiveSqlUtil.requireIdentifier(JobJson.requiredText(request, "new_name"), "new_name");
        String newDatabase = JobJson.optionalText(request, "new_database");
        if (newDatabase == null || newDatabase.isEmpty()) {
            newDatabase = database;
        } else {
            newDatabase = requireDatabase(newDatabase);
        }
        String sql = "ALTER TABLE " + quote(database, "database") + "." + quote(table, "table")
                + " RENAME TO " + quote(newDatabase, "new_database") + "." + quote(newName, "new_name");
        return executeOperation(sql);
    }

    public OperationResult addColumn(JsonNode request) {
        String database = requireDatabase(JobJson.requiredText(request, "database"));
        String table = HiveSqlUtil.requireIdentifier(JobJson.requiredText(request, "table"), "table");
        JobJson.requireConfirm(request, database + "." + table);
        JsonNode columnNode = JobJson.optionalNode(request, "column");
        if (columnNode == null || !columnNode.isObject()) {
            throw WorkerException.badRequest("column must be an object");
        }
        String name = HiveSqlUtil.requireIdentifier(JobJson.requiredText(columnNode, "name"), "column name");
        String type = HiveSqlUtil.normalizeType(JobJson.requiredText(columnNode, "type"));
        String comment = JobJson.optionalText(columnNode, "comment");
        boolean cascade = JobJson.optionalBool(request, "cascade", false);
        StringBuilder sql = new StringBuilder("ALTER TABLE ")
                .append(quote(database, "database")).append(".").append(quote(table, "table"))
                .append(" ADD COLUMNS (")
                .append(quote(name, "column name")).append(" ").append(type);
        if (comment != null && !comment.isEmpty()) {
            sql.append(" COMMENT ").append(HiveSqlUtil.quoteLiteral(comment));
        }
        sql.append(")");
        if (cascade) {
            sql.append(" CASCADE");
        }
        return executeOperation(sql.toString());
    }

    public PartitionList listPartitions(JsonNode request) {
        String database = requireDatabase(JobJson.requiredText(request, "database"));
        String table = HiveSqlUtil.requireIdentifier(JobJson.requiredText(request, "table"), "table");
        int limit = JobJson.intInRange(request, "limit", props.getMaxRows(), 1, 5000);
        return connection.withConnection(conn -> listPartitions(conn, database, table, limit));
    }

    public OperationResult addPartition(JsonNode request) {
        String database = requireDatabase(JobJson.requiredText(request, "database"));
        String table = HiveSqlUtil.requireIdentifier(JobJson.requiredText(request, "table"), "table");
        Map<String, String> partition = parsePartition(JobJson.optionalNode(request, "partition"));
        String location = validateLocation(JobJson.optionalText(request, "location"));
        String sql = addPartitionSql(database, table, partition, location, false);
        return executeOperation(sql);
    }

    public OperationResult dropPartition(JsonNode request) {
        String database = requireDatabase(JobJson.requiredText(request, "database"));
        String table = HiveSqlUtil.requireIdentifier(JobJson.requiredText(request, "table"), "table");
        JobJson.requireConfirm(request, database + "." + table);
        Map<String, String> partition = parsePartition(JobJson.optionalNode(request, "partition"));
        String sql = "ALTER TABLE " + quote(database, "database") + "." + quote(table, "table")
                + " DROP IF EXISTS PARTITION (" + partitionSpec(partition) + ")";
        return executeOperation(sql);
    }

    public OperationResult insertRows(JsonNode request) {
        String database = requireDatabase(JobJson.requiredText(request, "database"));
        String table = HiveSqlUtil.requireIdentifier(JobJson.requiredText(request, "table"), "table");
        JobJson.requireConfirm(request, database + "." + table);
        JsonNode rowsNode = JobJson.optionalNode(request, "rows");
        if (rowsNode == null || !rowsNode.isArray() || rowsNode.isEmpty()) {
            throw WorkerException.badRequest("rows must contain at least one row");
        }
        if (rowsNode.size() > 100) {
            throw WorkerException.badRequest("at most 100 rows can be inserted at once");
        }
        List<Map<String, Object>> rows = new ArrayList<>();
        for (JsonNode rowNode : rowsNode) {
            if (!rowNode.isObject()) {
                throw WorkerException.badRequest("each row must be a JSON object");
            }
            Map<String, Object> row = new LinkedHashMap<>();
            Iterator<Map.Entry<String, JsonNode>> fields = rowNode.fields();
            while (fields.hasNext()) {
                Map.Entry<String, JsonNode> entry = fields.next();
                HiveSqlUtil.requireIdentifier(entry.getKey(), "column name");
                row.put(entry.getKey(), jsonValue(entry.getValue()));
            }
            rows.add(row);
        }
        Map<String, String> partition = new LinkedHashMap<>();
        JsonNode partitionNode = JobJson.optionalNode(request, "partition");
        if (partitionNode != null) {
            partition = parsePartition(partitionNode);
        }
        final Map<String, String> effectivePartition = partition;
        return connection.withConnection(conn -> {
            int inserted = insertRows(conn, database, table, rows, effectivePartition);
            return new OperationResult(database + "." + table, true, inserted);
        });
    }

    public OperationResult truncateTable(JsonNode request) {
        String database = requireDatabase(JobJson.requiredText(request, "database"));
        String table = HiveSqlUtil.requireIdentifier(JobJson.requiredText(request, "table"), "table");
        JobJson.requireConfirm(request, database + "." + table);
        return executeOperation("TRUNCATE TABLE " + quote(database, "database") + "." + quote(table, "table"));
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
        HiveTestActions spec = HiveTestActions.from(actionsNode);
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
                String trimmed = rawTarget.trim();
                String[] parts = trimmed.split("\\.", 2);
                if (parts.length != 2) {
                    throw WorkerException.badRequest("Hive target must be db.table: " + rawTarget);
                }
                String database = requireDatabase(parts[0]);
                String table = HiveSqlUtil.requireIdentifier(parts[1], "table");
                String target = database + "." + table;
                rejectSystemDatabase(database);
                if (progress != null) {
                    progress.message("testing " + target);
                }
                try {
                    results.add(testTarget(conn, database, table, target, spec, progress));
                } catch (WorkerException e) {
                    if ("JOB_CANCELED".equals(e.getCode())) {
                        throw e;
                    }
                    if (progress != null) {
                        progress.addFailed(1);
                    }
                    results.add(new TestTargetResult(target, 0, 0, 0, null, 1, e.getMessage()));
                } catch (Exception e) {
                    if (progress != null) {
                        progress.addFailed(1);
                    }
                    results.add(new TestTargetResult(target, 0, 0, 0, null, 1, ErrorTranslator.safeMessage(e)));
                }
            }
            if (progress != null) {
                progress.message("Hive test actions complete for " + results.size() + " target(s)");
            }
            return new TestRunResponse(List.copyOf(results), "completed Hive test actions");
        });
    }

    private TestTargetResult testTarget(Connection conn, String database, String table, String target,
                                        HiveTestActions spec, JobProgress progress) throws SQLException {
        TableDescribe describe = describeTable(conn, database, table);
        SchemaInfo schema = schemaInfo(describe);
        int added = 0;
        int modified = 0;
        int deleted = 0;
        int failed = 0;
        String addedColumn = null;
        List<String> notes = new ArrayList<>();

        if (spec.addColumn) {
            if (progress != null) {
                progress.checkCanceled();
            }
            try {
                String columnName = "bk_test_" + Long.toHexString(System.currentTimeMillis()) + "_" + (RANDOM.nextInt(900) + 100);
                String type = HiveSqlUtil.normalizeType(spec.columnType);
                execute(conn, "ALTER TABLE " + quote(database, "database") + "." + quote(table, "table")
                        + " ADD COLUMNS (" + quote(columnName, "column name") + " " + type + ")");
                addedColumn = columnName;
                modified++;
                recordProcessed(progress, false);
            } catch (Exception e) {
                failed++;
                recordProcessed(progress, true);
                notes.add("add column failed: " + ErrorTranslator.safeMessage(e));
            }
        }
        if (spec.insertRows) {
            if (progress != null) {
                progress.checkCanceled();
            }
            try {
                List<Map<String, Object>> rows = generateRows(schema, spec.insertCount);
                Map<String, String> partition = schema.partitionColumns.isEmpty()
                        ? Map.of() : generatePartition(schema);
                int inserted = insertValues(conn, database, table, schema, rows, partition);
                added += inserted;
                if (progress != null) {
                    progress.addProcessed(spec.insertCount);
                }
            } catch (Exception e) {
                failed++;
                if (progress != null) {
                    progress.addFailed(1);
                }
                notes.add("insert rows failed: " + ErrorTranslator.safeMessage(e));
            }
        }
        if (spec.addPartition) {
            if (progress != null) {
                progress.checkCanceled();
            }
            try {
                if (schema.partitionColumns.isEmpty()) {
                    notes.add("add partition skipped: table is not partitioned");
                    recordProcessed(progress, false);
                } else {
                    Map<String, String> partition = generatePartition(schema);
                    execute(conn, addPartitionSql(database, table, partition, null, true));
                    modified++;
                    recordProcessed(progress, false);
                }
            } catch (Exception e) {
                failed++;
                recordProcessed(progress, true);
                notes.add("add partition failed: " + ErrorTranslator.safeMessage(e));
            }
        }
        if (spec.dropPartition) {
            if (progress != null) {
                progress.checkCanceled();
            }
            try {
                PartitionList existing = listPartitions(conn, database, table, 200);
                if (existing.partitions().isEmpty()) {
                    notes.add("drop partition skipped: no partitions");
                    recordProcessed(progress, false);
                } else {
                    String partitionText = existing.partitions().get(existing.partitions().size() - 1);
                    Map<String, String> partition = parsePartitionString(partitionText);
                    if (partition.isEmpty()) {
                        notes.add("drop partition skipped: unsupported partition format " + partitionText);
                        recordProcessed(progress, false);
                    } else {
                        execute(conn, "ALTER TABLE " + quote(database, "database") + "." + quote(table, "table")
                                + " DROP IF EXISTS PARTITION (" + partitionSpec(partition) + ")");
                        deleted++;
                        if (progress != null) {
                            progress.addProcessed(1);
                            progress.addDeleted(1);
                        }
                    }
                }
            } catch (Exception e) {
                failed++;
                recordProcessed(progress, true);
                notes.add("drop partition failed: " + ErrorTranslator.safeMessage(e));
            }
        }
        if (spec.truncate) {
            if (progress != null) {
                progress.checkCanceled();
            }
            try {
                execute(conn, "TRUNCATE TABLE " + quote(database, "database") + "." + quote(table, "table"));
                deleted++;
                if (progress != null) {
                    progress.addProcessed(1);
                    progress.addDeleted(1);
                }
            } catch (Exception e) {
                failed++;
                recordProcessed(progress, true);
                notes.add("truncate failed: " + ErrorTranslator.safeMessage(e));
            }
        }
        String message = notes.isEmpty() ? null : String.join("; ", notes);
        if (message != null && message.length() > 1000) {
            message = message.substring(0, 1000);
        }
        return new TestTargetResult(target, deleted, added, modified, addedColumn, failed, message);
    }

    private TableDescribe describeTable(Connection conn, String database, String table) throws SQLException {
        List<ColumnInfo> columns = new ArrayList<>();
        List<ColumnInfo> partitionColumns = new ArrayList<>();
        boolean inPartition = false;
        try (Statement statement = newTimeoutStatement(conn);
             ResultSet resultSet = statement.executeQuery("DESCRIBE " + quote(database, "database")
                     + "." + quote(table, "table"))) {
            while (resultSet.next()) {
                String name = resultSet.getString(1);
                if (name == null) {
                    continue;
                }
                String trimmed = name.trim();
                if (trimmed.isEmpty()) {
                    continue;
                }
                if (trimmed.startsWith("#")) {
                    if (trimmed.contains("Partition Information")) {
                        inPartition = true;
                    } else if (trimmed.contains("Detailed Table Information")) {
                        break;
                    }
                    continue;
                }
                String type = resultSet.getString(2) == null ? "" : resultSet.getString(2).trim();
                String comment = resultSet.getMetaData().getColumnCount() >= 3
                        ? (resultSet.getString(3) == null ? "" : resultSet.getString(3)) : "";
                ColumnInfo column = new ColumnInfo(trimmed, type, comment);
                if (inPartition) {
                    partitionColumns.add(column);
                } else {
                    columns.add(column);
                }
            }
        }
        StringBuilder createSql = new StringBuilder();
        try (Statement statement = newTimeoutStatement(conn);
             ResultSet resultSet = statement.executeQuery("SHOW CREATE TABLE " + quote(database, "database")
                     + "." + quote(table, "table"))) {
            while (resultSet.next()) {
                String line = resultSet.getString(1);
                if (line != null) {
                    createSql.append(line).append("\n");
                }
            }
        }
        String ddl = createSql.toString().trim();
        if (config.platform().normalizeCdh6DescribeOutput()) {
            ddl = HiveSqlUtil.normalizeCdh6Structs(ddl);
        }
        return new TableDescribe(database, table, columns, partitionColumns, ddl);
    }

    private QueryResult queryTable(Connection conn, String database, String table, int limit, int offset) throws SQLException {
        String sql = "SELECT * FROM " + quote(database, "database") + "." + quote(table, "table")
                + " LIMIT " + (limit + offset + 1);
        QueryResult result = runQuery(conn, sql, limit + offset + 1);
        List<List<Object>> rows = result.rows();
        int from = Math.min(offset, rows.size());
        int to = Math.min(from + limit, rows.size());
        List<List<Object>> sliced = new ArrayList<>(rows.subList(from, to));
        boolean truncated = to < rows.size();
        return new QueryResult(result.columns(), sliced, sliced.size(), truncated, result.elapsedMs());
    }

    private QueryResult runQuery(Connection conn, String sql, int maxRows) throws SQLException {
        long start = System.currentTimeMillis();
        try (Statement statement = newTimeoutStatement(conn);
             ResultSet resultSet = statement.executeQuery(sql)) {
            ResultSetMetaData meta = resultSet.getMetaData();
            int columnCount = meta.getColumnCount();
            List<ColumnInfo> columns = new ArrayList<>(columnCount);
            for (int index = 1; index <= columnCount; index++) {
                columns.add(new ColumnInfo(meta.getColumnLabel(index), meta.getColumnTypeName(index), ""));
            }
            List<List<Object>> rows = new ArrayList<>();
            boolean truncated = false;
            while (resultSet.next()) {
                if (rows.size() >= maxRows) {
                    truncated = true;
                    break;
                }
                List<Object> row = new ArrayList<>(columnCount);
                for (int index = 1; index <= columnCount; index++) {
                    row.add(convertValue(resultSet.getObject(index)));
                }
                rows.add(row);
            }
            return new QueryResult(columns, rows, rows.size(), truncated, System.currentTimeMillis() - start);
        }
    }

    private PartitionList listPartitions(Connection conn, String database, String table, int limit) throws SQLException {
        List<String> partitions = new ArrayList<>();
        boolean truncated = false;
        if (describeTable(conn, database, table).partitionColumns().isEmpty()) {
            return new PartitionList(database, table, partitions, false);
        }
        try (Statement statement = newTimeoutStatement(conn);
             ResultSet resultSet = statement.executeQuery("SHOW PARTITIONS "
                     + quote(database, "database") + "." + quote(table, "table"))) {
            while (resultSet.next()) {
                if (partitions.size() >= limit) {
                    truncated = true;
                    break;
                }
                partitions.add(resultSet.getString(1));
            }
        }
        return new PartitionList(database, table, partitions, truncated);
    }

    private int insertRows(Connection conn, String database, String table, List<Map<String, Object>> rows,
                           Map<String, String> partition) throws SQLException {
        TableDescribe describe = describeTable(conn, database, table);
        SchemaInfo schema = schemaInfo(describe);
        return insertValues(conn, database, table, schema, rows, partition);
    }

    private int insertValues(Connection conn, String database, String table, SchemaInfo schema,
                             List<Map<String, Object>> rows, Map<String, String> partition) throws SQLException {
        if (!schema.partitionColumns.isEmpty()) {
            for (String column : schema.partitionColumns.keySet()) {
                if (partition == null || !partition.containsKey(column)) {
                    throw WorkerException.badRequest("partition value is required for column: " + column);
                }
            }
        }
        Map<String, String> effectivePartition = partition == null ? Map.of() : partition;
        for (String key : effectivePartition.keySet()) {
            if (!schema.allColumns.containsKey(key)) {
                throw WorkerException.badRequest("unknown partition column: " + key);
            }
            if (!schema.partitionColumns.containsKey(key)) {
                throw WorkerException.badRequest("column is not a partition column: " + key);
            }
        }
        Set<String> columnOrder = new LinkedHashSet<>();
        for (Map<String, Object> row : rows) {
            for (String key : row.keySet()) {
                if (!schema.allColumns.containsKey(key)) {
                    throw WorkerException.badRequest("unknown column: " + key);
                }
                if (schema.partitionColumns.containsKey(key) && effectivePartition.containsKey(key)) {
                    continue;
                }
                columnOrder.add(key);
            }
        }
        if (columnOrder.isEmpty()) {
            throw WorkerException.badRequest("no insertable columns were provided");
        }
        List<String> columns = new ArrayList<>(columnOrder);
        StringBuilder sql = new StringBuilder("INSERT INTO TABLE ")
                .append(quote(database, "database")).append(".").append(quote(table, "table"));
        if (!effectivePartition.isEmpty()) {
            sql.append(" PARTITION (").append(partitionSpec(effectivePartition)).append(")");
        }
        sql.append(" (");
        for (int index = 0; index < columns.size(); index++) {
            if (index > 0) {
                sql.append(", ");
            }
            sql.append(quote(columns.get(index), "column name"));
        }
        sql.append(") VALUES ");
        for (int rowIndex = 0; rowIndex < rows.size(); rowIndex++) {
            if (rowIndex > 0) {
                sql.append(", ");
            }
            Map<String, Object> row = rows.get(rowIndex);
            sql.append("(");
            for (int columnIndex = 0; columnIndex < columns.size(); columnIndex++) {
                if (columnIndex > 0) {
                    sql.append(", ");
                }
                String column = columns.get(columnIndex);
                String type = schema.allColumns.get(column);
                Object value = row.get(column);
                sql.append(formatValue(value, type));
            }
            sql.append(")");
        }
        execute(conn, sql.toString());
        return rows.size();
    }

    private String formatValue(Object value, String type) {
        if (value == null) {
            return "NULL";
        }
        String baseType = baseType(type);
        switch (baseType) {
            case "boolean" -> {
                if (value instanceof Boolean bool) {
                    return Boolean.toString(bool);
                }
                String text = value.toString().trim().toLowerCase(Locale.ROOT);
                if ("true".equals(text) || "false".equals(text)) {
                    return text;
                }
                throw WorkerException.badRequest("invalid boolean value: " + value);
            }
            case "int", "integer", "bigint", "smallint", "tinyint", "float", "double", "decimal" -> {
                if (value instanceof Number number) {
                    if (number instanceof Double doubleValue && (Double.isNaN(doubleValue) || Double.isInfinite(doubleValue))) {
                        throw WorkerException.badRequest("invalid numeric value");
                    }
                    return number instanceof Double || number instanceof Float
                            ? BigDecimal.valueOf(number.doubleValue()).toPlainString() : number.toString();
                }
                String text = value.toString().trim();
                if (!NUMBER_LITERAL.matcher(text).matches()) {
                    throw WorkerException.badRequest("invalid numeric value: " + value);
                }
                return text;
            }
            default -> {
                if (value instanceof byte[] bytes) {
                    return HiveSqlUtil.quoteLiteral(Base64.getEncoder().encodeToString(bytes));
                }
                if (value instanceof Map<?, ?> || value instanceof List<?>) {
                    return HiveSqlUtil.quoteLiteral(value.toString());
                }
                return HiveSqlUtil.quoteLiteral(value.toString());
            }
        }
    }

    private List<Map<String, Object>> generateRows(SchemaInfo schema, int count) {
        List<Map<String, Object>> rows = new ArrayList<>();
        List<String> insertColumns = new ArrayList<>();
        for (String column : schema.orderedColumns) {
            if (!schema.partitionColumns.containsKey(column)) {
                insertColumns.add(column);
            }
        }
        if (insertColumns.isEmpty()) {
            throw WorkerException.badRequest("table has no non-partition columns to insert");
        }
        for (int rowIndex = 0; rowIndex < count; rowIndex++) {
            Map<String, Object> row = new LinkedHashMap<>();
            for (String column : insertColumns) {
                row.put(column, generateValue(schema.allColumns.get(column)));
            }
            rows.add(row);
        }
        return rows;
    }

    private Object generateValue(String type) {
        String base = baseType(type);
        return switch (base) {
            case "int", "integer", "smallint", "tinyint" -> RANDOM.nextInt(100000);
            case "bigint" -> Math.abs(RANDOM.nextLong() % 1000000000L);
            case "float", "double" -> Math.round(RANDOM.nextDouble() * 100000) / 100.0;
            case "decimal" -> new BigDecimal(RANDOM.nextInt(100000)).movePointLeft(2).toPlainString();
            case "boolean" -> RANDOM.nextBoolean();
            case "date" -> LocalDate.now().toString();
            case "timestamp" -> LocalDateTime.now().format(TIMESTAMP_FORMAT);
            case "array", "map", "struct" -> null;
            default -> "bk_" + UUID.randomUUID().toString().replace("-", "").substring(0, 16);
        };
    }

    private Map<String, String> generatePartition(SchemaInfo schema) {
        Map<String, String> partition = new LinkedHashMap<>();
        long unique = System.currentTimeMillis();
        for (Map.Entry<String, String> entry : schema.partitionColumns.entrySet()) {
            String base = baseType(entry.getValue());
            String value = switch (base) {
                case "int", "integer", "smallint", "tinyint" -> String.valueOf((int) ((unique / 1000) % 1000000000L));
                case "bigint" -> String.valueOf(unique);
                case "date" -> LocalDate.now().toString();
                case "timestamp" -> LocalDateTime.now().format(TIMESTAMP_FORMAT);
                default -> "p_" + unique + "_" + (RANDOM.nextInt(900) + 100);
            };
            partition.put(entry.getKey(), value);
        }
        return partition;
    }

    private static Map<String, String> parsePartitionString(String partitionText) {
        Map<String, String> partition = new LinkedHashMap<>();
        String text = partitionText == null ? "" : partitionText.trim();
        if (text.isEmpty()) {
            return partition;
        }
        String[] groups = text.split("[/,]");
        for (String group : groups) {
            String value = group.trim();
            if (value.isEmpty()) {
                continue;
            }
            int equals = value.indexOf('=');
            if (equals <= 0 || equals == value.length() - 1) {
                return Map.of();
            }
            partition.put(value.substring(0, equals).trim(), value.substring(equals + 1).trim());
        }
        return partition;
    }

    private Map<String, String> parsePartition(JsonNode node) {
        if (node == null || !node.isObject()) {
            throw WorkerException.badRequest("partition must be a JSON object");
        }
        Map<String, String> partition = new LinkedHashMap<>();
        Iterator<Map.Entry<String, JsonNode>> fields = node.fields();
        while (fields.hasNext()) {
            Map.Entry<String, JsonNode> entry = fields.next();
            String key = HiveSqlUtil.requireIdentifier(entry.getKey(), "partition key");
            JsonNode value = entry.getValue();
            if (value == null || value.isNull() || value.isObject() || value.isArray()) {
                throw WorkerException.badRequest("invalid partition value for " + key);
            }
            String text = value.asText().trim();
            if (text.isEmpty()) {
                throw WorkerException.badRequest("partition value must not be empty: " + key);
            }
            partition.put(key, text);
        }
        if (partition.isEmpty()) {
            throw WorkerException.badRequest("partition must not be empty");
        }
        return partition;
    }

    private String partitionSpec(Map<String, String> partition) {
        StringBuilder spec = new StringBuilder();
        for (Map.Entry<String, String> entry : partition.entrySet()) {
            if (spec.length() > 0) {
                spec.append(", ");
            }
            spec.append(quote(entry.getKey(), "partition key")).append("=")
                    .append(HiveSqlUtil.quoteLiteral(entry.getValue()));
        }
        return spec.toString();
    }

    private String addPartitionSql(String database, String table, Map<String, String> partition,
                                   String location, boolean ifNotExists) {
        StringBuilder sql = new StringBuilder("ALTER TABLE ")
                .append(quote(database, "database")).append(".").append(quote(table, "table"))
                .append(" ADD ");
        if (ifNotExists) {
            sql.append("IF NOT EXISTS ");
        }
        sql.append("PARTITION (").append(partitionSpec(partition)).append(")");
        if (location != null) {
            sql.append(" LOCATION ").append(HiveSqlUtil.quoteLiteral(location));
        }
        return sql.toString();
    }

    private OperationResult executeOperation(String sql) {
        return connection.withConnection(conn -> {
            execute(conn, sql);
            return new OperationResult(null, true, 0);
        });
    }

    private void execute(Connection conn, String sql) throws SQLException {
        try (Statement statement = newTimeoutStatement(conn)) {
            statement.execute(sql);
        }
    }

    private Statement newTimeoutStatement(Connection conn) throws SQLException {
        Statement statement = conn.createStatement();
        int timeout = props.getQueryTimeoutSeconds();
        if (timeout > 0) {
            statement.setQueryTimeout(timeout);
        }
        return statement;
    }

    private String requireDatabase(String raw) {
        String database = HiveSqlUtil.requireIdentifier(raw, "database");
        config.requireDatabaseInScope(database);
        return database;
    }

    private static void rejectSystemDatabase(String database) {
        switch (database.toLowerCase(Locale.ROOT)) {
            case "default", "system", "sys", "information_schema" ->
                    throw WorkerException.badRequest("Hive system database cannot be modified: " + database);
            default -> {
            }
        }
    }

    private static String quote(String raw, String field) {
        return HiveSqlUtil.quoteIdentifier(raw, field);
    }

    private static String validateLocation(String location) {
        if (location == null || location.isBlank()) {
            return null;
        }
        String trimmed = location.trim();
        if (!LOCATION_PATTERN.matcher(trimmed).matches() || trimmed.contains("..")) {
            throw WorkerException.badRequest("invalid location: " + location);
        }
        for (int index = 0; index < trimmed.length(); index++) {
            char c = trimmed.charAt(index);
            if (c < 0x20 || c == 0x7f) {
                throw WorkerException.badRequest("invalid location: " + location);
            }
        }
        return trimmed;
    }

    private static List<ColumnInfo> parseColumnList(JsonNode node, String field) {
        List<ColumnInfo> columns = new ArrayList<>();
        for (JsonNode item : node) {
            if (!item.isObject()) {
                throw WorkerException.badRequest(field + " entries must be objects");
            }
            String name = HiveSqlUtil.requireIdentifier(JobJson.requiredText(item, "name"), "column name");
            String type = HiveSqlUtil.normalizeType(JobJson.requiredText(item, "type"));
            String comment = JobJson.optionalText(item, "comment");
            columns.add(new ColumnInfo(name, type, comment == null ? "" : comment));
        }
        return columns;
    }

    private static Object jsonValue(JsonNode node) {
        if (node == null || node.isNull()) {
            return null;
        }
        if (node.isTextual()) {
            return node.asText();
        }
        if (node.isBoolean()) {
            return node.asBoolean();
        }
        if (node.isNumber()) {
            return node.decimalValue();
        }
        return node.toString();
    }

    private static Object convertValue(Object value) {
        if (value == null) {
            return null;
        }
        if (value instanceof byte[] bytes) {
            return Base64.getEncoder().encodeToString(bytes);
        }
        if (value instanceof Number || value instanceof Boolean || value instanceof String) {
            return value;
        }
        return value.toString();
    }

    private static String baseType(String type) {
        String lower = type == null ? "" : type.trim().toLowerCase(Locale.ROOT);
        int cut = lower.length();
        for (char stop : new char[]{'(', '<'}) {
            int index = lower.indexOf(stop);
            if (index >= 0 && index < cut) {
                cut = index;
            }
        }
        return lower.substring(0, cut).trim();
    }

    private static SchemaInfo schemaInfo(TableDescribe describe) {
        Map<String, String> all = new LinkedHashMap<>();
        List<String> ordered = new ArrayList<>();
        for (ColumnInfo column : describe.columns()) {
            all.put(column.name(), column.type());
            ordered.add(column.name());
        }
        Map<String, String> partitions = new LinkedHashMap<>();
        for (ColumnInfo column : describe.partitionColumns()) {
            all.put(column.name(), column.type());
            partitions.put(column.name(), column.type());
        }
        return new SchemaInfo(all, ordered, partitions);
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

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record HiveProbe(boolean ok, String version, int databaseCount, long elapsedMs) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record DatabaseList(List<String> databases) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record TableSummary(String name) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record TableList(String database, List<TableSummary> tables) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record ColumnInfo(String name, String type, String comment) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record TableDescribe(String database, String table, List<ColumnInfo> columns,
                                List<ColumnInfo> partitionColumns, String createSql) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record QueryResult(List<ColumnInfo> columns, List<List<Object>> rows, int rowCount,
                              boolean truncated, long elapsedMs) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record OperationResult(String target, boolean ok, int affected) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record PartitionList(String database, String table, List<String> partitions, boolean truncated) {
    }

    private record SchemaInfo(Map<String, String> allColumns, List<String> orderedColumns,
                              Map<String, String> partitionColumns) {
    }

    private static final class HiveTestActions {
        boolean insertRows;
        int insertCount = 5;
        boolean addColumn;
        String columnType = "string";
        boolean addPartition;
        boolean dropPartition;
        boolean truncate;

        static HiveTestActions from(JsonNode node) {
            HiveTestActions actions = new HiveTestActions();
            actions.insertRows = JobJson.optionalBool(node, "insert_rows", false);
            actions.insertCount = JobJson.optionalInt(node, "insert_count", 5);
            actions.addColumn = JobJson.optionalBool(node, "add_column", false);
            String type = JobJson.optionalText(node, "column_type");
            if (type != null && !type.isEmpty()) {
                actions.columnType = type;
            }
            actions.addPartition = JobJson.optionalBool(node, "add_partition", false);
            actions.dropPartition = JobJson.optionalBool(node, "drop_partition", false);
            actions.truncate = JobJson.optionalBool(node, "truncate", false);
            return actions;
        }

        void validate() {
            if (!insertRows && !addColumn && !addPartition && !dropPartition && !truncate) {
                throw WorkerException.badRequest("at least one Hive test action is required");
            }
            if (insertRows && (insertCount < 1 || insertCount > 100)) {
                throw WorkerException.badRequest("insert_count must be between 1 and 100");
            }
            if (addColumn) {
                columnType = HiveSqlUtil.normalizeType(columnType);
            }
        }

        int enabledActions() {
            int count = 0;
            if (insertRows) count++;
            if (addColumn) count++;
            if (addPartition) count++;
            if (dropPartition) count++;
            if (truncate) count++;
            return count;
        }
    }
}
