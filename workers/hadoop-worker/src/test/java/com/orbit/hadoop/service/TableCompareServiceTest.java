package com.orbit.hadoop.service;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.config.KuduProperties;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.model.BatchCompareResult;
import com.orbit.hadoop.model.ClusterConfig;
import com.orbit.hadoop.model.TableCompareRequest;
import com.orbit.hadoop.model.TableCompareResult;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.Type;
import org.apache.kudu.client.AsyncKuduScanner;
import org.apache.kudu.client.KuduClient;
import org.apache.kudu.client.KuduScanner;
import org.apache.kudu.client.KuduTable;
import org.apache.kudu.client.RowResult;
import org.apache.kudu.client.RowResultIterator;
import org.junit.jupiter.api.Test;

import java.util.List;
import java.util.concurrent.atomic.AtomicInteger;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyInt;
import static org.mockito.ArgumentMatchers.anyLong;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

class TableCompareServiceTest {

    private final KuduProperties props = new KuduProperties();
    private final TableCompareService service = new TableCompareService(props);
    private final ClusterConfig leftConfig = config("left", "Left");
    private final ClusterConfig rightConfig = config("right", "Right");

    @Test
    void validatesModesLimitsAndPrefixDatabase() {
        TableCompareService.Validated prefix = TableCompareService.validate(new TableCompareRequest(
                "PREFIX", null, null, "src", "ignored", "rec_", true, 100, 5), leftConfig, rightConfig);
        assertEquals("prefix", prefix.mode());
        assertEquals("rec_src", prefix.rightDb());
        assertEquals("rec_", prefix.prefix());

        assertThrows(WorkerException.class, () -> TableCompareService.validate(new TableCompareRequest(
                "TABLE", "sys.t", "right.t", null, null, null, true, 100, 5), leftConfig, rightConfig));
        assertThrows(WorkerException.class, () -> TableCompareService.validate(new TableCompareRequest(
                "TABLE", "left.t", "right.t", null, null, null, true, 0, 5), leftConfig, rightConfig));
        assertThrows(WorkerException.class, () -> TableCompareService.validate(new TableCompareRequest(
                "TABLE", "left.t", "right.t", null, null, null, true, 100, 51), leftConfig, rightConfig));
    }

    @Test
    void comparesDataAndReturnsOnlyBoundedSamples() throws Exception {
        Fixture left = fixture("left.t", scanner(List.of(row(2, "left-only"), row(1, "same"))));
        Fixture right = fixture("right.t", scanner(List.of(row(1, "same"), row(3, "right-only"))));
        when(left.connection.tableExists("left.t")).thenReturn(true);
        when(right.connection.tableExists("right.t")).thenReturn(true);
        JobProgress progress = new JobProgress("job-1", "dispatch-1");

        TableCompareResult result = (TableCompareResult) service.compare(left.connection, right.connection,
                leftConfig, rightConfig, new TableCompareRequest("TABLE", "left.t", "right.t", null, null,
                        null, true, 100, 1), progress);

        assertFalse(result.consistent());
        assertEquals(1, result.data().matched());
        assertEquals(1, result.data().missing());
        assertEquals(1, result.data().extra());
        assertEquals(0, result.data().mismatch());
        assertEquals(1, result.data().missingSamples().size());
        assertEquals(1, result.data().extraSamples().size());
        assertTrue(result.data().missingSamples().get(0).leftRow().length() <= 500);
        assertEquals(2L, result.left().rows());
        assertEquals(2L, result.right().rows());
        assertEquals(4, progress.snapshot().processed());
        verify(left.scanner).close();
        verify(right.scanner).close();

        JsonNode json = new ObjectMapper().valueToTree(result);
        assertTrue(json.has("schemaEqual"));
        assertTrue(json.has("primaryKeyEqual"));
        assertTrue(json.get("left").has("clusterId"));
        assertFalse(json.has("schema_equal"));
    }

    @Test
    void exceedingMaxRowsOnEitherSideFailsTheComparison() throws Exception {
        Fixture left = fixture("left.t", scanner(List.of(row(1, "a"), row(2, "b"))));
        Fixture right = fixture("right.t", scanner(List.of(row(1, "a"))));
        when(left.connection.tableExists("left.t")).thenReturn(true);
        when(right.connection.tableExists("right.t")).thenReturn(true);
        TableCompareRequest request = new TableCompareRequest("TABLE", "left.t", "right.t", null, null,
                null, true, 1, 1);

        WorkerException error = assertThrows(WorkerException.class, () -> service.compare(left.connection,
                right.connection, leftConfig, rightConfig, request, new JobProgress("job-1", "dispatch-1")));

        assertEquals("VALIDATION_FAILED", error.getCode());
        assertTrue(error.getMessage().contains("left table"));
        verify(left.scanner).close();
        verify(right.client, never()).newScannerBuilder(any(KuduTable.class));
    }

