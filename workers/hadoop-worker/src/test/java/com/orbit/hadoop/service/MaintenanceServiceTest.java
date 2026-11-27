package com.orbit.hadoop.service;

import com.orbit.hadoop.config.KuduProperties;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.kudu.KuduSessionTemplate;
import com.orbit.hadoop.model.MaintenanceRequest;
import com.orbit.hadoop.model.MaintenanceResult;
import com.orbit.hadoop.model.MutationResult;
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
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyBoolean;
import static org.mockito.ArgumentMatchers.anyList;
import static org.mockito.ArgumentMatchers.anyLong;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.doThrow;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

class MaintenanceServiceTest {

    @Test
    void validatesDestructiveConfirmationsAndMaxRows() {
        MaintenanceService.ValidatedTruncate valid = MaintenanceService.validateTruncate(
                new MaintenanceRequest.Truncate("db.t", "db.t", true, 10));
        assertEquals("db.t", valid.table());
        assertEquals(10, valid.maxRows());

        assertThrows(WorkerException.class, () -> MaintenanceService.validateTruncate(
                new MaintenanceRequest.Truncate("db.t", "t", true, 10)));
        assertThrows(WorkerException.class, () -> MaintenanceService.validateTruncate(
                new MaintenanceRequest.Truncate("db.t", "db.t", false, 10)));
        assertThrows(WorkerException.class, () -> MaintenanceService.validateTruncate(
                new MaintenanceRequest.Truncate("sys.t", "sys.t", true, 10)));
        assertThrows(WorkerException.class, () -> MaintenanceService.validateTruncate(
                new MaintenanceRequest.Truncate("db.t", "db.t", true, 0)));
    }

    @Test
    void dropMatchingUsesLiteralPrefixSuffixAndFirstDatabaseSegment() {
        List<String> tables = List.of("db.t1", "impala::db.t2", "db.t*", "db.t%", "other.t1_bak",
                "sys.tables", "kudu.local_table");
        MaintenanceService.DropPlan db = MaintenanceService.planDrop(
                new MaintenanceRequest.TablesDrop("DB", "db", "db", true), tables);
        assertEquals("DROP_DB", db.type());
        assertEquals(List.of("db.t%", "db.t*", "db.t1", "impala::db.t2"), db.tables());

        MaintenanceService.DropPlan prefix = MaintenanceService.planDrop(
                new MaintenanceRequest.TablesDrop("PREFIX", "db.t*", "db.t*", true), tables);
        assertEquals(List.of("db.t*"), prefix.tables());
        MaintenanceService.DropPlan suffix = MaintenanceService.planDrop(
                new MaintenanceRequest.TablesDrop("SUFFIX", "%", "%", true), tables);
        assertEquals(List.of("db.t%"), suffix.tables());

        assertThrows(WorkerException.class, () -> MaintenanceService.planDrop(
                new MaintenanceRequest.TablesDrop("PREFIX", "db", "wrong", true), tables));
        assertThrows(WorkerException.class, () -> MaintenanceService.planDrop(
                new MaintenanceRequest.TablesDrop("DB", "sys", "sys", true), tables));
    }

    @Test
    void maxRowsIsCheckedBeforeAnyDeleteSessionIsCreated() throws Exception {
        KuduConnectionManager connection = mock(KuduConnectionManager.class);
        KuduClient client = mock(KuduClient.class);
        KuduTable table = mock(KuduTable.class);
        KuduScanner scanner = scanner(List.of(row(1), row(2)));
        KuduSessionTemplate session = mock(KuduSessionTemplate.class);
        DdlService ddl = mock(DdlService.class);
        when(connection.client()).thenReturn(client);
        when(connection.tableExists("db.t")).thenReturn(true);
        when(connection.table("db.t")).thenReturn(table);
        when(table.getSchema()).thenReturn(schema());
        stubBuilder(client, table, scanner);
        MaintenanceService service = new MaintenanceService(connection, new KuduProperties(), ddl, session);
        JobProgress progress = new JobProgress("job-1", "dispatch-1");

        WorkerException error = assertThrows(WorkerException.class, () -> service.truncate(
                new MaintenanceRequest.Truncate("db.t", "db.t", true, 1), progress));

        assertEquals("VALIDATION_FAILED", error.getCode());
        assertTrue(error.getMessage().contains("max_rows"));
        verify(client, never()).newSession();
        verify(table, never()).newDelete();
        verify(session, never()).apply(anyString(), anyString(), anyList(), anyBoolean(), any());
        verify(scanner).close();
        assertEquals(0, progress.snapshot().processed());
    }

