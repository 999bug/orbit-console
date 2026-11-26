package com.orbit.hadoop.kudu;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.TextNode;
import com.orbit.hadoop.model.FilterSpec;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.Type;
import org.apache.kudu.client.KuduPredicate;

import java.math.BigDecimal;
import java.util.ArrayList;
import java.util.Base64;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/**
 * 过滤条件转 Kudu 谓词；NE 与前缀后缀匹配在客户端完成。
 */
public final class PredicateBuilder {

    private static final int MAX_IN_VALUES = 100;

    private PredicateBuilder() {
    }

    public record ClientFilter(String column, String op, List<JsonNode> values) {
    }

    public record Plan(List<KuduPredicate> predicates, List<ClientFilter> clientFilters) {
        public boolean clientFiltered() {
            return !clientFilters.isEmpty();
        }
    }

    public static Plan build(Schema schema, List<FilterSpec> filters) {
        List<KuduPredicate> predicates = new ArrayList<>();
        List<ClientFilter> clientFilters = new ArrayList<>();
        if (filters == null || filters.isEmpty()) {
            return new Plan(predicates, clientFilters);
        }
        for (FilterSpec filter : filters) {
            if (filter == null || filter.column() == null || filter.column().isBlank()) {
                continue;
            }
            String columnName = filter.column().trim();
            ColumnSchema column = schema.getColumn(columnName);
            if (column == null) {
                throw WorkerException.badRequest("filter column does not exist: " + columnName);
            }
            String op = filter.op() == null ? "EQ" : filter.op().trim().toUpperCase(Locale.ROOT);
            switch (op) {
                case "EQ" -> predicates.add(KuduPredicate.newComparisonPredicate(column,
                        KuduPredicate.ComparisonOp.EQUAL, requireValue(column, filter.value())));
                case "LT" -> predicates.add(KuduPredicate.newComparisonPredicate(column,
                        KuduPredicate.ComparisonOp.LESS, requireValue(column, filter.value())));
                case "LTE" -> predicates.add(KuduPredicate.newComparisonPredicate(column,
                        KuduPredicate.ComparisonOp.LESS_EQUAL, requireValue(column, filter.value())));
                case "GT" -> predicates.add(KuduPredicate.newComparisonPredicate(column,
                        KuduPredicate.ComparisonOp.GREATER, requireValue(column, filter.value())));
                case "GTE" -> predicates.add(KuduPredicate.newComparisonPredicate(column,
                        KuduPredicate.ComparisonOp.GREATER_EQUAL, requireValue(column, filter.value())));
                case "IN" -> {
                    List<JsonNode> values = filter.values();
                    if (values == null || values.isEmpty()) {
                        throw WorkerException.badRequest("IN filter requires values: " + columnName);
                    }
                    if (values.size() > MAX_IN_VALUES) {
                        throw WorkerException.badRequest("IN filter accepts at most " + MAX_IN_VALUES
                                + " values: " + columnName);
                    }
                    List<Object> converted = new ArrayList<>(values.size());
                    for (JsonNode node : values) {
                        converted.add(requireValue(column, node));
                    }
                    predicates.add(KuduPredicate.newInListPredicate(column, converted));
                }
                case "IS_NULL" -> {
                    if (!column.isNullable()) {
                        throw WorkerException.badRequest("IS NULL is invalid for non-nullable column: " + columnName);
                    }
                    predicates.add(KuduPredicate.newIsNullPredicate(column));
                }
                case "IS_NOT_NULL" -> predicates.add(KuduPredicate.newIsNotNullPredicate(column));
                case "PREFIX" -> {
                    if (column.getType() != Type.STRING && column.getType() != Type.VARCHAR) {
                        throw WorkerException.badRequest("prefix filter requires a string column: " + columnName);
                    }
                    JsonNode value = filter.value();
                    if (value == null || value.isNull()) {
                        throw WorkerException.badRequest("prefix filter value must not be null: " + columnName);
                    }
                    String prefix = value.asText();
                    predicates.add(KuduPredicate.newComparisonPredicate(column,
                            KuduPredicate.ComparisonOp.GREATER_EQUAL,
                            KuduValueConverter.predicateValue(column, value, columnName)));
                    clientFilters.add(new ClientFilter(columnName, "PREFIX", List.of(TextNode.valueOf(prefix))));
                }
                case "NE" -> {
                    requireValue(column, filter.value());
                    clientFilters.add(new ClientFilter(columnName, "NE", List.of(filter.value())));
                }
                default -> throw WorkerException.badRequest("unsupported filter operation: " + op);
            }
        }
        return new Plan(predicates, clientFilters);
    }

    private static Object requireValue(ColumnSchema column, JsonNode node) {
        if (node == null || node.isNull()) {
            throw WorkerException.badRequest("filter value must not be null for column " + column.getName());
        }
        return KuduValueConverter.predicateValue(column, node, column.getName());
    }

    public static boolean matches(List<ClientFilter> filters, Schema schema, Map<String, Object> row) {
        for (ClientFilter filter : filters) {
            ColumnSchema column = schema.getColumn(filter.column());
            Object actual = row.get(filter.column());
            JsonNode node = filter.values().get(0);
            Object expected = KuduValueConverter.predicateValue(column, node, filter.column());
            if ("PREFIX".equals(filter.op())) {
                if (actual == null || !String.valueOf(actual).startsWith(String.valueOf(expected))) {
                    return false;
                }
            } else if ("NE".equals(filter.op()) && (actual == null || valueEquals(actual, expected))) {
                return false;
            }
        }
        return true;
    }

    private static boolean valueEquals(Object left, Object right) {
        if (left == null || right == null) {
            return left == right;
        }
        if (left instanceof Number leftNumber && right instanceof Number rightNumber) {
            return new BigDecimal(leftNumber.toString()).compareTo(new BigDecimal(rightNumber.toString())) == 0;
        }
        return normalize(left).equals(normalize(right));
    }

    private static String normalize(Object value) {
        if (value instanceof byte[] bytes) {
            return Base64.getEncoder().encodeToString(bytes);
        }
        if (value instanceof BigDecimal decimal) {
            return decimal.toPlainString();
        }
        return String.valueOf(value);
    }
}
