package com.orbit.hadoop.kudu;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.Type;

import java.math.BigDecimal;
import java.math.RoundingMode;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.time.LocalDate;
import java.util.ArrayList;
import java.util.Base64;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;

/** 按 Kudu schema 生成合法测试行，并在给定主键集合及本次生成集合内避让碰撞。 */
public final class TestRowGenerator {

    private static final JsonNodeFactory NODES = JsonNodeFactory.instance;

    private TestRowGenerator() {
    }

    public static List<Map<String, JsonNode>> rows(Schema schema, int count, long seed,
                                                  List<Map<String, JsonNode>> existingKeys) {
        if (schema == null || count < 1) {
            throw new IllegalArgumentException("schema and a positive row count are required");
        }
        Map<String, Long> numericBases = numericBases(schema, existingKeys);
        Map<String, BigDecimal> decimalBases = decimalBases(schema, existingKeys);
        Map<String, LocalDate> dateBases = dateBases(schema, existingKeys);
        Set<String> occupied = existingKeys(schema, existingKeys);
        String tag = Long.toString(seed, 36);
        List<Map<String, JsonNode>> result = new ArrayList<>(count);
        for (int index = 0; index < count; index++) {
            int attempt = 0;
            while (true) {
                Map<String, JsonNode> row = new LinkedHashMap<>();
                for (ColumnSchema column : schema.getColumns()) {
                    row.put(column.getName(), column.isKey()
                            ? keyValue(column, index, attempt, seed, tag, numericBases, decimalBases, dateBases)
                            : value(column, index, seed, tag));
                }
                if (occupied.add(keySignature(schema, row))) {
                    result.add(row);
                    break;
                }
                attempt++;
                if (attempt > Math.max(1000, count * 32L)) {
                    throw new IllegalArgumentException("unable to generate a unique primary key");
                }
            }
        }
        return result;
    }

    private static JsonNode keyValue(ColumnSchema column, int index, int attempt, long seed, String tag,
                                     Map<String, Long> numericBases, Map<String, BigDecimal> decimalBases,
                                     Map<String, LocalDate> dateBases) {
        String name = column.getName();
        long offset = (long) index + attempt;
        return switch (column.getType()) {
            case INT8 -> NODES.numberNode((int) checkedInt(numericBases.getOrDefault(name, 0L), offset,
                    Byte.MIN_VALUE, Byte.MAX_VALUE, name, "INT8"));
            case INT16 -> NODES.numberNode((int) checkedInt(numericBases.getOrDefault(name, 0L), offset,
                    Short.MIN_VALUE, Short.MAX_VALUE, name, "INT16"));
            case INT32 -> NODES.numberNode((int) checkedInt(numericBases.getOrDefault(name, 0L), offset,
                    Integer.MIN_VALUE, Integer.MAX_VALUE, name, "INT32"));
            case INT64, UNIXTIME_MICROS -> NODES.numberNode(checkedInt(numericBases.getOrDefault(name, 0L), offset,
                    Long.MIN_VALUE, Long.MAX_VALUE, name, column.getType().name()));
            case DATE -> {
                LocalDate base = dateBases.getOrDefault(name, LocalDate.now().minusDays(1));
                yield NODES.textNode(checkedDate(base, offset, name).toString());
            }
            case DECIMAL -> NODES.textNode(decimalKey(column, offset,
                    decimalBases.getOrDefault(name, BigDecimal.ZERO)));
            case STRING -> NODES.textNode(stringKey("bk_" + tag + "_" + index, attempt));
            case VARCHAR -> NODES.textNode(varcharKey(column, "bk_" + tag + "_" + index, attempt));
            case BINARY -> NODES.textNode(binaryKey(seed, index, attempt));
            default -> throw new IllegalArgumentException("column " + name + " type " + column.getType()
                    + " cannot be a generated primary key");
        };
    }

