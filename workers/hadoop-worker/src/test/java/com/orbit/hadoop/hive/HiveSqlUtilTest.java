package com.orbit.hadoop.hive;

import com.orbit.hadoop.model.WorkerException;
import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class HiveSqlUtilTest {

    @Test
    void validatesAndQuotesIdentifiers() {
        assertEquals("demo_db", HiveSqlUtil.requireIdentifier(" demo_db ", "database"));
        assertEquals("`demo_db`", HiveSqlUtil.quoteIdentifier("demo_db", "database"));
        for (String bad : new String[]{"", "1abc", "db-name", "db;drop", "db name", "db`"}) {
            assertThrows(WorkerException.class, () -> HiveSqlUtil.requireIdentifier(bad, "database"));
        }
    }

    @Test
    void escapesStringLiterals() {
        assertEquals("'a\\'b\\\\c'", HiveSqlUtil.quoteLiteral("a'b\\c"));
        assertEquals("NULL", HiveSqlUtil.quoteLiteral(null));
    }

    @Test
    void validatesColumnTypesRecursively() {
        assertEquals("string", HiveSqlUtil.normalizeType("STRING"));
        assertEquals("varchar(32)", HiveSqlUtil.normalizeType("varchar(32)"));
        assertEquals("decimal(10,2)", HiveSqlUtil.normalizeType("decimal(10, 2)"));
        assertEquals("array<bigint>", HiveSqlUtil.normalizeType("array<bigint>"));
        assertEquals("map<string,struct<a:int,b:string>>",
                HiveSqlUtil.normalizeType("MAP<STRING, STRUCT<a:INT, b:STRING>>"));
        for (String bad : new String[]{"", "string; drop table x", "varchar(-1)", "unknown_type", "struct<1a:int>"}) {
            assertThrows(WorkerException.class, () -> HiveSqlUtil.normalizeType(bad));
        }
    }

    @Test
    void allowsReadOnlyStatements() {
        assertEquals("SELECT * FROM db.tbl LIMIT 10", HiveSqlUtil.guardReadOnly("SELECT * FROM db.tbl LIMIT 10;"));
        assertEquals("WITH x AS (SELECT 1) SELECT * FROM x", HiveSqlUtil.guardReadOnly("WITH x AS (SELECT 1) SELECT * FROM x"));
        assertEquals("show tables", HiveSqlUtil.guardReadOnly("show tables"));
        assertEquals("describe db.tbl", HiveSqlUtil.guardReadOnly("describe db.tbl"));
        assertEquals("explain select 1", HiveSqlUtil.guardReadOnly("explain select 1"));
        assertEquals("SELECT 'delete; drop' AS txt FROM t",
                HiveSqlUtil.guardReadOnly("SELECT 'delete; drop' AS txt FROM t"));
    }

    @Test
    void rejectsWriteStatementSessionChangesCommentsAndMultipleStatements() {
        String[] blocked = new String[]{
                "DROP TABLE db.t", "INSERT INTO t VALUES (1)", "UPDATE t SET a=1", "DELETE FROM t",
                "ALTER TABLE t ADD COLUMNS (a int)", "CREATE TABLE t (a int)", "TRUNCATE TABLE t",
                "SET hive.exec.dynamic.partition.mode=nonstrict", "USE db", "MSCK REPAIR TABLE t",
                "SELECT 1; DROP TABLE t", "SELECT 1 -- comment", "SELECT /* x */ 1", "SELECT 1; SELECT 2",
                "SELECT 1 INTO OUTFILE '/tmp/x'", "SELECT 1\u0000"
        };
        for (String sql : blocked) {
            assertThrows(WorkerException.class, () -> HiveSqlUtil.guardReadOnly(sql), "should reject: " + sql);
        }
    }

    @Test
    void normalizesCdh6StructFieldNames() {
        String normalized = HiveSqlUtil.normalizeCdh6Structs(
                "CREATE TABLE t (`id` int, `info` struct<name:string,sub:struct<k:int,l:array<string>>>, `x` string)");
        assertTrue(normalized.contains("struct<`name`:string,`sub`:struct<`k`:int,`l`:array<string>>"), normalized);
        String unchanged = "CREATE TABLE t (a int)";
        assertEquals(unchanged, HiveSqlUtil.normalizeCdh6Structs(unchanged));
    }
}