    @Test
    void truncateAggregatesFlushFailuresAndClosesBothScanners() throws Exception {
        KuduConnectionManager connection = mock(KuduConnectionManager.class);
        KuduClient client = mock(KuduClient.class);
        KuduTable table = mock(KuduTable.class);
        KuduScanner preflight = scanner(List.of(row(1)));
        KuduScanner deleting = scanner(List.of(row(1)));
        KuduSessionTemplate session = mock(KuduSessionTemplate.class);
        when(connection.client()).thenReturn(client);
        when(connection.operationTimeoutMs()).thenReturn(30_000);
        when(connection.tableExists("db.t")).thenReturn(true);
        when(connection.table("db.t")).thenReturn(table);
        when(table.getSchema()).thenReturn(schema());
        stubBuilder(client, table, preflight, deleting);
        when(session.apply(eq("db.t"), eq("DELETE"), anyList(), eq(false), any()))
                .thenReturn(new MutationResult("DELETE", 1, 0, 1,
                        List.of(new MutationResult.RowError(0, "(id=1)", "flush failed"))));
        MaintenanceService service = new MaintenanceService(connection, new KuduProperties(),
                mock(DdlService.class), session);

        MaintenanceResult result = service.truncate(
                new MaintenanceRequest.Truncate("db.t", "db.t", true, 10), new JobProgress("job-1", "dispatch-1"));

        assertEquals("TRUNCATE", result.type());
        assertEquals(1, result.requested());
        assertEquals(1, result.processed());
        assertEquals(0, result.deleted());
        assertEquals(1, result.failed());
        assertEquals("db.t", result.errors().get(0).table());
        assertTrue(result.errors().get(0).message().contains("flush failed"));
        verify(preflight).close();
        verify(deleting).close();
    }

    @Test
    void batchDropContinuesAfterOneTableFails() {
        KuduConnectionManager connection = mock(KuduConnectionManager.class);
        DdlService ddl = mock(DdlService.class);
        when(connection.listTables()).thenReturn(List.of("db.t1", "db.t2"));
        doThrow(new IllegalStateException("delete failed")).when(ddl).drop("db.t2", "db.t2");
        MaintenanceService service = new MaintenanceService(connection, new KuduProperties(), ddl,
                mock(KuduSessionTemplate.class));
        JobProgress progress = new JobProgress("job-1", "dispatch-1");

        MaintenanceResult result = service.drop(new MaintenanceRequest.TablesDrop(
                "DB", "db", "db", true), progress);

        assertEquals("DROP_DB", result.type());
        assertEquals(2, result.processed());
        assertEquals(1, result.deleted());
        assertEquals(1, result.failed());
        assertEquals("db.t2", result.errors().get(0).table());
        assertEquals(2, progress.snapshot().processed());
    }

    @Test
    void cancellationStopsBeforeDroppingAnyTable() {
        KuduConnectionManager connection = mock(KuduConnectionManager.class);
        DdlService ddl = mock(DdlService.class);
        when(connection.listTables()).thenReturn(List.of("db.t1"));
        MaintenanceService service = new MaintenanceService(connection, new KuduProperties(), ddl,
                mock(KuduSessionTemplate.class));
        JobProgress progress = new JobProgress("job-1", "dispatch-1");
        progress.requestCancel();

        WorkerException error = assertThrows(WorkerException.class, () -> service.drop(
                new MaintenanceRequest.TablesDrop("DB", "db", "db", true), progress));

        assertEquals("JOB_CANCELED", error.getCode());
        verify(ddl, never()).drop(anyString(), anyString());
    }

    private static Schema schema() {
        return new Schema(List.of(new ColumnSchema.ColumnSchemaBuilder("id", Type.INT32)
                .key(true).nullable(false).build()));
    }

    private static RowResult row(int id) {
        RowResult row = mock(RowResult.class);
        when(row.isNull("id")).thenReturn(false);
        when(row.getInt("id")).thenReturn(id);
        return row;
    }

    private static KuduScanner scanner(List<RowResult> rows) throws Exception {
        KuduScanner scanner = mock(KuduScanner.class);
        RowResultIterator iterator = mock(RowResultIterator.class);
        AtomicInteger hasNext = new AtomicInteger();
        AtomicInteger next = new AtomicInteger();
        when(scanner.hasMoreRows()).thenReturn(true, false);
        when(scanner.nextRows()).thenReturn(iterator);
        when(iterator.iterator()).thenReturn(iterator);
        when(iterator.hasNext()).thenAnswer(invocation -> hasNext.getAndIncrement() < rows.size());
        when(iterator.next()).thenAnswer(invocation -> rows.get(next.getAndIncrement()));
        return scanner;
    }

    private static void stubBuilder(KuduClient client, KuduTable table, KuduScanner... scanners) {
        KuduScanner.KuduScannerBuilder builder = mock(KuduScanner.KuduScannerBuilder.class);
        when(client.newScannerBuilder(table)).thenReturn(builder);
        when(builder.setProjectedColumnNames(anyList())).thenReturn(builder);
        when(builder.cacheBlocks(false)).thenReturn(builder);
        when(builder.batchSizeBytes(any(Integer.class))).thenReturn(builder);
        when(builder.readMode(AsyncKuduScanner.ReadMode.READ_LATEST)).thenReturn(builder);
        when(builder.scanRequestTimeout(anyLong())).thenReturn(builder);
        when(builder.limit(anyLong())).thenReturn(builder);
        if (scanners.length == 1) {
            when(builder.build()).thenReturn(scanners[0]);
        } else {
            when(builder.build()).thenReturn(scanners[0], java.util.Arrays.copyOfRange(scanners, 1, scanners.length));
        }
    }
}