    @Test
    void cancellationDuringRowLoopClosesScanner() throws Exception {
        JobProgress progress = new JobProgress("job-1", "dispatch-1");
        KuduScanner scanner = scanner(List.of(row(1, "a"), row(2, "b")), progress);
        Fixture left = fixture("left.t", scanner);
        Fixture right = fixture("right.t", scanner(List.of(row(1, "a"))));
        when(left.connection.tableExists("left.t")).thenReturn(true);
        when(right.connection.tableExists("right.t")).thenReturn(true);

        WorkerException error = assertThrows(WorkerException.class, () -> service.compare(left.connection,
                right.connection, leftConfig, rightConfig, new TableCompareRequest("TABLE", "left.t", "right.t",
                        null, null, null, true, 100, 1), progress));

        assertEquals("JOB_CANCELED", error.getCode());
        verify(scanner).close();
    }

    @Test
    void prefixBatchPairsByShortNameAndCanCompareSchemaOnly() throws Exception {
        Fixture left = fixture("src.t1", scanner(List.of()));
        Fixture right = fixture("rec_src.t1", scanner(List.of()));
        when(left.connection.listTables()).thenReturn(List.of("src.t1", "sys.tables"));
        when(right.connection.listTables()).thenReturn(List.of("rec_src.t1"));
        when(left.connection.tableExists("src.t1")).thenReturn(true);
        when(right.connection.tableExists("rec_src.t1")).thenReturn(true);

        BatchCompareResult result = (BatchCompareResult) service.compare(left.connection, right.connection,
                leftConfig, rightConfig, new TableCompareRequest("PREFIX", null, null, "src", null,
                        "rec_", false, 100, 1), new JobProgress("job-1", "dispatch-1"));

        assertTrue(result.allConsistent());
        assertEquals("rec_src", result.rightDb());
        assertEquals(1, result.totalTables());
        assertEquals("CONSISTENT", result.items().get(0).state());
        verify(left.client, never()).newScannerBuilder(any(KuduTable.class));
        verify(right.client, never()).newScannerBuilder(any(KuduTable.class));
    }

    private static Fixture fixture(String name, KuduScanner scanner) {
        KuduConnectionManager connection = mock(KuduConnectionManager.class);
        KuduClient client = mock(KuduClient.class);
        KuduTable table = mock(KuduTable.class);
        KuduScanner.KuduScannerBuilder builder = mock(KuduScanner.KuduScannerBuilder.class);
        Schema schema = new Schema(List.of(
                new ColumnSchema.ColumnSchemaBuilder("id", Type.INT32).key(true).nullable(false).build(),
                new ColumnSchema.ColumnSchemaBuilder("value", Type.STRING).key(false).nullable(true).build()));
        when(connection.client()).thenReturn(client);
        when(connection.operationTimeoutMs()).thenReturn(30_000);
        when(connection.table(name)).thenReturn(table);
        when(table.getName()).thenReturn(name);
        when(table.getSchema()).thenReturn(schema);
        when(client.newScannerBuilder(table)).thenReturn(builder);
        when(builder.cacheBlocks(false)).thenReturn(builder);
        when(builder.batchSizeBytes(anyInt())).thenReturn(builder);
        when(builder.readMode(AsyncKuduScanner.ReadMode.READ_LATEST)).thenReturn(builder);
        when(builder.scanRequestTimeout(anyLong())).thenReturn(builder);
        when(builder.limit(anyLong())).thenReturn(builder);
        when(builder.build()).thenReturn(scanner);
        return new Fixture(connection, client, table, scanner);
    }

    private static KuduScanner scanner(List<RowResult> rows) throws Exception {
        return scanner(rows, null);
    }

    private static KuduScanner scanner(List<RowResult> rows, JobProgress cancelAfterFirst) throws Exception {
        KuduScanner scanner = mock(KuduScanner.class);
        RowResultIterator iterator = mock(RowResultIterator.class);
        AtomicInteger hasNext = new AtomicInteger();
        AtomicInteger next = new AtomicInteger();
        when(scanner.hasMoreRows()).thenReturn(true, false);
        when(scanner.nextRows()).thenReturn(iterator);
        when(iterator.iterator()).thenReturn(iterator);
        when(iterator.hasNext()).thenAnswer(invocation -> hasNext.getAndIncrement() < rows.size());
        when(iterator.next()).thenAnswer(invocation -> {
            if (cancelAfterFirst != null) {
                cancelAfterFirst.requestCancel();
            }
            return rows.get(next.getAndIncrement());
        });
        return scanner;
    }

    private static RowResult row(int id, String value) {
        RowResult row = mock(RowResult.class);
        when(row.isNull(any(String.class))).thenReturn(false);
        when(row.getInt("id")).thenReturn(id);
        when(row.getString("value")).thenReturn(value);
        return row;
    }

    private static ClusterConfig config(String id, String name) {
        return new ClusterConfig(id, name, id + ":7051", null, null, null, null, null, null, null);
    }

    private record Fixture(KuduConnectionManager connection, KuduClient client, KuduTable table,
                           KuduScanner scanner) {
    }
}
