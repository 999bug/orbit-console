package com.orbit.hadoop.hive;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.config.DataSourceProperties;
import com.orbit.hadoop.platform.PlatformProfile;
import org.junit.jupiter.api.Test;

import java.sql.Connection;
import java.sql.ResultSet;
import java.sql.ResultSetMetaData;
import java.sql.Statement;
import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.Mockito.doAnswer;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

class HiveServicePartitionsTest {

    private static HiveConfig config() {
        return new HiveConfig("1", "test", PlatformProfile.CDH6, null, "127.0.0.1", 10000,
                false, null, 2181, "hiveserver2", null, null, null, null, List.of(),
                false, null, null, null, null);
    }

    private static HiveService service(Connection connection) {
        HiveConnectionManager manager = mock(HiveConnectionManager.class);
        doAnswer(invocation -> {
            HiveConnectionManager.SqlCall<?> call = invocation.getArgument(0);
            return call.apply(connection);
        }).when(manager).withConnection(any());
        return new HiveService(manager, config(), new DataSourceProperties.Hive());
    }

    private static ResultSet describeResult(boolean partitioned) throws Exception {
        ResultSet resultSet = mock(ResultSet.class);
        ResultSetMetaData meta = mock(ResultSetMetaData.class);
        when(meta.getColumnCount()).thenReturn(3);
        when(resultSet.getMetaData()).thenReturn(meta);
        if (partitioned) {
            when(resultSet.next()).thenReturn(true, true, true, true, true, false);
            when(resultSet.getString(1)).thenReturn("id", "dt", "# Partition Information", "# col_name", "dt");
            when(resultSet.getString(2)).thenReturn("int", "string", "", "", "string");
            when(resultSet.getString(3)).thenReturn("", "", "", "", "");
        } else {
            when(resultSet.next()).thenReturn(true, true, false);
            when(resultSet.getString(1)).thenReturn("id", "name");
            when(resultSet.getString(2)).thenReturn("int", "string");
            when(resultSet.getString(3)).thenReturn("", "");
        }
        return resultSet;
    }

    private static ResultSet singleRowResult(String value) throws Exception {
        ResultSet resultSet = mock(ResultSet.class);
        when(resultSet.next()).thenReturn(true, false);
        when(resultSet.getString(1)).thenReturn(value);
        return resultSet;
    }

    @Test
    void returnsEmptyPartitionsWithoutShowPartitionsForNonPartitionedTable() throws Exception {
        Connection connection = mock(Connection.class);
        Statement statement = mock(Statement.class);
        when(connection.createStatement()).thenReturn(statement);
        when(statement.executeQuery(anyString())).thenAnswer(invocation -> {
            String sql = invocation.getArgument(0);
            if (sql.startsWith("DESCRIBE ")) {
                return describeResult(false);
            }
            if (sql.startsWith("SHOW CREATE TABLE ")) {
                return singleRowResult("CREATE TABLE t (id int, name string)");
            }
            throw new AssertionError("unexpected SQL: " + sql);
        });
        HiveService service = service(connection);
        HiveService.PartitionList result = service.listPartitions(
                new ObjectMapper().readTree("{\"database\":\"default\",\"table\":\"t\"}"));

        assertEquals("default", result.database());
        assertEquals("t", result.table());
        assertTrue(result.partitions().isEmpty());
        assertFalse(result.truncated());
        verify(statement, never()).executeQuery(org.mockito.ArgumentMatchers.startsWith("SHOW PARTITIONS "));
    }

    @Test
    void listsPartitionsForPartitionedTable() throws Exception {
        Connection connection = mock(Connection.class);
        Statement statement = mock(Statement.class);
        when(connection.createStatement()).thenReturn(statement);
        when(statement.executeQuery(anyString())).thenAnswer(invocation -> {
            String sql = invocation.getArgument(0);
            if (sql.startsWith("DESCRIBE ")) {
                return describeResult(true);
            }
            if (sql.startsWith("SHOW CREATE TABLE ")) {
                return singleRowResult("CREATE TABLE t (id int) PARTITIONED BY (dt string)");
            }
            if (sql.startsWith("SHOW PARTITIONS ")) {
                return singleRowResult("dt=2026-01-01");
            }
            throw new AssertionError("unexpected SQL: " + sql);
        });
        HiveService service = service(connection);
        HiveService.PartitionList result = service.listPartitions(
                new ObjectMapper().readTree("{\"database\":\"default\",\"table\":\"t\"}"));

        assertEquals(List.of("dt=2026-01-01"), result.partitions());
        assertFalse(result.truncated());
    }
}
