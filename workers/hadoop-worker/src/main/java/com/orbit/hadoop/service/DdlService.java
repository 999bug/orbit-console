package com.orbit.hadoop.service;

import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.kudu.KuduErrors;
import com.orbit.hadoop.kudu.PartitionHelper;
import com.orbit.hadoop.kudu.SchemaMapper;
import com.orbit.hadoop.model.ColumnDef;
import com.orbit.hadoop.model.CreateTableRequest;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.client.AlterTableOptions;
import org.apache.kudu.client.CreateTableOptions;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.util.List;

/**
 * 表级 DDL。所有写操作拒绝系统表，修改成功后失效表缓存。
 */
public class DdlService {

    private static final Logger log = LoggerFactory.getLogger(DdlService.class);

    private final KuduConnectionManager connection;

    public DdlService(KuduConnectionManager connection) {
        this.connection = connection;
    }

    public void create(CreateTableRequest request) {
        DdlValidator.validateCreate(request);
        String name = request.name().trim();
        if (connection.tableExists(name)) {
            throw WorkerException.conflict("TABLE_EXISTS", "table already exists: " + name);
        }

        List<ColumnSchema> columns = request.columns().stream().map(SchemaMapper::toSchema).toList();
        Schema schema = new Schema(columns);
        CreateTableOptions options = new CreateTableOptions();
        options.setNumReplicas(request.numReplicas() == null ? 1 : request.numReplicas());
        if (request.owner() != null && !request.owner().isBlank()) {
            options.setOwner(request.owner().trim());
        }
        if (request.comment() != null && !request.comment().isBlank()) {
            options.setComment(request.comment().trim());
        }
        if (request.extraConfigs() != null && !request.extraConfigs().isEmpty()) {
            options.setExtraConfigs(request.extraConfigs());
        }
        options.setWait(true);
        PartitionHelper.apply(options, request.hashPartitions(), request.rangePartitionColumns(),
                request.rangePartitions(), schema);
        try {
            connection.client().createTable(name, schema, options);
        } catch (Exception e) {
            throw KuduErrors.translate(e, "create table " + name);
        }
        connection.invalidate(name);
        log.info("table created: {}", name);
    }

    public void drop(String name, String confirm) {
        String normalized = requireWritableTable(name);
        requireConfirm(normalized, confirm);
        if (!connection.tableExists(normalized)) {
            throw WorkerException.notFound("table does not exist: " + normalized);
        }
        try {
            connection.client().deleteTable(normalized);
        } catch (Exception e) {
            throw KuduErrors.translate(e, "drop table " + normalized);
        }
        connection.invalidate(normalized);
        log.info("table dropped: {}", normalized);
    }

    public void rename(String name, String newName) {
        String normalized = requireWritableTable(name);
        DdlValidator.validateTableName(newName);
        String normalizedNewName = newName.trim();
        if (normalized.equals(normalizedNewName)) {
            throw WorkerException.badRequest("new table name must differ from the current name");
        }
        if (!connection.tableExists(normalized)) {
            throw WorkerException.notFound("table does not exist: " + normalized);
        }
        try {
            connection.client().alterTable(normalized,
                    new AlterTableOptions().renameTable(normalizedNewName).setWait(true));
        } catch (Exception e) {
            throw KuduErrors.translate(e, "rename table " + normalized);
        }
        connection.invalidate(normalized);
        connection.invalidate(normalizedNewName);
        log.info("table renamed: {} -> {}", normalized, normalizedNewName);
    }

    public void addColumn(String name, ColumnDef def) {
        String normalized = requireWritableTable(name);
        List<String> existing = connection.table(normalized).getSchema().getColumns().stream()
                .map(ColumnSchema::getName).toList();
        DdlValidator.validateAddColumn(existing, def);
        ColumnSchema column = SchemaMapper.toSchema(new ColumnDef(def.name().trim(), def.type(), false,
                def.nullable(), def.precision(), def.scale(), def.length(), def.encoding(), def.compression(),
                def.blockSizeBytes(), def.defaultValue(), def.comment()));
        try {
            connection.client().alterTable(normalized, new AlterTableOptions().addColumn(column).setWait(true));
        } catch (Exception e) {
            throw KuduErrors.translate(e, "add column to table " + normalized);
        }
        connection.invalidate(normalized);
        log.info("column added: {}.{}", normalized, def.name());
    }

    public void dropColumn(String name, String columnName) {
        String normalized = requireWritableTable(name);
        if (columnName == null || columnName.isBlank()) {
            throw WorkerException.badRequest("column name must not be blank");
        }
        Schema schema = connection.table(normalized).getSchema();
        ColumnSchema column = schema.getColumn(columnName);
        if (column == null) {
            throw WorkerException.notFound("column does not exist: " + columnName);
        }
        if (column.isKey()) {
            throw WorkerException.badRequest("primary key columns cannot be dropped");
        }
        if (schema.getColumnCount() <= 1) {
            throw WorkerException.badRequest("the last column cannot be dropped");
        }
        try {
            connection.client().alterTable(normalized, new AlterTableOptions().dropColumn(columnName).setWait(true));
        } catch (Exception e) {
            throw KuduErrors.translate(e, "drop column from table " + normalized);
        }
        connection.invalidate(normalized);
        log.info("column dropped: {}.{}", normalized, columnName);
    }

    private static String requireWritableTable(String name) {
        DdlValidator.validateTableName(name);
        return name.trim();
    }

    private static void requireConfirm(String name, String confirm) {
        if (!name.equals(confirm)) {
            throw WorkerException.conflict("CONFIRM_REQUIRED",
                    "destructive operation requires confirm to equal the full table name");
        }
    }
}
