package com.orbit.hadoop.service;

import com.orbit.hadoop.config.KuduProperties;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.kudu.KuduSessionTemplate;
import com.orbit.hadoop.model.ColumnDef;
import com.orbit.hadoop.model.MutationResult;
import com.orbit.hadoop.model.TestActionSpec;
import com.orbit.hadoop.model.TestRunRequest;
import com.orbit.hadoop.model.TestRunResult;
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
import org.mockito.ArgumentCaptor;
import org.mockito.InOrder;

import java.util.List;
import java.util.concurrent.atomic.AtomicInteger;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyBoolean;
import static org.mockito.ArgumentMatchers.anyInt;
import static org.mockito.ArgumentMatchers.anyList;
import static org.mockito.ArgumentMatchers.anyLong;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.inOrder;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.times;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

class TestActionServiceTest {

    @Test
    void runsDeleteReplaceColumnThenInsertAndRetriesSeedOnce() throws Exception {
        KuduConnectionManager connection = mock(KuduConnectionManager.class);
        KuduClient client = mock(KuduClient.class);
        KuduTable table = mock(KuduTable.class);
        KuduScanner deleting = scanner(List.of(row(1)));
        KuduScanner existing = scanner(List.of(row(1)));
        KuduSessionTemplate session = mock(KuduSessionTemplate.class);
        DdlService ddl = mock(DdlService.class);
        when(connection.client()).thenReturn(client);
        when(connection.operationTimeoutMs()).thenReturn(30_000);
        when(connection.table("db.t")).thenReturn(table);
        when(table.getName()).thenReturn("db.t");
        when(table.getSchema()).thenReturn(schema(true));
        stubBuilder(client, table, deleting, existing);
        when(session.apply(eq("db.t"), eq("DELETE"), anyList(), eq(false), any()))
                .thenReturn(new MutationResult("DELETE", 1, 1, 0, List.of()));
        when(session.apply(eq("db.t"), eq("INSERT"), anyList(), eq(false), any()))
                .thenReturn(new MutationResult("INSERT", 2, 0, 2, List.of()))
                .thenReturn(new MutationResult("INSERT", 2, 2, 0, List.of()));
        TestActionService service = new TestActionService(connection, ddl, session, new KuduProperties());
        JobProgress progress = new JobProgress("job-1", "dispatch-1");

        TestRunResult result = service.run(new TestRunRequest(List.of("db.t"), new TestActionSpec(
                true, 1, true, 2, true, "INT32", "REPLACE")), progress);

        TestRunResult.TestTableResult tableResult = result.tables().get(0);
        assertEquals(1, tableResult.deleted());
        assertEquals(2, tableResult.added());
        assertEquals(0, tableResult.failed());
        assertNotEquals("bk_test_old", tableResult.column());
        assertEquals(3, progress.snapshot().processed());
        assertEquals(3, progress.snapshot().totalEstimate());
        InOrder order = inOrder(session, ddl);
        order.verify(session).apply(eq("db.t"), eq("DELETE"), anyList(), eq(false), any());
        order.verify(ddl).dropColumn("db.t", "bk_test_old");
        order.verify(ddl).addColumn(eq("db.t"), any(ColumnDef.class));
        order.verify(session, times(2)).apply(eq("db.t"), eq("INSERT"), anyList(), eq(false), any());
        ArgumentCaptor<ColumnDef> column = ArgumentCaptor.forClass(ColumnDef.class);
        verify(ddl).addColumn(eq("db.t"), column.capture());
        assertEquals("INT32", column.getValue().type());
        assertEquals(true, column.getValue().nullable());
        verify(deleting).close();
        verify(existing).close();
    }

    @Test
    void autoCreateTablesActionWorksWithoutSelectedTables() {
        KuduConnectionManager connection = mock(KuduConnectionManager.class);
        DdlService ddl = mock(DdlService.class);
        KuduSessionTemplate session = mock(KuduSessionTemplate.class);
        KuduTable table = mock(KuduTable.class);
        when(connection.table(anyString())).thenReturn(table);
        when(table.getSchema()).thenReturn(autoSchema());
        when(session.apply(anyString(), eq("INSERT"), anyList(), eq(true), any()))
                .thenAnswer(invocation -> {
                    List<?> rows = invocation.getArgument(2);
                    return new MutationResult("INSERT", rows.size(), rows.size(), 0, List.of());
                });
        TestActionService service = new TestActionService(connection, ddl, session, new KuduProperties());
        JobProgress progress = new JobProgress("job-1", "dispatch-1");

        TestRunResult result = service.run(new TestRunRequest(List.of(), new TestActionSpec(
                false, null, false, null, false, null, null,
                true, null, "auto_", 2, 3)), progress);

        assertEquals(2, result.tables().size());
        for (TestRunResult.TestTableResult tableResult : result.tables()) {
            assertNotEquals(null, tableResult.table());
            assertEquals(3, tableResult.added());
            assertEquals(0, tableResult.failed());
        }
        verify(ddl, times(2)).create(any());
        verify(session, times(2)).apply(anyString(), eq("INSERT"), anyList(), eq(true), any());
        assertEquals(2, progress.snapshot().processed());
    }

