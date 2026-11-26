package com.orbit.hadoop.service;

import com.orbit.hadoop.kudu.SchemaMapper;
import com.orbit.hadoop.kudu.TableNameUtil;
import com.orbit.hadoop.model.ColumnDef;
import com.orbit.hadoop.model.CreateTableRequest;
import com.orbit.hadoop.model.PartitionDef;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.ColumnSchema;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;

/**
 * 建表、加列及破坏性 DDL 的前置校验。
 */
public final class DdlValidator {

    private DdlValidator() {
    }

    public static void validateTableName(String name) {
        if (name == null || name.isBlank()) {
            throw WorkerException.badRequest("table name must not be blank");
        }
        if (name.length() > 256) {
            throw WorkerException.badRequest("table name must not exceed 256 characters");
        }
        if (name.chars().anyMatch(Character::isISOControl)) {
            throw WorkerException.badRequest("table name must not contain control characters");
        }
        if (name.startsWith(".") || name.endsWith(".")) {
            throw WorkerException.badRequest("table name must not start or end with a dot");
        }
        if (TableNameUtil.isSystemTable(name)) {
            throw WorkerException.badRequest("system tables are read-only: " + name);
        }
    }

    public static void validateCreate(CreateTableRequest request) {
        if (request == null) {
            throw WorkerException.badRequest("create-table request must not be null");
        }
        validateTableName(request.name());

        int replicas = request.numReplicas() == null ? 1 : request.numReplicas();
        if (replicas < 1 || replicas > 7 || replicas % 2 == 0) {
            throw WorkerException.badRequest("replica count must be one of 1/3/5/7");
        }

        List<ColumnDef> columns = request.columns();
        if (columns == null || columns.isEmpty()) {
            throw WorkerException.badRequest("at least one column is required");
        }
        Set<String> seen = new HashSet<>();
        List<String> primaryKey = new ArrayList<>();
        boolean keyPhase = true;
        for (ColumnDef def : columns) {
            if (def == null || def.name() == null || def.name().isBlank()) {
                throw WorkerException.badRequest("column name must not be blank");
            }
            String name = def.name().trim();
            if (!seen.add(name)) {
                throw WorkerException.badRequest("duplicate column: " + name);
            }
            if (def.key()) {
                if (!keyPhase) {
                    throw WorkerException.badRequest("primary key columns must be contiguous and first: " + name);
                }
                primaryKey.add(name);
            } else {
                keyPhase = false;
            }
            SchemaMapper.toSchema(def);
        }
        if (primaryKey.isEmpty()) {
            throw WorkerException.badRequest("at least one primary key column is required");
        }
        validatePartition(request, primaryKey);
    }

    private static void validatePartition(CreateTableRequest request, List<String> primaryKey) {
        Set<String> hashColumns = new LinkedHashSet<>();
        if (request.hashPartitions() != null) {
            for (PartitionDef.HashPartition hash : request.hashPartitions()) {
                if (hash == null || hash.columns() == null || hash.columns().isEmpty()) {
                    continue;
                }
                if (hash.buckets() < 1) {
                    throw WorkerException.badRequest("hash partition buckets must be at least 1");
                }
                for (String column : hash.columns()) {
                    if (!primaryKey.contains(column)) {
                        throw WorkerException.badRequest("hash partition column is not a primary key: " + column);
                    }
                    if (!hashColumns.add(column)) {
                        throw WorkerException.badRequest("duplicate hash partition column: " + column);
                    }
                }
            }
        }

        List<String> rangeColumns = request.rangePartitionColumns();
        if (rangeColumns != null && !rangeColumns.isEmpty()) {
            for (int index = 0; index < rangeColumns.size(); index++) {
                if (index >= primaryKey.size() || !primaryKey.get(index).equals(rangeColumns.get(index))) {
                    throw WorkerException.badRequest("range partition columns must be a primary key prefix");
                }
            }
            for (String column : rangeColumns) {
                if (hashColumns.contains(column)) {
                    throw WorkerException.badRequest("range partition column cannot also be hashed: " + column);
                }
            }
        } else if (request.rangePartitions() != null && !request.rangePartitions().isEmpty()) {
            throw WorkerException.badRequest("range partition columns are required when bounds are provided");
        }
    }

    public static void validateAddColumn(List<String> existingNames, ColumnDef def) {
        if (def == null) {
            throw WorkerException.badRequest("column definition must not be null");
        }
        String name = def.name() == null ? "" : def.name().trim();
        if (name.isEmpty()) {
            throw WorkerException.badRequest("column name must not be blank");
        }
        if (existingNames != null && existingNames.contains(name)) {
            throw WorkerException.badRequest("column already exists: " + name);
        }
        if (!def.nullable() && (def.defaultValue() == null || def.defaultValue().isBlank())) {
            throw WorkerException.badRequest("a non-nullable column requires a default value");
        }
        ColumnSchema schema = SchemaMapper.toSchema(new ColumnDef(name, def.type(), false, def.nullable(),
                def.precision(), def.scale(), def.length(), def.encoding(), def.compression(),
                def.blockSizeBytes(), def.defaultValue(), def.comment()));
        if (schema.getType() == null) {
            throw WorkerException.badRequest("column type must not be null");
        }
    }
}
