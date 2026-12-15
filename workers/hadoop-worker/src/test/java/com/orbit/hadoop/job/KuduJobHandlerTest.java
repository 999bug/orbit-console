package com.orbit.hadoop.job;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.IntNode;
import com.orbit.hadoop.config.KuduRuntime;
import com.orbit.hadoop.config.KuduRuntimeFactory;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.model.ClusterConfig;
import com.orbit.hadoop.model.ClusterConnectionConfig;
import com.orbit.hadoop.model.ClusterStatus;
import com.orbit.hadoop.model.ColumnDef;
import com.orbit.hadoop.model.CreateTableRequest;
import com.orbit.hadoop.model.JobCluster;
import com.orbit.hadoop.model.JobResult;
import com.orbit.hadoop.model.MaintenanceResult;
import com.orbit.hadoop.model.MutationRequest;
import com.orbit.hadoop.model.MutationResult;
import com.orbit.hadoop.model.QueryRequest;
import com.orbit.hadoop.model.QueryResponse;
import com.orbit.hadoop.model.TableCompareRequest;
import com.orbit.hadoop.model.TableDetail;
import com.orbit.hadoop.model.TestRunRequest;
import com.orbit.hadoop.model.TestRunResult;
import com.orbit.hadoop.model.WorkerError;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.model.WorkerJob;
import com.orbit.hadoop.service.ClusterStatusService;
import com.orbit.hadoop.service.DdlService;
import com.orbit.hadoop.service.MaintenanceService;
import com.orbit.hadoop.service.RowService;
import com.orbit.hadoop.service.TableCatalogService;
import com.orbit.hadoop.service.TableCompareService;
import com.orbit.hadoop.service.TableSchemaService;
import com.orbit.hadoop.service.TestActionService;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.ArgumentCaptor;
import org.mockito.Mock;
import org.mockito.junit.jupiter.MockitoExtension;

import java.time.Clock;
import java.time.Instant;
import java.time.ZoneOffset;
import java.util.List;
import java.util.Map;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertSame;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.doThrow;
import static org.mockito.Mockito.lenient;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.times;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

@ExtendWith(MockitoExtension.class)
class KuduJobHandlerTest {

    private static final Instant NOW = Instant.parse("2026-01-01T00:00:00Z");
    private static final String EXPIRES = "2026-01-01T01:00:00Z";

    @Mock
    private KuduRuntimeFactory runtimeFactory;
    @Mock
    private KuduRuntime runtime;
    @Mock
    private TableCatalogService catalog;
    @Mock
    private TableSchemaService schema;
    @Mock
    private RowService rows;
    @Mock
    private DdlService ddl;
    @Mock
    private ClusterStatusService status;
    @Mock
    private MaintenanceService maintenance;
    @Mock
    private TestActionService testActions;
    @Mock
    private TableCompareService compare;
    @Mock
    private KuduRuntime rightRuntime;

    private final ObjectMapper mapper = new ObjectMapper();
    private KuduJobHandler handler;

    @BeforeEach
    void setUp() {
        handler = new KuduJobHandler(runtimeFactory, mapper, Clock.fixed(NOW, ZoneOffset.UTC));
        lenient().when(runtimeFactory.create(any(ClusterConfig.class))).thenReturn(runtime);
    }

    @Test
    void probesClusterAndClosesRuntime() {
        when(runtime.probe()).thenReturn(new com.orbit.hadoop.kudu.KuduConnectionManager.ProbeResult(
                true, 3, 12, null));

        JobResult result = handler.handle(job("kudu.cluster.test", null));

        assertEquals("success", result.status());
        assertEquals(3, ((com.orbit.hadoop.kudu.KuduConnectionManager.ProbeResult) result.result()).tableCount());
        assertEquals("dispatch-1", result.dispatchToken());
        verify(runtime).close();
    }

    @Test
    void failedProbeBecomesStructuredUnavailableFailure() {
        when(runtime.probe()).thenReturn(new com.orbit.hadoop.kudu.KuduConnectionManager.ProbeResult(
                false, -1, 12, "Kudu master addresses are unreachable"));

        JobResult result = handler.handle(job("kudu.cluster.test", null));

        assertEquals("failed", result.status());
        WorkerError error = assertInstanceOf(WorkerError.class, result.result());
        assertEquals("KUDU_UNAVAILABLE", error.code());
        assertEquals("Kudu master addresses are unreachable", error.message());
        assertTrue(error.retryable());
        assertEquals("dispatch-1", result.dispatchToken());
        verify(runtime).close();
    }

