package com.orbit.hadoop.service;

import com.orbit.hadoop.kudu.KuduValueConverter;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.Type;
import org.apache.kudu.client.RowResult;

import java.math.BigDecimal;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.stream.Collectors;

/** 表比对规范化：忽略非语义 schema 属性，按列名生成稳定数据编码。 */
public final class TableCompareSupport {

    public static final int SAMPLE_MAX = 500;

    private TableCompareSupport() {
    }

    public static String columnSignature(ColumnSchema column) {
        StringBuilder signature = new StringBuilder(column.getName()).append(':').append(column.getType().name());
        if (column.getType() == Type.DECIMAL && column.getTypeAttributes() != null) {
            signature.append('(').append(column.getTypeAttributes().getPrecision())
                    .append(',').append(column.getTypeAttributes().getScale()).append(')');
        }
        if (column.getType() == Type.VARCHAR && column.getTypeAttributes() != null
                && column.getTypeAttributes().hasLength()) {
            signature.append('(').append(column.getTypeAttributes().getLength()).append(')');
        }
        if (column.isKey()) {
            signature.append(":key");
        }
        if (column.isNullable()) {
            signature.append(":nullable");
        }
        return signature.toString();
    }

    public static List<String> schemaSignature(Schema schema) {
        return schema.getColumns().stream().map(TableCompareSupport::columnSignature)
                .sorted().collect(Collectors.toList());
    }

    public static Map<String, String> signatureMap(Schema schema) {
        Map<String, String> result = new LinkedHashMap<>();
        for (ColumnSchema column : schema.getColumns()) {
            result.put(column.getName(), columnSignature(column));
        }
        return result;
    }

    public static List<String> primaryKeyNames(Schema schema) {
        List<String> names = new ArrayList<>();
        for (ColumnSchema column : schema.getPrimaryKeyColumns()) {
            names.add(column.getName());
        }
        return names;
    }

    /** 主键顺序不参与数据 key；主键顺序差异由 primaryKeyEqual 单独报告。 */
    public static String canonicalKey(RowResult row, Schema schema) {
        return schema.getPrimaryKeyColumns().stream()
                .sorted(Comparator.comparing(ColumnSchema::getName))
                .map(column -> cell(row, column))
                .collect(Collectors.joining("|"));
    }

    public static String canonicalRow(RowResult row, Schema schema) {
        return schema.getColumns().stream()
                .sorted(Comparator.comparing(ColumnSchema::getName))
                .map(column -> cell(row, column))
                .collect(Collectors.joining("|"));
    }

    /** 样本值硬限制为 500 字符，不追加省略号而超限。 */
    public static String abbrev(String value) {
        if (value == null) {
            return null;
        }
        return value.length() <= SAMPLE_MAX ? value : value.substring(0, SAMPLE_MAX);
    }

    private static String cell(RowResult row, ColumnSchema column) {
        Object value = KuduValueConverter.read(row, column);
        if (value == null) {
            return column.getName() + "=NULL";
        }
        String text = display(value);
        if (quoted(column.getType())) {
            text = '"' + escape(text) + '"';
        }
        return column.getName() + '=' + text;
    }

    private static boolean quoted(Type type) {
        return type == Type.STRING || type == Type.VARCHAR || type == Type.BINARY
                || type == Type.DATE || type == Type.DECIMAL;
    }

    private static String display(Object value) {
        if (value instanceof Float number) {
            return Float.toString(number);
        }
        if (value instanceof Double number) {
            return Double.toString(number);
        }
        if (value instanceof BigDecimal decimal) {
            return decimal.stripTrailingZeros().toPlainString();
        }
        return String.valueOf(value);
    }

    private static String escape(String value) {
        return value.replace("\\", "\\\\")
                .replace("\"", "\\\"")
                .replace("|", "\\|")
                .replace("\n", "\\n")
                .replace("\r", "\\r");
    }
}