    private static JsonNode value(ColumnSchema column, int index, long seed, String tag) {
        long raw = seed + index;
        String text = "bk_" + tag + "_" + index;
        return switch (column.getType()) {
            case INT8 -> NODES.numberNode((int) (Math.floorMod(raw, 200) - 100));
            case INT16 -> NODES.numberNode((int) (Math.floorMod(raw, 60_000) - 30_000));
            case INT32 -> NODES.numberNode((int) Math.floorMod(raw, 2_000_000_000L));
            case INT64 -> NODES.numberNode(raw);
            case UNIXTIME_MICROS -> NODES.numberNode(raw * 1000L);
            case FLOAT -> NODES.numberNode((float) (Math.floorMod(raw, 100_000) / 100.0));
            case DOUBLE -> NODES.numberNode(Math.floorMod(raw, 100_000) / 100.0);
            case BOOL -> NODES.booleanNode(Math.floorMod(raw, 2) == 0);
            case STRING -> NODES.textNode(text);
            case VARCHAR -> NODES.textNode(fit(text, varcharLength(column)));
            case BINARY -> NODES.textNode(Base64.getEncoder()
                    .encodeToString(text.getBytes(StandardCharsets.UTF_8)));
            case DECIMAL -> NODES.textNode(decimalValue(column, raw));
            case DATE -> NODES.textNode(LocalDate.now().plusDays(Math.floorMod(raw, 28)).toString());
            default -> throw new IllegalArgumentException("unsupported column type: " + column.getType());
        };
    }

    private static long checkedInt(long base, long offset, long min, long max, String name, String type) {
        if (base > max - 1 - offset || base + 1 < min) {
            throw new IllegalArgumentException("primary key column " + name + " has insufficient " + type + " space");
        }
        return base + 1 + offset;
    }

    private static LocalDate checkedDate(LocalDate base, long offset, String name) {
        try {
            return base.plusDays(offset + 1);
        } catch (ArithmeticException e) {
            throw new IllegalArgumentException("primary key date column " + name + " has no remaining space", e);
        }
    }

    private static String stringKey(String raw, int attempt) {
        return attempt == 0 ? raw : raw + "_a" + Integer.toString(attempt, 36);
    }

    private static String varcharKey(ColumnSchema column, String raw, int attempt) {
        int length = varcharLength(column);
        if (length <= 0) {
            throw new IllegalArgumentException("VARCHAR primary key column " + column.getName() + " needs a length");
        }
        return fit(stringKey(raw, attempt), length);
    }

    private static String binaryKey(long seed, int index, int attempt) {
        try {
            byte[] digest = MessageDigest.getInstance("SHA-256")
                    .digest((seed + ":" + index + ":" + attempt).getBytes(StandardCharsets.UTF_8));
            return Base64.getEncoder().encodeToString(java.util.Arrays.copyOf(digest, 16));
        } catch (NoSuchAlgorithmException impossible) {
            throw new IllegalStateException(impossible);
        }
    }

    private static int varcharLength(ColumnSchema column) {
        return column.getTypeAttributes() != null && column.getTypeAttributes().hasLength()
                ? column.getTypeAttributes().getLength() : 0;
    }

    private static String fit(String value, int length) {
        if (length <= 0) {
            throw new IllegalArgumentException("VARCHAR column length must be positive");
        }
        return value.length() <= length ? value : value.substring(value.length() - length);
    }

    private static String decimalKey(ColumnSchema column, long offset, BigDecimal base) {
        int scale = decimalScale(column);
        int precision = decimalPrecision(column);
        BigDecimal next = base.setScale(scale, RoundingMode.DOWN)
                .add(BigDecimal.valueOf(offset + 1, scale));
        int integerDigits = precision - scale;
        if (integerDigits > 0 && next.abs().compareTo(BigDecimal.ONE.movePointRight(integerDigits)) >= 0) {
            throw new IllegalArgumentException("DECIMAL primary key column " + column.getName()
                    + " exceeds precision " + precision);
        }
        return next.toPlainString();
    }

    private static String decimalValue(ColumnSchema column, long raw) {
        int scale = decimalScale(column);
        int integerDigits = Math.max(1, decimalPrecision(column) - scale);
        long max = (long) Math.pow(10, Math.min(18, integerDigits)) - 1;
        long value = Math.floorMod(raw, Math.max(1, max));
        return BigDecimal.valueOf(value).setScale(scale, RoundingMode.DOWN).toPlainString();
    }

    private static int decimalScale(ColumnSchema column) {
        return column.getTypeAttributes() != null && column.getTypeAttributes().hasScale()
                ? column.getTypeAttributes().getScale() : 0;
    }

