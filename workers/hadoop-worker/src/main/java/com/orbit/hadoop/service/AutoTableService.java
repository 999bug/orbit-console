package com.orbit.hadoop.service;

import com.fasterxml.jackson.databind.JsonNode;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.kudu.KuduErrors;
import com.orbit.hadoop.kudu.KuduSessionTemplate;
import com.orbit.hadoop.kudu.TestRowGenerator;
import com.orbit.hadoop.model.AutoCreateTableRequest;
import com.orbit.hadoop.model.AutoCreateTableResult;
import com.orbit.hadoop.model.ColumnDef;
import com.orbit.hadoop.model.CreateTableRequest;
import com.orbit.hadoop.model.MutationResult;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.client.KuduTable;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.time.Instant;
import java.time.ZoneOffset;
import java.time.format.DateTimeFormatter;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.regex.Pattern;

/**
 * 按自动规则创建测试表并写入测试行：固定测试 schema，表名带时间戳与随机后缀。
 */
public class AutoTableService {

    private static final Logger log = LoggerFactory.getLogger(AutoTableService.class);
    public static final int MAX_TABLES = 20;
    public static final int MAX_ROWS = 100;
    public static final int DEFAULT_TABLES = 1;
    public static final int DEFAULT_ROWS = 5;
    public static final String DEFAULT_DATABASE = "default";
    public static final String DEFAULT_PREFIX = "orbit_auto_";
    public static final int DEFAULT_REPLICAS = 1;

    private static final Pattern NAME_PART = Pattern.compile("[A-Za-z0-9_-]+");
    private static final DateTimeFormatter STAMP = DateTimeFormatter.ofPattern("yyyyMMddHHmmssSSS")
            .withZone(ZoneOffset.UTC);

    private final KuduConnectionManager connection;
    private final DdlService ddl;
    private final KuduSessionTemplate session;

    public AutoTableService(KuduConnectionManager connection, DdlService ddl, KuduSessionTemplate session) {
        this.connection = connection;
        this.ddl = ddl;
        this.session = session;
    }

    public AutoCreateTableResult create(AutoCreateTableRequest raw, JobProgress progress) {
        Settings settings = settings(raw);
        List<AutoCreateTableResult.CreatedTable> tables = new ArrayList<>(settings.count());
        int created = 0;
        int inserted = 0;
        int failed = 0;
        for (int index = 0; index < settings.count(); index++) {
            if (progress != null) {
                progress.checkCanceled();
                progress.message("auto creating table " + (index + 1) + "/" + settings.count());
            }
            String tableName = null;
            try {
                tableName = nextTableName(settings, index);
                createTable(settings, tableName);
                int rows = insertRows(tableName, settings.rows(), progress);
                if (rows < settings.rows() && progress != null) {
                    progress.addFailed(settings.rows() - rows);
                }
                int rowFailures = Math.max(0, settings.rows() - rows);
                tables.add(new AutoCreateTableResult.CreatedTable(tableName, rows, rowFailures,
                        rowFailures == 0 ? "created with " + rows + " test row(s)"
                                : "created with " + rows + " of " + settings.rows() + " test row(s)"));
                created++;
                inserted += rows;
                failed += rowFailures;
            } catch (Exception e) {
                if (isCanceled(e)) {
                    throw asWorkerException(e);
                }
                failed++;
                if (progress != null) {
                    progress.addFailed(1);
                }
                String name = tableName == null ? settings.database() + "." + settings.prefix() + "*" : tableName;
                String message = safeMessage(e);
                tables.add(new AutoCreateTableResult.CreatedTable(name, 0, 1, message));
                log.warn("auto create table failed for {}: {}", name, message);
            } finally {
                if (progress != null) {
                    progress.addProcessed(1);
                }
            }
        }
        String message = "created " + created + " table(s) with " + inserted + " test row(s)";
        if (failed > 0) {
            message += ", " + failed + " failure(s)";
        }
        return new AutoCreateTableResult(List.copyOf(tables), settings.count(), created, inserted, failed, message);
    }

