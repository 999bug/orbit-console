package com.orbit.hadoop.service;

import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.model.ColumnDef;
import com.orbit.hadoop.model.CreateTableRequest;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.client.CreateTableOptions;
import org.apache.kudu.client.KuduClient;
import org.apache.kudu.master.Master;
import org.apache.kudu.client.KuduTable;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.ArgumentCaptor;
import org.mockito.Mock;
import org.mockito.junit.jupiter.MockitoExtension;

import java.lang.reflect.Method;
import java.util.List;
import java.util.Map;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

@ExtendWith(MockitoExtension.class)
class DdlServiceTest {

    @Mock
    private KuduConnectionManager connection;
    @Mock
    private KuduClient client;
    @Mock
    private KuduTable table;
    @Mock
    private Schema schema;
    @Mock
    private ColumnSchema keyColumn;

    private DdlService service;

    @BeforeEach
    void setUp() {
        service = new DdlService(connection);
    }

    @Test
    void allWritesRejectSystemTablesBeforeContactingKudu() {
        assertThrows(WorkerException.class, () -> service.drop("sys.catalog", "sys.catalog"));
        assertThrows(WorkerException.class, () -> service.rename("kudu.table", "db.table"));
        assertThrows(WorkerException.class, () -> service.rename("db.table", "sys.table"));
        assertThrows(WorkerException.class, () -> service.addColumn("sys.table", null));
        assertThrows(WorkerException.class, () -> service.dropColumn("kudu.table", "column"));
        verify(connection, never()).client();
    }

    @Test
    void dropRequiresExactConfirmationBeforeContactingKudu() {
        WorkerException error = assertThrows(WorkerException.class,
                () -> service.drop("db.table", "table"));

        assertEquals("CONFIRM_REQUIRED", error.getCode());
        verify(connection, never()).client();
    }

    @Test
    void primaryKeyColumnCannotBeDropped() {
        when(connection.table("db.table")).thenReturn(table);
        when(table.getSchema()).thenReturn(schema);
        when(schema.getColumn("id")).thenReturn(keyColumn);
        when(keyColumn.isKey()).thenReturn(true);

        WorkerException error = assertThrows(WorkerException.class,
                () -> service.dropColumn("db.table", "id"));

        assertEquals("VALIDATION_FAILED", error.getCode());
        verify(connection, never()).client();
    }

    @Test
    void renameRejectsSameNameBeforeContactingKudu() {
        assertThrows(WorkerException.class, () -> service.rename("db.table", "db.table"));
        verify(connection, never()).client();
    }

    @Test
    void createAppliesOwnerCommentAndExtraConfigs() throws Exception {
        when(connection.client()).thenReturn(client);
        when(client.createTable(anyString(), any(Schema.class), any(CreateTableOptions.class))).thenReturn(table);
        CreateTableRequest request = new CreateTableRequest("db.table", 1, "orbit", "audit table",
                List.of(new ColumnDef("id", "INT32", true, false,
                        null, null, null, null, null, null, null, null)),
                null, null, null, Map.of("custom.config", "enabled"));

        service.create(request);

        ArgumentCaptor<CreateTableOptions> options = ArgumentCaptor.forClass(CreateTableOptions.class);
        verify(client).createTable(anyString(), any(Schema.class), options.capture());
        Method getBuilder = CreateTableOptions.class.getDeclaredMethod("getBuilder");
        getBuilder.setAccessible(true);
        Master.CreateTableRequestPB.Builder builder =
                (Master.CreateTableRequestPB.Builder) getBuilder.invoke(options.getValue());
        assertEquals("orbit", builder.getOwner());
        assertEquals("audit table", builder.getComment());
        assertEquals("enabled", builder.getExtraConfigsOrThrow("custom.config"));
        verify(connection).invalidate("db.table");
    }
}
