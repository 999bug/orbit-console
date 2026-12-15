package com.orbit.hadoop.service;

import com.orbit.hadoop.model.TestActionSpec;
import com.orbit.hadoop.model.WorkerException;
import org.junit.jupiter.api.Test;

import java.util.ArrayList;
import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

class TestActionRulesTest {

    @Test
    void normalizesDefaultsAndRejectsEmptyActions() {
        TestActionSpec spec = TestActionRules.normalize(null);
        assertEquals(5, spec.deleteCount());
        assertEquals(5, spec.addCount());
        assertEquals("STRING", spec.columnType());
        assertEquals("REPLACE", spec.columnMode());
        assertEquals(0, spec.enabledActions());
        assertThrows(WorkerException.class, () -> TestActionRules.validate(spec));
    }

    @Test
    void validatesCountsTypesAndModes() {
        assertThrows(WorkerException.class, () -> TestActionRules.validate(
                new TestActionSpec(true, 0, false, 5, false, null, null)));
        assertThrows(WorkerException.class, () -> TestActionRules.validate(
                new TestActionSpec(false, 5, true, 101, false, null, null)));
        assertThrows(WorkerException.class, () -> TestActionRules.validate(
                new TestActionSpec(false, 5, false, 5, true, "BINARY", "REPLACE")));
        assertThrows(WorkerException.class, () -> TestActionRules.validate(
                new TestActionSpec(false, 5, false, 5, true, "STRING", "ALWAYS")));
        TestActionRules.validate(new TestActionSpec(true, 1, true, 100, true, "bool", "once"));
    }

    @Test
    void normalizesAndValidatesAutoCreateTableAction() {
        TestActionSpec spec = TestActionRules.normalize(new TestActionSpec(
                false, null, false, null, false, null, null,
                true, null, null, null, null));
        assertEquals(1, spec.enabledActions());
        assertEquals(0, spec.enabledTableActions());
        assertEquals(1, spec.createTableCount());
        assertEquals(5, spec.createTableRows());
        TestActionRules.validate(spec);
        assertThrows(WorkerException.class, () -> TestActionRules.validate(new TestActionSpec(
                false, null, false, null, false, null, null,
                true, null, null, 21, null)));
        assertThrows(WorkerException.class, () -> TestActionRules.validate(new TestActionSpec(
                false, null, false, null, false, null, null,
                true, null, null, 1, 101)));
        assertThrows(WorkerException.class, () -> TestActionRules.validate(new TestActionSpec(
                false, null, false, null, false, null, null,
                true, "bad db", null, 1, 5)));
    }

    @Test
    void deduplicatesTablesAndRejectsSystemTables() {
        assertEquals(List.of("db.t1", "db.t2"), TestActionRules.normalizeTables(
                List.of("db.t1", " db.t1 ", "db.t2")));
        assertThrows(WorkerException.class,
                () -> TestActionRules.normalizeTables(List.of("impala::sys.tables")));
        assertThrows(WorkerException.class, () -> TestActionRules.normalizeTables(List.of()));
    }

    @Test
    void capsDistinctTablesAtFifty() {
        List<String> tables = new ArrayList<>();
        for (int index = 0; index <= TestActionRules.MAX_TABLES; index++) {
            tables.add("db.t" + index);
        }
        WorkerException error = assertThrows(WorkerException.class,
                () -> TestActionRules.normalizeTables(tables));
        assertEquals("VALIDATION_FAILED", error.getCode());
    }
}
