package com.orbit.hadoop.job;

import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

class DropConflictPlannerTest {

    @Test
    void prefixDropConflictsWithRunningTableJob() {
        List<String> running = List.of(JobResourceKeys.table("db.t1"));

        String conflict = DropConflictPlanner.forPrefix(running, "db.", List.of("db.t1", "db.t2"));

        assertNotNull(conflict);
        assertTrue(conflict.contains("db.t1"));
        assertNull(DropConflictPlanner.forPrefix(running, "other.", List.of("other.x")));
        assertNull(DropConflictPlanner.forPrefix(List.of(), "db.", List.of("db.t1")));
    }

    @Test
    void prefixDropConflictsWithRunningDbJob() {
        List<String> running = List.of(JobResourceKeys.db("db"));

        assertNotNull(DropConflictPlanner.forPrefix(running, "db.tmp", List.of("db.tmp")));
        assertNull(DropConflictPlanner.forPrefix(running, "other.", List.of("other.x")));
    }

    @Test
    void prefixDropConflictsWithRunningSuffixJob() {
        List<String> running = List.of(JobResourceKeys.suffix("_bak"));

        assertNotNull(DropConflictPlanner.forPrefix(running, "db.", List.of("db.t1_bak")));
        assertNull(DropConflictPlanner.forPrefix(running, "db.", List.of("db.t1_tmp")));
    }

    @Test
    void dbDropConflictsWithRunningPrefixJob() {
        List<String> running = List.of(JobResourceKeys.prefix("db."));

        assertNotNull(DropConflictPlanner.forDb(running, "db", List.of("db.t1")));
        assertNull(DropConflictPlanner.forDb(running, "other", List.of("other.t1")));
    }

    @Test
    void dbDropConflictsWithRunningSuffixJob() {
        List<String> running = List.of(JobResourceKeys.suffix("_bak"));

        assertNotNull(DropConflictPlanner.forDb(running, "db", List.of("db.t1_bak")));
        assertNull(DropConflictPlanner.forDb(running, "db", List.of("db.t1_tmp")));
    }

    @Test
    void prefixDropsOnSamePrefixConflict() {
        List<String> running = List.of(JobResourceKeys.prefix("db.tmp"));

        assertNotNull(DropConflictPlanner.forPrefix(running, "db.", List.of("db.tmp_a")));
    }

    @Test
    void suffixDropConflictsWithRunningTableJob() {
        List<String> running = List.of(JobResourceKeys.table("db.t1_bak"));

        String conflict = DropConflictPlanner.forSuffix(running, "_bak", List.of("db.t1_bak", "db.t2_bak"));

        assertNotNull(conflict);
        assertTrue(conflict.contains("db.t1_bak"));
        assertNull(DropConflictPlanner.forSuffix(running, "_tmp", List.of("db.t3_tmp")));
        assertNull(DropConflictPlanner.forSuffix(List.of(), "_bak", List.of("db.t1_bak")));
    }

    @Test
    void suffixDropConflictsWithRunningDbJob() {
        List<String> running = List.of(JobResourceKeys.db("db"));

        assertNotNull(DropConflictPlanner.forSuffix(running, "_bak", List.of("db.t1_bak")));
        assertNull(DropConflictPlanner.forSuffix(running, "_bak", List.of("other.t1_bak")));
    }

    @Test
    void suffixDropConflictsWithRunningPrefixJob() {
        List<String> running = List.of(JobResourceKeys.prefix("db."));

        assertNotNull(DropConflictPlanner.forSuffix(running, "_bak", List.of("db.t1_bak")));
        assertNull(DropConflictPlanner.forSuffix(running, "_bak", List.of("other.t1_bak")));
    }

    @Test
    void suffixDropsConflictWhenSuffixesOverlap() {
        List<String> running = List.of(JobResourceKeys.suffix("_bak"));

        assertNotNull(DropConflictPlanner.forSuffix(running, "t1_bak", List.of("db.t1_bak")));
        assertNull(DropConflictPlanner.forSuffix(running, "_tmp", List.of("db.t1_tmp")));
    }

    @Test
    void sameDatabaseDropConflicts() {
        assertNotNull(DropConflictPlanner.forDb(List.of(JobResourceKeys.db("db")), "DB",
                List.of("db.t1")));
    }

    @Test
    void nullRunningKeysAreTreatedAsEmpty() {
        assertNull(DropConflictPlanner.forPrefix(null, "db.", List.of("db.t1")));
        assertNull(DropConflictPlanner.forSuffix(null, "_bak", List.of("db.t1_bak")));
        assertNull(DropConflictPlanner.forDb(null, "db", List.of("db.t1")));
    }
}