    private Settings settings(AutoCreateTableRequest raw) {
        String database = raw == null ? null : trim(raw.database());
        if (database == null || database.isEmpty()) {
            database = DEFAULT_DATABASE;
        }
        validateNamePart(database, "database");
        String prefix = raw == null ? null : trim(raw.prefix());
        if (prefix == null || prefix.isEmpty()) {
            prefix = DEFAULT_PREFIX;
        }
        validateNamePart(prefix, "prefix");
        int count = raw == null || raw.count() == null ? DEFAULT_TABLES : raw.count();
        if (count < 1 || count > MAX_TABLES) {
            throw WorkerException.badRequest("count must be between 1 and " + MAX_TABLES);
        }
        int rows = raw == null || raw.rows() == null ? DEFAULT_ROWS : raw.rows();
        if (rows < 1 || rows > MAX_ROWS) {
            throw WorkerException.badRequest("rows must be between 1 and " + MAX_ROWS);
        }
        int replicas = raw == null || raw.numReplicas() == null ? DEFAULT_REPLICAS : raw.numReplicas();
        if (replicas < 1 || replicas > 7 || replicas % 2 == 0) {
            throw WorkerException.badRequest("num_replicas must be one of 1/3/5/7");
        }
        return new Settings(database, prefix, count, rows, replicas);
    }

    private static void validateNamePart(String value, String field) {
        if (value.length() > 100 || !NAME_PART.matcher(value).matches()) {
            throw WorkerException.badRequest("invalid " + field);
        }
    }

    private String nextTableName(Settings settings, int index) {
        String stamp = STAMP.format(Instant.now());
        for (int attempt = 0; attempt < 5; attempt++) {
            String suffix = UUID.randomUUID().toString().replace("-", "").substring(0, 6);
            String fullName = settings.database() + "." + settings.prefix() + stamp + "_" + (index + 1) + "_" + suffix;
            DdlValidator.validateTableName(fullName);
            if (!connection.tableExists(fullName)) {
                return fullName;
            }
        }
        throw WorkerException.conflict("TABLE_EXISTS", "unable to allocate a unique auto table name");
    }

    private void createTable(Settings settings, String fullName) {
        List<ColumnDef> columns = List.of(
                new ColumnDef("id", "INT32", true, false, null, null, null, null, null, null, null,
                        "Orbit auto test table primary key"),
                new ColumnDef("name", "STRING", false, true, null, null, null, null, null, null, null, null),
                new ColumnDef("value", "INT64", false, true, null, null, null, null, null, null, null, null),
                new ColumnDef("payload", "STRING", false, true, null, null, null, null, null, null, null, null),
                new ColumnDef("created_at", "UNIXTIME_MICROS", false, true, null, null, null, null, null, null, null, null));
        ddl.create(new CreateTableRequest(fullName, settings.replicas(), null,
                "Orbit auto created test table", columns, List.of(), List.of(), List.of(), null));
    }

    private int insertRows(String fullName, int count, JobProgress progress) {
        KuduTable table = connection.table(fullName);
        Schema schema = table.getSchema();
        long seed = System.currentTimeMillis() ^ (fullName.hashCode() * 31L);
        List<Map<String, JsonNode>> rows = TestRowGenerator.rows(schema, count, seed, List.of());
        MutationResult result = session.apply(fullName, "INSERT", rows, true, progress);
        return result.applied();
    }

    private static String trim(String value) {
        return value == null ? "" : value.trim();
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
        Throwable translated = error;
        if (!(error instanceof WorkerException)) {
            try {
                translated = KuduErrors.translate(error, "auto create table");
            } catch (RuntimeException ignored) {
                translated = error;
            }
        }
        String message = translated.getMessage();
        String value = message == null || message.isBlank() ? translated.getClass().getSimpleName() : message;
        String normalized = value.replace('\r', ' ').replace('\n', ' ').trim();
        return normalized.length() > 1000 ? normalized.substring(0, 1000) : normalized;
    }

    private record Settings(String database, String prefix, int count, int rows, int replicas) {
    }
}
