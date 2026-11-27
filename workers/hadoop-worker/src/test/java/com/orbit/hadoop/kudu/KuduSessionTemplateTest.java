package com.orbit.hadoop.kudu;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.IntNode;
import com.orbit.hadoop.config.KuduProperties;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.model.MutationResult;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.Type;
import org.apache.kudu.client.KuduClient;
import org.apache.kudu.client.KuduSession;
import org.apache.kudu.client.KuduTable;
import org.apache.kudu.client.Delete;
import org.apache.kudu.client.Operation;
import org.apache.kudu.client.OperationResponse;
import org.apache.kudu.client.PartialRow;
import org.apache.kudu.client.RowError;
import org.apache.kudu.client.SessionConfiguration;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.util.List;
import java.util.Map;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.doAnswer;
import static org.mockito.Mockito.doReturn;
import static org.mockito.Mockito.doThrow;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.verifyNoInteractions;
import static org.mockito.Mockito.when;

class KuduSessionTemplateTest {

    private KuduConnectionManager connection;
    private KuduClient client;
    private KuduTable table;
    private KuduSession session;
    private KuduProperties props;
    private KuduSessionTemplate template;

    @BeforeEach
    void setUp() {
        connection = mock(KuduConnectionManager.class);
        client = mock(KuduClient.class);
        table = mock(KuduTable.class);
        session = mock(KuduSession.class);
        props = new KuduProperties();
        template = new KuduSessionTemplate(connection, props);
        Schema schema = new Schema(List.of(new ColumnSchema.ColumnSchemaBuilder("id", Type.INT32)
                .key(true).nullable(false).build()));
        when(connection.table("db.t")).thenReturn(table);
        when(connection.client()).thenReturn(client);
        when(connection.operationTimeoutMs()).thenReturn(30_000);
        when(table.getSchema()).thenReturn(schema);
        when(client.newSession()).thenReturn(session);
    }

    @Test
    void flushExceptionMarksEveryPendingRowFailedAndClosesSession() throws Exception {
        Delete operation = operation();
        when(table.newDelete()).thenReturn(operation);
        when(session.flush()).thenThrow(new IllegalStateException("flush broke"));

        MutationResult result = template.apply("db.t", "DELETE", List.of(row(1), row(2)), false);

        assertEquals(2, result.requested());
        assertEquals(0, result.applied());
        assertEquals(2, result.failed());
        assertEquals(2, result.errors().size());
        verify(session).close();
    }

    @Test
    void missingFlushResponseIsCountedAsFailure() throws Exception {
        Delete first = operation();
        Delete second = operation();
        OperationResponse response = success();
        when(table.newDelete()).thenReturn(first, second);
        when(session.flush()).thenReturn(List.of(response));

        MutationResult result = template.apply("db.t", "DELETE", List.of(row(1), row(2)), false);

        assertEquals(1, result.applied());
        assertEquals(1, result.failed());
        assertEquals(1, result.errors().get(0).rowIndex());
    }

    @Test
    void rowErrorMapsBackToItsOperationWhenResponsesAreReordered() throws Exception {
        Delete first = operation();
        Delete second = operation();
        when(table.newDelete()).thenReturn(first, second);
        OperationResponse errorResponse = mock(OperationResponse.class);
        RowError rowError = mock(RowError.class);
        when(errorResponse.hasRowError()).thenReturn(true);
        when(errorResponse.getRowError()).thenReturn(rowError);
        when(rowError.getOperation()).thenReturn(second);
        when(rowError.toString()).thenReturn("duplicate key");
        OperationResponse response = success();
        when(session.flush()).thenReturn(List.of(errorResponse, response));

        MutationResult result = template.apply("db.t", "DELETE", List.of(row(1), row(2)), false);

        assertEquals(1, result.applied());
        assertEquals(1, result.failed());
        assertEquals(1, result.errors().get(0).rowIndex());
    }

    @Test
    void mutationBufferConfigurationIsCappedAtFiveThousandRows() throws Exception {
        props.getWrite().setBatchSize(50_000);
        Delete operation = operation();
        OperationResponse response = success();
        when(table.newDelete()).thenReturn(operation);
        when(session.flush()).thenReturn(List.of(response));

        template.apply("db.t", "DELETE", List.of(row(1)), false);

        verify(session).setFlushMode(SessionConfiguration.FlushMode.MANUAL_FLUSH);
        verify(session).setMutationBufferSpace(5000);
    }

    @Test
    void sessionConfigurationFailureStillClosesSession() throws Exception {
        doThrow(new IllegalStateException("buffer configuration failed"))
                .when(session).setMutationBufferSpace(org.mockito.ArgumentMatchers.anyInt());

        assertThrows(IllegalStateException.class,
                () -> template.apply("db.t", "DELETE", List.of(row(1)), false));

        verify(session).close();
    }

    @Test
    void cancellationBeforeFirstRowDoesNotOpenSession() {
        JobProgress progress = new JobProgress("job-1", "dispatch-1");
        progress.requestCancel();

        WorkerException error = assertThrows(WorkerException.class,
                () -> template.apply("db.t", "DELETE", List.of(row(1)), false, progress));

        assertEquals("JOB_CANCELED", error.getCode());
        verifyNoInteractions(client, table, session);
    }

    @Test
    void cancellationFlushesAcceptedBatchAndAlwaysClosesSession() throws Exception {
        JobProgress progress = new JobProgress("job-1", "dispatch-1");
        Delete first = operation();
        Delete second = operation();
        OperationResponse response = success();
        when(table.newDelete()).thenReturn(first, second);
        when(session.flush()).thenReturn(List.of(response));
        doAnswer(invocation -> {
            progress.requestCancel();
            return null;
        }).when(session).apply(any(Operation.class));

        WorkerException error = assertThrows(WorkerException.class,
                () -> template.apply("db.t", "DELETE", List.of(row(1), row(2)), false, progress));

        assertEquals("JOB_CANCELED", error.getCode());
        verify(session).apply(any(Operation.class));
        verify(session).flush();
        verify(session).close();
    }

    private Delete operation() {
        Delete operation = mock(Delete.class);
        doReturn(mock(PartialRow.class)).when(operation).getRow();
        return operation;
    }

    private OperationResponse success() {
        OperationResponse response = mock(OperationResponse.class);
        doReturn(false).when(response).hasRowError();
        return response;
    }

    private static Map<String, JsonNode> row(int id) {
        return Map.of("id", IntNode.valueOf(id));
    }
}
