package com.orbit.hadoop.service;

import com.orbit.hadoop.model.ColumnDef;
import com.orbit.hadoop.model.CreateTableRequest;
import com.orbit.hadoop.model.PartitionDef;
import com.orbit.hadoop.model.WorkerException;
import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertDoesNotThrow;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

class DdlValidatorTest {

    private static ColumnDef key(String name) {
        return new ColumnDef(name, "INT32", true, false, null, null, null, null, null, null, null, null);
    }

    private static ColumnDef plain(String name) {
        return new ColumnDef(name, "STRING", false, true, null, null, null, null, null, null, null, null);
    }

    private static CreateTableRequest request(List<ColumnDef> columns,
                                              List<PartitionDef.HashPartition> hashes,
                                              List<String> rangeColumns) {
        return new CreateTableRequest("demo.t1", 1, null, null, columns, hashes, rangeColumns, List.of(), null);
    }

    @Test
    void acceptsSimpleTable() {
        assertDoesNotThrow(() -> DdlValidator.validateCreate(
                request(List.of(key("id"), plain("name")), List.of(), List.of())));
    }

    @Test
    void rejectsMissingPrimaryKey() {
        WorkerException e = assertThrows(WorkerException.class, () -> DdlValidator.validateCreate(
                request(List.of(plain("name")), List.of(), List.of())));
        assertEquals("VALIDATION_FAILED", e.getCode());
    }

    @Test
    void rejectsNonContiguousPrimaryKey() {
        WorkerException e = assertThrows(WorkerException.class, () -> DdlValidator.validateCreate(
                request(List.of(key("a"), plain("b"), key("c")), List.of(), List.of())));
        assertEquals("VALIDATION_FAILED", e.getCode());
    }

    @Test
    void rejectsHashColumnOutsidePrimaryKey() {
        WorkerException e = assertThrows(WorkerException.class, () -> DdlValidator.validateCreate(
                request(List.of(key("id"), plain("name")),
                        List.of(new PartitionDef.HashPartition(List.of("name"), 4, 0)), List.of())));
        assertEquals("VALIDATION_FAILED", e.getCode());
    }

    @Test
    void rangeColumnsMustBePrimaryKeyPrefix() {
        WorkerException e = assertThrows(WorkerException.class, () -> DdlValidator.validateCreate(
                request(List.of(key("a"), key("b"), plain("c")), List.of(), List.of("b"))));
        assertEquals("VALIDATION_FAILED", e.getCode());
        assertDoesNotThrow(() -> DdlValidator.validateCreate(
                request(List.of(key("a"), key("b"), plain("c")), List.of(), List.of("a", "b"))));
    }

    @Test
    void rejectsSystemTableName() {
        assertThrows(WorkerException.class, () -> DdlValidator.validateTableName("sys.catalog"));
    }

    @Test
    void rejectsEvenReplicaCount() {
        CreateTableRequest req = new CreateTableRequest("demo.t1", 4, null, null,
                List.of(key("id")), List.of(), List.of(), List.of(), null);
        assertThrows(WorkerException.class, () -> DdlValidator.validateCreate(req));
    }
}