    @Test
    void returnsClusterStatus() {
        ClusterStatus expected = new ClusterStatus("demo", true, "cluster-id", "1.17.1",
                "master:7051", List.of(), List.of(), new ClusterStatus.Counts(0, 0, 0, 0),
                new ClusterStatus.WebUiStatus(false, false, null, null), 4);
        when(runtime.status()).thenReturn(status);
        when(status.status()).thenReturn(expected);

        JobResult result = handler.handle(job("kudu.cluster.status", null));

        assertSame(expected, result.result());
        verify(runtime).close();
    }

    @Test
    void listsTablesUsingExplicitClusterOverrides() {
        TableCatalogService.TableListResponse expected = new TableCatalogService.TableListResponse(
                List.of(), 0, "NONE");
        when(runtime.catalog()).thenReturn(catalog);
        when(catalog.list()).thenReturn(expected);
        WorkerJob job = job("kudu.tables.list", null, "kudu", "1", "master-a:7051,master-b:7051",
                1L, EXPIRES, 111, 222, 333);

        JobResult result = handler.handle(job);

        assertSame(expected, result.result());
        ArgumentCaptor<ClusterConfig> captor = ArgumentCaptor.forClass(ClusterConfig.class);
        verify(runtimeFactory).create(captor.capture());
        ClusterConfig config = captor.getValue();
        assertEquals("1", config.id());
        assertEquals("demo", config.name());
        assertEquals("master-a:7051,master-b:7051", config.masters());
        assertEquals(111, config.operationTimeoutMs());
        assertEquals(222, config.adminTimeoutMs());
        assertEquals(333, config.connectTimeoutMs());
        verify(runtime).close();
    }

    @Test
    void describesTable() {
        TableDetail expected = new TableDetail("db.t", "t", "db", false, false, "table-id", 1,
                null, null, List.of("id"), List.of(), null, null);
        when(runtime.schema()).thenReturn(schema);
        when(schema.detail("db.t")).thenReturn(expected);

        JobResult result = handler.handle(job("kudu.table.describe", json("{\"table\":\"db.t\"}")));

        assertSame(expected, result.result());
        verify(schema).detail("db.t");
        verify(runtime).close();
    }

    @Test
    void bindsAndExecutesQuery() {
        QueryResponse expected = new QueryResponse(List.of(), List.of(), 5, 2, 0, false, 0, false, 1, false);
        when(runtime.rows()).thenReturn(rows);
        when(rows.query(eq("db.t"), any(QueryRequest.class), any(JobProgress.class))).thenReturn(expected);

        JobResult result = handler.handle(job("kudu.table.query",
                json("{\"table\":\"db.t\",\"columns\":[\"id\"],\"limit\":5,\"offset\":2}")));

        assertSame(expected, result.result());
        ArgumentCaptor<QueryRequest> captor = ArgumentCaptor.forClass(QueryRequest.class);
        verify(rows).query(eq("db.t"), captor.capture(), any(JobProgress.class));
        assertEquals(List.of("id"), captor.getValue().columns());
        assertEquals(5, captor.getValue().limit());
        assertEquals(2, captor.getValue().offset());
        verify(runtime).close();
    }

    @Test
    void createsTable() {
        when(runtime.ddl()).thenReturn(ddl);

        JobResult result = handler.handle(job("kudu.table.create", json("""
                {"name":"db.t","numReplicas":1,"columns":[
                  {"name":"id","type":"INT32","key":true,"nullable":false},
                  {"name":"value","type":"STRING","key":false,"nullable":true}]}
                """)));

        assertEquals("success", result.status());
        ArgumentCaptor<CreateTableRequest> captor = ArgumentCaptor.forClass(CreateTableRequest.class);
        verify(ddl).create(captor.capture());
        assertEquals("db.t", captor.getValue().name());
        assertEquals(2, captor.getValue().columns().size());
        assertEquals("db.t", ((Map<?, ?>) result.result()).get("table"));
        verify(runtime).close();
    }

