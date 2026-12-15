package com.orbit.hadoop.service;

import com.fasterxml.jackson.databind.JsonNode;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.kudu.KuduSessionTemplate;
import com.orbit.hadoop.model.AutoCreateTableRequest;
import com.orbit.hadoop.model.AutoCreateTableResult;
import com.orbit.hadoop.model.ColumnDef;
import com.orbit.hadoop.model.CreateTableRequest;
import com.orbit.hadoop.model.MutationResult;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.Type;
import org.apache.kudu.client.KuduTable;
import org.junit.jupiter.api.Test;
import org.mockito.ArgumentCaptor;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyBoolean;
import static org.mockito.ArgumentMatchers.anyList;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.times;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

class AutoTableServiceTest {

    @Test
    void createsAutoTableWithDefaultsAndFillsTestRows() {
        KuduConnectionManager connection = mock(KuduConnectionManager.class);
        DdlService ddl = mock(DdlService.class);
        KuduSessionTemplate session = mock(KuduSessionTemplate.class);
        KuduTable table = mock(KuduTable.class);
        when(connection.table(anyString())).thenReturn(table);
        when(table.getSchema()).thenReturn(autoSchema());
        stubInsert(session);

        AutoTableService service = new AutoTableService(connection, ddl, session);
        AutoCreateTableResult result = service.create(new AutoCreateTableRequest(null, null, null, null, null),
                new JobProgress("job-1", "dispatch-1"));

        assertEquals(1, result.requested());
        assertEquals(1, result.created());
        assertEquals(5, result.inserted());
        assertEquals(0, result.failed());
        ArgumentCaptor<CreateTableRequest> captor = ArgumentCaptor.forClass(CreateTableRequest.class);
        verify(ddl).create(captor.capture());
        CreateTableRequest request = captor.getValue();
        assertTrue(request.name().startsWith("default.orbit_auto_"), request.name());
        assertEquals(1, request.numReplicas());
        assertEquals(List.of("id", "name", "value", "payload", "created_at"),
                request.columns().stream().map(ColumnDef::name).toList());
        assertTrue(request.columns().get(0).key());
        verify(session).apply(eq(request.name()), eq("INSERT"), anyList(), eq(true), any());
    }

    @Test
    void honorsExplicitCountRowsPrefixReplicasAndDatabase() {
        KuduConnectionManager connection = mock(KuduConnectionManager.class);
        DdlService ddl = mock(DdlService.class);
        KuduSessionTemplate session = mock(KuduSessionTemplate.class);
        KuduTable table = mock(KuduTable.class);
        when(connection.table(anyString())).thenReturn(table);
        when(table.getSchema()).thenReturn(autoSchema());
        stubInsert(session);

        AutoTableService service = new AutoTableService(connection, ddl, session);
        AutoCreateTableResult result = service.create(
                new AutoCreateTableRequest("testdb", "batch_", 2, 3, 3),
                new JobProgress("job-1", "dispatch-1"));

        assertEquals(2, result.requested());
        assertEquals(2, result.created());
        assertEquals(6, result.inserted());
        assertEquals(0, result.failed());
        ArgumentCaptor<CreateTableRequest> captor = ArgumentCaptor.forClass(CreateTableRequest.class);
        verify(ddl, times(2)).create(captor.capture());
        for (CreateTableRequest request : captor.getAllValues()) {
            assertTrue(request.name().startsWith("testdb.batch_"), request.name());
            assertEquals(3, request.numReplicas());
        }
        verify(session, times(2)).apply(anyString(), eq("INSERT"), anyList(), eq(true), any());
    }

    @Test
    void rejectsOutOfRangeAutoSettings() {
        AutoTableService service = new AutoTableService(mock(KuduConnectionManager.class), mock(DdlService.class),
                mock(KuduSessionTemplate.class));
        assertThrows(WorkerException.class, () -> service.create(
                new AutoCreateTableRequest(null, null, 0, null, null), new JobProgress("job", "dispatch")));
        assertThrows(WorkerException.class, () -> service.create(
                new AutoCreateTableRequest("bad db", null, null, null, null), new JobProgress("job", "dispatch")));
        assertThrows(WorkerException.class, () -> service.create(
                new AutoCreateTableRequest(null, "bad.prefix", null, null, null), new JobProgress("job", "dispatch")));
        assertThrows(WorkerException.class, () -> service.create(
                new AutoCreateTableRequest(null, null, null, 101, null), new JobProgress("job", "dispatch")));
    }

    private static void stubInsert(KuduSessionTemplate session) {
        when(session.apply(anyString(), eq("INSERT"), anyList(), anyBoolean(), any()))
                .thenAnswer(invocation -> {
                    List<?> rows = invocation.getArgument(2);
                    return new MutationResult("INSERT", rows.size(), rows.size(), 0, List.of());
                });
    }

    private static Schema autoSchema() {
        return new Schema(List.of(
                new ColumnSchema.ColumnSchemaBuilder("id", Type.INT32).key(true).nullable(false).build(),
                new ColumnSchema.ColumnSchemaBuilder("name", Type.STRING).key(false).nullable(true).build(),
                new ColumnSchema.ColumnSchemaBuilder("value", Type.INT64).key(false).nullable(true).build(),
                new ColumnSchema.ColumnSchemaBuilder("payload", Type.STRING).key(false).nullable(true).build(),
                new ColumnSchema.ColumnSchemaBuilder("created_at", Type.UNIXTIME_MICROS).key(false).nullable(true).build()));
    }
}