    private static int decimalPrecision(ColumnSchema column) {
        return column.getTypeAttributes() != null && column.getTypeAttributes().hasPrecision()
                ? column.getTypeAttributes().getPrecision() : 38;
    }

    private static Map<String, Long> numericBases(Schema schema, List<Map<String, JsonNode>> existingKeys) {
        Map<String, Long> bases = new HashMap<>();
        for (ColumnSchema column : schema.getPrimaryKeyColumns()) {
            Type type = column.getType();
            if (type != Type.INT8 && type != Type.INT16 && type != Type.INT32 && type != Type.INT64
                    && type != Type.UNIXTIME_MICROS) {
                continue;
            }
            long max = 0;
            boolean found = false;
            for (Map<String, JsonNode> row : safeRows(existingKeys)) {
                JsonNode node = row == null ? null : row.get(column.getName());
                if (node == null || node.isNull()) {
                    continue;
                }
                try {
                    long value = new BigDecimal(node.asText().trim()).longValueExact();
                    if (!found || value > max) {
                        max = value;
                        found = true;
                    }
                } catch (ArithmeticException | NumberFormatException ignored) {
                    // 存量脏值不参与最大值计算。
                }
            }
            bases.put(column.getName(), found ? max : 0L);
        }
        return bases;
    }

    private static Map<String, BigDecimal> decimalBases(Schema schema, List<Map<String, JsonNode>> existingKeys) {
        Map<String, BigDecimal> bases = new HashMap<>();
        for (ColumnSchema column : schema.getPrimaryKeyColumns()) {
            if (column.getType() != Type.DECIMAL) {
                continue;
            }
            BigDecimal max = BigDecimal.ZERO;
            boolean found = false;
            for (Map<String, JsonNode> row : safeRows(existingKeys)) {
                JsonNode node = row == null ? null : row.get(column.getName());
                if (node == null || node.isNull()) {
                    continue;
                }
                try {
                    BigDecimal value = new BigDecimal(node.asText().trim());
                    if (!found || value.compareTo(max) > 0) {
                        max = value;
                        found = true;
                    }
                } catch (NumberFormatException ignored) {
                    // 忽略无法解析的存量值。
                }
            }
            bases.put(column.getName(), found ? max : BigDecimal.ZERO);
        }
        return bases;
    }

    private static Map<String, LocalDate> dateBases(Schema schema, List<Map<String, JsonNode>> existingKeys) {
        Map<String, LocalDate> bases = new HashMap<>();
        for (ColumnSchema column : schema.getPrimaryKeyColumns()) {
            if (column.getType() != Type.DATE) {
                continue;
            }
            LocalDate max = null;
            for (Map<String, JsonNode> row : safeRows(existingKeys)) {
                JsonNode node = row == null ? null : row.get(column.getName());
                if (node == null || node.isNull()) {
                    continue;
                }
                try {
                    String text = node.asText().trim();
                    LocalDate value = LocalDate.parse(text.length() > 10 ? text.substring(0, 10) : text);
                    if (max == null || value.isAfter(max)) {
                        max = value;
                    }
                } catch (RuntimeException ignored) {
                    // 忽略无法解析的存量值。
                }
            }
            bases.put(column.getName(), max == null ? LocalDate.now().minusDays(1) : max);
        }
        return bases;
    }

    private static Set<String> existingKeys(Schema schema, List<Map<String, JsonNode>> rows) {
        Set<String> keys = new HashSet<>();
        for (Map<String, JsonNode> row : safeRows(rows)) {
            if (row != null) {
                keys.add(keySignature(schema, row));
            }
        }
        return keys;
    }

    private static String keySignature(Schema schema, Map<String, JsonNode> row) {
        StringBuilder key = new StringBuilder();
        for (ColumnSchema column : schema.getPrimaryKeyColumns()) {
            String name = column.getName();
            JsonNode value = row.get(name);
            String text = value == null || value.isNull() ? "NULL" : value.asText();
            key.append(name.length()).append(':').append(name).append('=')
                    .append(text.length()).append(':').append(text).append(';');
        }
        return key.toString();
    }

    private static List<Map<String, JsonNode>> safeRows(List<Map<String, JsonNode>> rows) {
        return rows == null ? List.of() : rows;
    }
}