    @Test
    void dropRenameAndColumnOperationsAreRouted() {
        when(runtime.ddl()).thenReturn(ddl);

        assertSuccess(handler.handle(job("kudu.table.drop",
                json("{\"table\":\"db.t\",\"confirm\":\"db.t\",\"acknowledge\":true}"))));
        verify(ddl).drop("db.t", "db.t");

        assertSuccess(handler.handle(job("kudu.table.rename",
                json("{\"table\":\"db.t\",\"newName\":\"db.t2\"}"))));
        verify(ddl).rename("db.t", "db.t2");

        assertSuccess(handler.handle(job("kudu.table.columns.add", json("""
                {"table":"db.t","column":{"name":"extra","type":"STRING","key":false,"nullable":true}}
                """))));
        ArgumentCaptor<ColumnDef> column = ArgumentCaptor.forClass(ColumnDef.class);
        verify(ddl).addColumn(eq("db.t"), column.capture());
        assertEquals("extra", column.getValue().name());

        assertSuccess(handler.handle(job("kudu.table.columns.drop",
                json("{\"table\":\"db.t\",\"column\":\"extra\"}"))));
        verify(ddl).dropColumn("db.t", "extra");
        verify(runtime, times(4)).close();
    }

    @Test
    void successfulMutationReturnsCounts() {
        MutationResult expected = new MutationResult("UPSERT", 1, 1, 0, List.of());
        when(runtime.rows()).thenReturn(rows);
        when(rows.mutate(eq("db.t"), any(MutationRequest.class), any(JobProgress.class))).thenReturn(expected);

        JobResult result = handler.handle(job("kudu.rows.mutate", json("""
                {"table":"db.t","op":"UPSERT","stopOnError":true,"rows":[{"id":1}]}
                """)));

        assertSuccess(result);
        assertSame(expected, result.result());
        ArgumentCaptor<MutationRequest> captor = ArgumentCaptor.forClass(MutationRequest.class);
        verify(rows).mutate(eq("db.t"), captor.capture(), any(JobProgress.class));
        assertEquals("UPSERT", captor.getValue().op());
        assertEquals(Boolean.TRUE, captor.getValue().stopOnError());
        assertEquals(IntNode.valueOf(1), captor.getValue().rows().get(0).get("id"));
    }

    @Test
    void partialMutationFailureKeepsDetailedResult() {
        MutationResult mutation = new MutationResult("UPSERT", 2, 1, 1,
                List.of(new MutationResult.RowError(1, "(id=2)", "duplicate key")));
        when(runtime.rows()).thenReturn(rows);
        when(rows.mutate(eq("db.t"), any(MutationRequest.class), any(JobProgress.class))).thenReturn(mutation);

        JobResult result = handler.handle(job("kudu.rows.mutate",
                json("{\"table\":\"db.t\",\"op\":\"UPSERT\",\"rows\":[{\"id\":1},{\"id\":2}]}")));

        assertEquals("failed", result.status());
        assertTrue(result.error().startsWith("MUTATION_PARTIAL_FAILURE:"));
        Map<?, ?> details = assertInstanceOf(Map.class, result.result());
        assertEquals("MUTATION_PARTIAL_FAILURE", ((WorkerError) details.get("error")).code());
        assertSame(mutation, details.get("mutation"));
        verify(runtime).close();
    }

    @Test
    void workerExceptionBecomesStructuredFailure() {
        when(runtime.rows()).thenReturn(rows);
        when(rows.query(eq("db.t"), any(QueryRequest.class), any(JobProgress.class)))
                .thenThrow(WorkerException.unavailable("Kudu is unavailable",
                        new IllegalStateException("sensitive stack detail")));

        JobResult result = handler.handle(job("kudu.table.query", json("{\"table\":\"db.t\"}")));

        assertEquals("failed", result.status());
        WorkerError error = assertInstanceOf(WorkerError.class, result.result());
        assertEquals("KUDU_UNAVAILABLE", error.code());
        assertEquals("Kudu is unavailable", error.message());
        assertTrue(error.retryable());
        verify(runtime).close();
    }

