package com.orbit.hadoop.job;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import com.orbit.hadoop.config.DataSourceProperties;
import com.orbit.hadoop.hbase.HBaseJobHandler;
import com.orbit.hadoop.hdfs.HdfsJobHandler;
import com.orbit.hadoop.hive.HiveJobHandler;
import com.orbit.hadoop.model.ClusterConnectionConfig;
import com.orbit.hadoop.model.JobCluster;
import com.orbit.hadoop.model.JobResult;
import com.orbit.hadoop.model.WorkerError;
import com.orbit.hadoop.model.WorkerJob;
import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

class DatasourceHandlerValidationTest {

    private final ObjectMapper mapper = new ObjectMapper();

    private WorkerJob job(String type, String operation, ClusterConnectionConfig config, ObjectNode request) {
        JobCluster cluster = new JobCluster("1", "demo", type, config);
        return new WorkerJob("job-1", 1L, operation, new WorkerJob.Payload(cluster, request),
                "dispatch-1", "2099-01-01T01:00:00Z");
    }

    private static ClusterConnectionConfig hdfsConfig(List<String> allowed) {
        return new ClusterConnectionConfig(
                null, null, null, null, null, null, null, null,
                false, null, null, null,
                "apache", "hdfs://127.0.0.1:1", null, false, "hdfs", allowed,
                null, null, null, null, null, null, null, null, null,
                null, null, null, null, null, null);
    }

    private static ClusterConnectionConfig hiveConfig() {
        return new ClusterConnectionConfig(
                null, null, null, null, null, null, null, null,
                false, null, null, null,
                "cdh6", null, null, false, null, null, "127.0.0.1", 10000,
                null, null, null, null, null, null, List.of("orbit_test"),
                null, null, null, null, null, null);
    }

    private static ClusterConnectionConfig hbaseConfig() {
        return new ClusterConnectionConfig(
                null, null, null, null, null, null, null, null,
                false, null, null, null,
                "cdp7", null, null, null, null, null, null, null, null, null, null,
                null, null, null, null, null, "zk1", 2181, "/hbase", null, List.of("orbit_test"));
    }

    private static String errorCode(JobResult result) {
        assertEquals("failed", result.status());
        assertTrue(result.result() instanceof WorkerError);
        return ((WorkerError) result.result()).code();
    }

    @Test
    void hdfsValidatesConfirmAndScopeBeforeConnecting() {
        HdfsJobHandler handler = new HdfsJobHandler(new DataSourceProperties(), mapper);
        ObjectNode delete = mapper.createObjectNode();
        delete.put("path", "/backup-test/a");
        delete.put("confirm", "wrong");
        JobResult badConfirm = handler.handle(job("hdfs", "hdfs.fs.delete", hdfsConfig(List.of("/backup-test")), delete));
        assertEquals("CONFIRMATION_REQUIRED", errorCode(badConfirm));

        ObjectNode scoped = mapper.createObjectNode();
        scoped.put("path", "/outside/a");
        JobResult outOfScope = handler.handle(job("hdfs", "hdfs.fs.mkdir", hdfsConfig(List.of("/backup-test")), scoped));
        assertEquals("RESOURCE_OUT_OF_SCOPE", errorCode(outOfScope));

        JobResult unsupported = handler.handle(job("hdfs", "hdfs.unknown", hdfsConfig(List.of()), mapper.createObjectNode()));
        assertEquals("UNSUPPORTED", errorCode(unsupported));
    }

    @Test
    void hiveValidatesConfirmScopeAndSqlGuardBeforeConnecting() {
        HiveJobHandler handler = new HiveJobHandler(new DataSourceProperties(), mapper);
        ObjectNode drop = mapper.createObjectNode();
        drop.put("database", "orbit_test");
        drop.put("table", "tbl");
        drop.put("confirm", "orbit_test.other");
        assertEquals("CONFIRMATION_REQUIRED",
                errorCode(handler.handle(job("hive", "hive.table.drop", hiveConfig(), drop))));

        ObjectNode scoped = mapper.createObjectNode();
        scoped.put("database", "prod_db");
        assertEquals("RESOURCE_OUT_OF_SCOPE",
                errorCode(handler.handle(job("hive", "hive.tables.list", hiveConfig(), scoped))));

        ObjectNode writeSql = mapper.createObjectNode();
        writeSql.put("sql", "DROP TABLE x");
        assertEquals("VALIDATION_FAILED",
                errorCode(handler.handle(job("hive", "hive.sql.readonly", hiveConfig(), writeSql))));

        ObjectNode badTable = mapper.createObjectNode();
        badTable.put("database", "orbit_test");
        badTable.put("table", "tbl;drop");
        assertEquals("VALIDATION_FAILED",
                errorCode(handler.handle(job("hive", "hive.table.describe", hiveConfig(), badTable))));
    }

    @Test
    void hbaseValidatesConfirmScopeAndNamesBeforeConnecting() {
        HBaseJobHandler handler = new HBaseJobHandler(new DataSourceProperties(), mapper);
        ObjectNode drop = mapper.createObjectNode();
        drop.put("namespace", "orbit_test");
        drop.put("table", "tbl");
        drop.put("confirm", "orbit_test:other");
        assertEquals("CONFIRMATION_REQUIRED",
                errorCode(handler.handle(job("hbase", "hbase.table.drop", hbaseConfig(), drop))));

        ObjectNode scoped = mapper.createObjectNode();
        scoped.put("namespace", "default");
        scoped.put("table", "tbl");
        assertEquals("RESOURCE_OUT_OF_SCOPE",
                errorCode(handler.handle(job("hbase", "hbase.table.describe", hbaseConfig(), scoped))));

        ObjectNode badNamespace = mapper.createObjectNode();
        badNamespace.put("namespace", "orbit_test");
        badNamespace.put("table", "bad table");
        assertEquals("VALIDATION_FAILED",
                errorCode(handler.handle(job("hbase", "hbase.table.describe", hbaseConfig(), badNamespace))));
    }
}
