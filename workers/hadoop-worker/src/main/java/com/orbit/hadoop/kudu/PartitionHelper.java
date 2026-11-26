package com.orbit.hadoop.kudu;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.orbit.hadoop.model.PartitionDef;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.client.CreateTableOptions;
import org.apache.kudu.client.KuduTable;
import org.apache.kudu.client.PartialRow;
import org.apache.kudu.client.Partition;
import org.apache.kudu.client.PartitionSchema;
import org.apache.kudu.client.RangePartitionBound;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * 捕获已有表分区，并将作业请求中的分区定义应用到建表选项。
 */
public final class PartitionHelper {

    private static final Logger log = LoggerFactory.getLogger(PartitionHelper.class);
    private static final JsonNodeFactory JSON = JsonNodeFactory.instance;

    private PartitionHelper() {
    }

    public static PartitionDef capture(KuduTable table, long timeoutMs) {
        Schema schema = table.getSchema();
        PartitionSchema partitionSchema = table.getPartitionSchema();
        List<String> rangeColumns = new ArrayList<>();
        for (Integer columnIndex : partitionSchema.getRangeSchema().getColumnIds()) {
            if (columnIndex != null && columnIndex >= 0 && columnIndex < schema.getColumnCount()) {
                rangeColumns.add(schema.getColumnByIndex(columnIndex).getName());
            }
        }

        List<PartitionDef.HashPartition> hashes = new ArrayList<>();
        int hashProduct = 1;
        for (PartitionSchema.HashBucketSchema hash : partitionSchema.getHashBucketSchemas()) {
            List<String> columns = new ArrayList<>();
            for (Integer columnIndex : hash.getColumnIds()) {
                if (columnIndex != null && columnIndex >= 0 && columnIndex < schema.getColumnCount()) {
                    columns.add(schema.getColumnByIndex(columnIndex).getName());
                }
            }
            hashes.add(new PartitionDef.HashPartition(columns, hash.getNumBuckets(), hash.getSeed()));
            hashProduct *= Math.max(1, hash.getNumBuckets());
        }

        List<PartitionDef.RangeBound> bounds = new ArrayList<>();
        try {
            for (Partition partition : table.getRangePartitions(timeoutMs)) {
                PartialRow start = partition.getDecodedRangeKeyStart(table);
                PartialRow end = partition.getDecodedRangeKeyEnd(table);
                bounds.add(new PartitionDef.RangeBound(
                        start == null ? null : readBound(start, schema, rangeColumns),
                        end == null ? null : readBound(end, schema, rangeColumns)));
            }
        } catch (Exception e) {
            log.warn("failed to read range partitions for {}: {}", table.getName(), e.getMessage());
            bounds = null;
        }

        int ranges = bounds == null || bounds.isEmpty() ? 1 : bounds.size();
        return new PartitionDef(hashes, rangeColumns, bounds, hashProduct * ranges);
    }

    private static Map<String, JsonNode> readBound(PartialRow row, Schema schema, List<String> columns) {
        Map<String, JsonNode> values = new LinkedHashMap<>();
        for (String name : columns) {
            ColumnSchema column = schema.getColumn(name);
            if (column == null) {
                continue;
            }
            if (!row.isSet(name)) {
                values.put(name, JSON.nullNode());
                continue;
            }
            values.put(name, toJson(KuduValueConverter.readPartial(row, column)));
        }
        return values;
    }

    private static JsonNode toJson(Object value) {
        if (value == null) {
            return JSON.nullNode();
        }
        if (value instanceof Integer number) {
            return JSON.numberNode(number);
        }
        if (value instanceof Long number) {
            return JSON.numberNode(number);
        }
        if (value instanceof Short number) {
            return JSON.numberNode(number);
        }
        if (value instanceof Byte number) {
            return JSON.numberNode(number);
        }
        if (value instanceof Double number) {
            return JSON.numberNode(number);
        }
        if (value instanceof Float number) {
            return JSON.numberNode(number);
        }
        if (value instanceof Boolean bool) {
            return JSON.booleanNode(bool);
        }
        return JSON.textNode(String.valueOf(value));
    }

    public static void apply(CreateTableOptions options, List<PartitionDef.HashPartition> hashes,
                             List<String> rangeColumns, List<PartitionDef.RangeBound> rangeBounds, Schema schema) {
        if (hashes != null) {
            for (PartitionDef.HashPartition hash : hashes) {
                if (hash == null || hash.columns() == null || hash.columns().isEmpty()) {
                    continue;
                }
                if (hash.buckets() < 1) {
                    throw WorkerException.badRequest("hash partition buckets must be at least 1");
                }
                if (hash.seed() != 0) {
                    options.addHashPartitions(hash.columns(), hash.buckets(), hash.seed());
                } else {
                    options.addHashPartitions(hash.columns(), hash.buckets());
                }
            }
        }
        if (rangeColumns != null && !rangeColumns.isEmpty()) {
            options.setRangePartitionColumns(rangeColumns);
        }
        if (rangeBounds != null) {
            for (PartitionDef.RangeBound bound : rangeBounds) {
                if (bound == null) {
                    throw WorkerException.badRequest("range partition bound must not be null");
                }
                PartialRow lower = buildRow(schema, bound.lower());
                PartialRow upper = buildRow(schema, bound.upper());
                if (lower == null && upper == null) {
                    continue;
                }
                options.addRangePartition(lower, upper, RangePartitionBound.INCLUSIVE_BOUND,
                        RangePartitionBound.EXCLUSIVE_BOUND);
            }
        }
    }

    private static PartialRow buildRow(Schema schema, Map<String, JsonNode> values) {
        if (values == null || values.isEmpty()) {
            return null;
        }
        PartialRow row = schema.newPartialRow();
        for (Map.Entry<String, JsonNode> entry : values.entrySet()) {
            ColumnSchema column = schema.getColumn(entry.getKey());
            if (column == null) {
                throw WorkerException.badRequest("range partition column does not exist: " + entry.getKey());
            }
            KuduValueConverter.write(row, column, entry.getValue());
        }
        return row;
    }
}