    @Test
    void unexpectedExceptionDoesNotLeakDetails() {
        when(runtime.rows()).thenReturn(rows);
        when(rows.query(eq("db.t"), any(QueryRequest.class), any(JobProgress.class)))
                .thenThrow(new IllegalStateException("secret implementation detail"));

        JobResult result = handler.handle(job("kudu.table.query", json("{\"table\":\"db.t\"}")));

        WorkerError error = assertInstanceOf(WorkerError.class, result.result());
        assertEquals("INTERNAL", error.code());
        assertEquals("worker could not execute the job", error.message());
        assertTrue(!result.error().contains("secret"));
    }

    @Test
    void rejectsExpiredJobBeforeCreatingRuntime() {
        JobResult result = handler.handle(job("kudu.tables.list", null, "kudu", "1", "master:7051",
                1L, "2025-12-31T23:59:59Z"));

        WorkerError error = assertInstanceOf(WorkerError.class, result.result());
        assertEquals("JOB_EXPIRED", error.code());
        verify(runtimeFactory, never()).create(any(ClusterConfig.class));
        verify(runtime, never()).close();
    }

    @Test
    void rejectsMissingOrMalformedExpiry() {
        WorkerError missing = assertInstanceOf(WorkerError.class,
                handler.handle(job("kudu.tables.list", null, "kudu", "1", "master:7051", 1L, null)).result());
        assertEquals("VALIDATION_FAILED", missing.code());
        WorkerError malformed = assertInstanceOf(WorkerError.class,
                handler.handle(job("kudu.tables.list", null, "kudu", "1", "master:7051", 1L, "tomorrow")).result());
        assertEquals("VALIDATION_FAILED", malformed.code());
        verify(runtimeFactory, never()).create(any(ClusterConfig.class));
        verify(runtime, never()).close();
    }

    @Test
    void rejectsUnsupportedOperationAndCluster() {
        JobResult unsupported = handler.handle(job("hadoop.jobs.run", null));
        assertEquals("UNSUPPORTED", ((WorkerError) unsupported.result()).code());
        JobResult cluster = handler.handle(job("kudu.tables.list", null, "hive", "1", "master:7051", 1L, EXPIRES));
        assertEquals("UNSUPPORTED", ((WorkerError) cluster.result()).code());
        verify(runtimeFactory, never()).create(any(ClusterConfig.class));
        verify(runtime, never()).close();
    }

    @Test
    void rejectsMismatchedClusterIdsAndInvalidMasters() {
        JobResult mismatch = handler.handle(job("kudu.tables.list", null, "kudu", "2", "master:7051", 1L, EXPIRES));
        assertEquals("VALIDATION_FAILED", ((WorkerError) mismatch.result()).code());
        JobResult masters = handler.handle(job("kudu.tables.list", null, "kudu", "1", "not-an-address", 1L, EXPIRES));
        assertEquals("VALIDATION_FAILED", ((WorkerError) masters.result()).code());
        verify(runtimeFactory, never()).create(any(ClusterConfig.class));
        verify(runtime, never()).close();
    }

    @Test
    void routesTruncateAndBatchDropToMaintenanceService() {
        when(runtime.maintenance()).thenReturn(maintenance);
        MaintenanceResult truncated = new MaintenanceResult("TRUNCATE", 3, 3, 3, 0, 3L, List.of());
        when(maintenance.truncate(any(), any(JobProgress.class))).thenReturn(truncated);

        JobResult truncateResult = handler.handle(job("kudu.table.truncate",
                json("{\"table\":\"db.t\",\"confirm\":\"db.t\",\"acknowledge\":true,\"max_rows\":10}")));

        assertSuccess(truncateResult);
        assertSame(truncated, truncateResult.result());
        MaintenanceResult dropped = new MaintenanceResult("DROP_PREFIX", 1, 1, 1, 0, 1L, List.of());
        when(maintenance.drop(any(), any(JobProgress.class))).thenReturn(dropped);
        JobResult dropResult = handler.handle(job("kudu.tables.drop",
                json("{\"mode\":\"PREFIX\",\"value\":\"tmp_\",\"confirm\":\"tmp_\",\"acknowledge\":true}")));
        assertSuccess(dropResult);
        assertSame(dropped, dropResult.result());
        verify(runtime, times(2)).close();
    }

