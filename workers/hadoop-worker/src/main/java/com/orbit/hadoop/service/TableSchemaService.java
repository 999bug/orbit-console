package com.orbit.hadoop.service;

import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.kudu.PartitionHelper;
import com.orbit.hadoop.kudu.SchemaMapper;
import com.orbit.hadoop.kudu.TableNameUtil;
import com.orbit.hadoop.model.ColumnDef;
import com.orbit.hadoop.model.PartitionDef;
import com.orbit.hadoop.model.TableDetail;
import com.orbit.hadoop.model.TableStats;
import com.orbit.hadoop.service.MasterPageParser.TableStatsRow;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.client.KuduTable;

import java.util.List;

/**
 * 表结构：列、主键、副本数、分区、统计。
 */
public class TableSchemaService {

    private final KuduConnectionManager connection;
    private final TableCatalogService catalog;

    public TableSchemaService(KuduConnectionManager connection, TableCatalogService catalog) {
        this.connection = connection;
        this.catalog = catalog;
    }

    public TableDetail detail(String name) {
        KuduTable table = connection.table(name);
        Schema schema = table.getSchema();
        List<ColumnDef> columns = schema.getColumns().stream().map(SchemaMapper::toDef).toList();
        List<String> primaryKey = schema.getPrimaryKeyColumns().stream().map(ColumnSchema::getName).toList();
        PartitionDef partition = PartitionHelper.capture(table, connection.operationTimeoutMs());
        return new TableDetail(
                name,
                TableNameUtil.shortNameOf(name),
                TableNameUtil.dbOf(name),
                TableNameUtil.isImpalaManaged(name),
                TableNameUtil.isSystemTable(name),
                tableId(table),
                table.getNumReplicas(),
                table.getOwner(),
                table.getComment(),
                primaryKey,
                columns,
                partition,
                stats(name));
    }

    private TableStats stats(String name) {
        TableStatsRow row = catalog.statsOf(name);
        if (row != null && (row.liveRowCount() != null || row.onDiskSize() != null)) {
            return new TableStats(row.liveRowCount(), row.onDiskSize(), "MASTER_METRICS");
        }
        return null;
    }

    private static String tableId(KuduTable table) {
        try {
            return table.getTableId();
        } catch (Exception e) {
            return null;
        }
    }
}