    @Test
    void singleTableFailureDoesNotBlockRemainingTables() throws Exception {
        KuduConnectionManager connection = mock(KuduConnectionManager.class);
        KuduClient client = mock(KuduClient.class);
        KuduTable good = mock(KuduTable.class);
        KuduScanner scanner = scanner(List.of(row(1)));
        KuduSessionTemplate session = mock(KuduSessionTemplate.class);
        when(connection.client()).thenReturn(client);
        when(connection.operationTimeoutMs()).thenReturn(30_000);
        when(connection.table("bad.t")).thenThrow(WorkerException.notFound("missing"));
        when(connection.table("good.t")).thenReturn(good);
        when(good.getName()).thenReturn("good.t");
        when(good.getSchema()).thenReturn(schema(false));
        stubBuilder(client, good, scanner);
        when(session.apply(eq("good.t"), eq("DELETE"), anyList(), eq(false), any()))
                .thenReturn(new MutationResult("DELETE", 1, 1, 0, List.of()));
        TestActionService service = new TestActionService(connection, mock(DdlService.class), session,
                new KuduProperties());

        TestRunResult result = service.run(new TestRunRequest(List.of("bad.t", "good.t"),
                new TestActionSpec(true, 1, false, null, false, null, null)),
                new JobProgress("job-1", "dispatch-1"));

        assertEquals(2, result.tables().size());
        assertEquals(1, result.tables().get(0).failed());
        assertEquals(0, result.tables().get(1).failed());
        assertEquals(1, result.tables().get(1).deleted());
        verify(session).apply(eq("good.t"), eq("DELETE"), anyList(), eq(false), any());
    }

    @Test
    void cancellationDuringScanIsPropagatedAndScannerIsClosed() throws Exception {
        KuduConnectionManager connection = mock(KuduConnectionManager.class);
        KuduClient client = mock(KuduClient.class);
        KuduTable table = mock(KuduTable.class);
        JobProgress progress = new JobProgress("job-1", "dispatch-1");
        KuduScanner scanner = scanner(List.of(row(1), row(2)), progress);
        when(connection.client()).thenReturn(client);
        when(connection.operationTimeoutMs()).thenReturn(30_000);
        when(connection.table("db.t")).thenReturn(table);
        when(table.getName()).thenReturn("db.t");
        when(table.getSchema()).thenReturn(schema(false));
        stubBuilder(client, table, scanner);
        TestActionService service = new TestActionService(connection, mock(DdlService.class),
                mock(KuduSessionTemplate.class), new KuduProperties());

        WorkerException error = assertThrows(WorkerException.class, () -> service.run(
                new TestRunRequest(List.of("db.t"), new TestActionSpec(true, 1, false, null, false, null, null)),
                progress));

        assertEquals("JOB_CANCELED", error.getCode());
        verify(scanner).close();
    }

    private static Schema schema(boolean previousTestColumn) {
        ColumnSchema id = new ColumnSchema.ColumnSchemaBuilder("id", Type.INT32).key(true).nullable(false).build();
        if (!previousTestColumn) {
            return new Schema(List.of(id));
        }
        return new Schema(List.of(id,
                new ColumnSchema.ColumnSchemaBuilder("bk_test_old", Type.STRING).key(false).nullable(true).build()));
    }

    private static Schema autoSchema() {
        return new Schema(List.of(
                new ColumnSchema.ColumnSchemaBuilder("id", Type.INT32).key(true).nullable(false).build(),
                new ColumnSchema.ColumnSchemaBuilder("name", Type.STRING).key(false).nullable(true).build(),
                new ColumnSchema.ColumnSchemaBuilder("value", Type.INT64).key(false).nullable(true).build(),
                new ColumnSchema.ColumnSchemaBuilder("payload", Type.STRING).key(false).nullable(true).build(),
                new ColumnSchema.ColumnSchemaBuilder("created_at", Type.UNIXTIME_MICROS).key(false).nullable(true).build()));
    }

    private static RowResult row(int id) {
        RowResult row = mock(RowResult.class);
        when(row.isNull("id")).thenReturn(false);
        when(row.getInt("id")).thenReturn(id);
        return row;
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

    private static void stubBuilder(KuduClient client, KuduTable table, KuduScanner... scanners) {
        KuduScanner.KuduScannerBuilder builder = mock(KuduScanner.KuduScannerBuilder.class);
        when(client.newScannerBuilder(table)).thenReturn(builder);
        when(builder.setProjectedColumnNames(anyList())).thenReturn(builder);
        when(builder.cacheBlocks(false)).thenReturn(builder);
        when(builder.batchSizeBytes(anyInt())).thenReturn(builder);
        when(builder.readMode(AsyncKuduScanner.ReadMode.READ_LATEST)).thenReturn(builder);
        when(builder.scanRequestTimeout(anyLong())).thenReturn(builder);
        when(builder.limit(anyLong())).thenReturn(builder);
        when(builder.build()).thenReturn(scanners[0], java.util.Arrays.copyOfRange(scanners, 1, scanners.length));
    }
}