    @Test
    void routesTestRunAndReturnsPerTableResults() {
        when(runtime.testActions()).thenReturn(testActions);
        TestRunResult expected = new TestRunResult(List.of(new TestRunResult.TestTableResult(
                "db.t", 1, 2, "bk_test_x", 0, null)));
        when(testActions.run(any(), any(JobProgress.class))).thenReturn(expected);

        JobResult result = handler.handle(job("kudu.test.run", json("""
                {"tables":["db.t"],"actions":{"delete_rows":true,"delete_count":1,
                  "add_rows":true,"add_count":2,"add_column":true,"column_type":"STRING","column_mode":"REPLACE"}}
                """)));

        assertSuccess(result);
        assertSame(expected, result.result());
        ArgumentCaptor<TestRunRequest> request = ArgumentCaptor.forClass(TestRunRequest.class);
        verify(testActions).run(request.capture(), any(JobProgress.class));
        assertEquals(1, request.getValue().actions().deleteCount());
        assertEquals(2, request.getValue().actions().addCount());
        assertEquals("STRING", request.getValue().actions().columnType());
        verify(runtime).close();
    }

    @Test
    void compareUsesPayloadClusterAsLeftAndTargetClusterAsRight() {
        KuduConnectionManager leftConnection = mock(KuduConnectionManager.class);
        KuduConnectionManager rightConnection = mock(KuduConnectionManager.class);
        when(runtime.connection()).thenReturn(leftConnection);
        when(runtime.compare()).thenReturn(compare);
        when(rightRuntime.connection()).thenReturn(rightConnection);
        when(runtimeFactory.create(any(ClusterConfig.class))).thenReturn(runtime, rightRuntime);
        Map<String, Object> expected = Map.of("consistent", true);
        when(compare.compare(eq(leftConnection), eq(rightConnection), any(ClusterConfig.class),
                any(ClusterConfig.class), any(), any(JobProgress.class))).thenReturn(expected);
        JobCluster target = new JobCluster("2", "right", "kudu",
                new ClusterConnectionConfig("right:7051", null, null, null, null, null, null, null));
        WorkerJob compareJob = new WorkerJob("job-1", 1L, "kudu.compare.run",
                new WorkerJob.Payload(new JobCluster("1", "demo", "kudu",
                        new ClusterConnectionConfig("left:7051", null, null, null, null, null, null, null)),
                        json("{\"mode\":\"TABLE\",\"left_table\":\"db.t1\",\"right_table\":\"db.t2\"}")),
                "dispatch-1", EXPIRES, target);

        JobResult result = handler.handle(compareJob);

        assertSuccess(result);
        assertSame(expected, result.result());
        ArgumentCaptor<ClusterConfig> configs = ArgumentCaptor.forClass(ClusterConfig.class);
        verify(runtimeFactory, times(2)).create(configs.capture());
        assertEquals("left:7051", configs.getAllValues().get(0).masters());
        assertEquals("right:7051", configs.getAllValues().get(1).masters());
        ArgumentCaptor<TableCompareRequest> request = ArgumentCaptor.forClass(TableCompareRequest.class);
        verify(compare).compare(eq(leftConnection), eq(rightConnection), any(ClusterConfig.class),
                any(ClusterConfig.class), request.capture(), any(JobProgress.class));
        assertEquals("db.t1", request.getValue().leftTable());
        assertEquals("db.t2", request.getValue().rightTable());
        verify(runtime).close();
        verify(rightRuntime).close();
    }

    @Test
    void mapsKerberosFieldsIntoRuntimeClusterConfig() {
        when(runtime.probe()).thenReturn(new com.orbit.hadoop.kudu.KuduConnectionManager.ProbeResult(
                true, 1, 5, null));
        JobCluster cluster = new JobCluster("1", "secure", "kudu",
                new ClusterConnectionConfig("master:7051", null, null, null, null, null, null, null,
                        true, "orbit@EXAMPLE.COM", "/etc/security/keytabs/orbit.keytab", "/etc/krb5.conf"));
        WorkerJob secureJob = new WorkerJob("job-1", 1L, "kudu.cluster.test",
                new WorkerJob.Payload(cluster, null), "dispatch-1", EXPIRES);

        JobResult result = handler.handle(secureJob);

        assertSuccess(result);
        ArgumentCaptor<ClusterConfig> captor = ArgumentCaptor.forClass(ClusterConfig.class);
        verify(runtimeFactory).create(captor.capture());
        ClusterConfig config = captor.getValue();
        assertTrue(config.kerberos());
        assertEquals("orbit@EXAMPLE.COM", config.kerberosPrincipal());
        assertEquals("/etc/security/keytabs/orbit.keytab", config.kerberosKeytabPath());
        assertEquals("/etc/krb5.conf", config.kerberosKrb5ConfPath());
    }

    @Test
    void deserializesKerberosFieldsFromSnakeCaseConfig() throws Exception {
        ClusterConnectionConfig config = mapper.readValue("""
                {"masters":"master:7051","kerberos_enabled":true,"kerberos_principal":"orbit@EXAMPLE.COM",
                 "kerberos_keytab_path":"/etc/security/keytabs/orbit.keytab","kerberos_krb5_conf_path":"/etc/krb5.conf"}
                """, ClusterConnectionConfig.class);

        assertEquals(Boolean.TRUE, config.kerberosEnabled());
        assertEquals("orbit@EXAMPLE.COM", config.kerberosPrincipal());
        assertEquals("/etc/security/keytabs/orbit.keytab", config.kerberosKeytabPath());
        assertEquals("/etc/krb5.conf", config.kerberosKrb5ConfPath());
    }

    @Test
    void replicasOperationExplicitlyReportsUnsupportedClientLimitation() {
        JobResult result = handler.handle(job("kudu.table.replicas", json("{\"table\":\"db.t\"}")));

        assertEquals("failed", result.status());
        WorkerError error = assertInstanceOf(WorkerError.class, result.result());
        assertEquals("UNSUPPORTED", error.code());
        assertTrue(error.message().contains("1.17.1"));
        verify(runtime).close();
    }

    @Test
    void preCanceledJobReturnsCanceledWithoutCreatingRuntime() {
        JobProgress progress = new JobProgress("job-1", "dispatch-1");
        progress.requestCancel();

        JobResult result = handler.handle(job("kudu.tables.list", null), progress);

        assertEquals("canceled", result.status());
        assertEquals("JOB_CANCELED", ((WorkerError) result.result()).code());
        verify(runtimeFactory, never()).create(any(ClusterConfig.class));
    }

    @Test
    void destructiveConfirmationIsPassedToService() {
        when(runtime.ddl()).thenReturn(ddl);
        doThrow(WorkerException.conflict("CONFIRM_REQUIRED", "confirmation required"))
                .when(ddl).drop("db.t", "wrong");

        JobResult result = handler.handle(job("kudu.table.drop",
                json("{\"table\":\"db.t\",\"confirm\":\"wrong\"}")));

        assertEquals("CONFIRM_REQUIRED", ((WorkerError) result.result()).code());
    }

    private static void assertSuccess(JobResult result) {
        assertEquals("success", result.status());
        assertEquals("dispatch-1", result.dispatchToken());
        assertNull(result.error());
    }

    private JsonNode json(String value) {
        try {
            return mapper.readTree(value);
        } catch (Exception e) {
            throw new IllegalArgumentException(e);
        }
    }

    private WorkerJob job(String operation, JsonNode request) {
        return job(operation, request, "kudu", "1", "master:7051", 1L, EXPIRES);
    }

    private WorkerJob job(String operation, JsonNode request, String type, String clusterId, String masters,
                          Long jobClusterId, String expiresAt) {
        return job(operation, request, type, clusterId, masters, jobClusterId, expiresAt,
                null, null, null);
    }

    private WorkerJob job(String operation, JsonNode request, String type, String clusterId, String masters,
                          Long jobClusterId, String expiresAt, Integer operationTimeout, Integer adminTimeout,
                          Integer connectTimeout) {
        JobCluster cluster = new JobCluster(clusterId, "demo", type,
                new ClusterConnectionConfig(masters, operationTimeout, adminTimeout, connectTimeout,
                        null, null, null, null));
        return new WorkerJob("job-1", jobClusterId, operation, new WorkerJob.Payload(cluster, request),
                "dispatch-1", expiresAt);
    }
}
