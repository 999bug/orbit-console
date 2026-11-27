package com.orbit.hadoop.kudu;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.ColumnTypeAttributes;
import org.apache.kudu.Schema;
import org.apache.kudu.Type;
import org.apache.kudu.client.PartialRow;
import org.junit.jupiter.api.Test;

import java.math.BigDecimal;
import java.time.LocalDate;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.stream.Collectors;

import static org.junit.jupiter.api.Assertions.assertDoesNotThrow;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class TestRowGeneratorTest {

    private static final long SEED = 1_700_000_000_000L;

    @Test
    void generatesValuesAcceptedByEveryKuduType() {
        Schema schema = new Schema(List.of(
                column("id", Type.INT32, true),
                column("i8", Type.INT8, false), column("i16", Type.INT16, false),
                column("i64", Type.INT64, false), column("f", Type.FLOAT, false),
                column("d", Type.DOUBLE, false), column("flag", Type.BOOL, false),
                column("text", Type.STRING, false), varchar("code", 8),
                column("bin", Type.BINARY, false), decimal("amount", 10, 2),
                column("day", Type.DATE, false), column("ts", Type.UNIXTIME_MICROS, false)));

        List<Map<String, JsonNode>> rows = TestRowGenerator.rows(schema, 3, SEED,
                List.of(Map.of("id", JsonNodeFactory.instance.numberNode(100))));

        assertEquals(101, rows.get(0).get("id").asInt());
        assertEquals(103, rows.get(2).get("id").asInt());
        for (Map<String, JsonNode> row : rows) {
            PartialRow partial = new PartialRow(schema);
            for (ColumnSchema column : schema.getColumns()) {
                assertDoesNotThrow(() -> KuduValueConverter.write(partial, column, row.get(column.getName())));
            }
            assertFalse(partial.isNull("flag"));
            assertTrue(partial.getVarchar("code").length() <= 8);
            assertEquals(2, partial.getDecimal("amount").scale());
            assertTrue(Float.isFinite(partial.getFloat("f")));
            assertTrue(Double.isFinite(partial.getDouble("d")));
        }
    }

    @Test
    void avoidsExistingAndBatchPrimaryKeyCollisionsForTextKeys() {
        Schema schema = new Schema(List.of(varcharKey("code", 8), column("name", Type.STRING, false)));
        Map<String, JsonNode> first = TestRowGenerator.rows(schema, 1, SEED, List.of()).get(0);
        Map<String, JsonNode> second = TestRowGenerator.rows(schema, 1, SEED, List.of(first)).get(0);
        List<Map<String, JsonNode>> batch = TestRowGenerator.rows(schema, 20, SEED, List.of(first, second));

        Set<String> keys = batch.stream().map(row -> row.get("code").asText()).collect(Collectors.toSet());
        assertEquals(20, keys.size());
        assertFalse(keys.contains(first.get("code").asText()));
        assertFalse(keys.contains(second.get("code").asText()));
        assertTrue(keys.stream().allMatch(key -> key.length() == 8));
    }

    @Test
    void generatesUniqueKeysForDateDecimalBinaryAndTimestamp() {
        Schema schema = new Schema(List.of(
                column("day", Type.DATE, true), decimalKey("amount", 10, 2),
                column("bin", Type.BINARY, true), column("ts", Type.UNIXTIME_MICROS, true)));
        List<Map<String, JsonNode>> existing = List.of(
                Map.of("day", JsonNodeFactory.instance.textNode("2026-10-28"),
                        "amount", JsonNodeFactory.instance.textNode("5.00"),
                        "bin", JsonNodeFactory.instance.textNode("AA=="),
                        "ts", JsonNodeFactory.instance.numberNode(100)));

        List<Map<String, JsonNode>> rows = TestRowGenerator.rows(schema, 2, SEED, existing);

        assertEquals("2026-10-29", rows.get(0).get("day").asText());
        assertEquals(new BigDecimal("5.01"), new BigDecimal(rows.get(0).get("amount").asText()));
        assertEquals(101, rows.get(0).get("ts").asLong());
        assertNotEquals(rows.get(0).get("bin"), rows.get(1).get("bin"));
        PartialRow partial = new PartialRow(schema);
        for (ColumnSchema column : schema.getColumns()) {
            KuduValueConverter.write(partial, column, rows.get(0).get(column.getName()));
        }
    }

    @Test
    void incrementsCompositeKeysAndRejectsExhaustedSmallInteger() {
        Schema schema = new Schema(List.of(column("id", Type.INT32, true),
                column("code", Type.STRING, true), column("name", Type.STRING, false)));
        List<Map<String, JsonNode>> rows = TestRowGenerator.rows(schema, 2, SEED,
                List.of(Map.of("id", JsonNodeFactory.instance.numberNode(5),
                        "code", JsonNodeFactory.instance.textNode("legacy"))));
        assertEquals(6, rows.get(0).get("id").asInt());
        assertEquals(7, rows.get(1).get("id").asInt());
        assertNotEquals(rows.get(0).get("code"), rows.get(1).get("code"));

        Schema tiny = new Schema(List.of(column("id", Type.INT8, true)));
        assertThrows(IllegalArgumentException.class, () -> TestRowGenerator.rows(tiny, 1, SEED,
                List.of(Map.of("id", JsonNodeFactory.instance.numberNode(127)))));
    }

    @Test
    void dateAndVarcharValuesStayWithinTheirDomains() {
        Schema schema = new Schema(List.of(column("id", Type.INT32, true),
                column("day", Type.DATE, false), varchar("code", 3)));
        List<Map<String, JsonNode>> rows = TestRowGenerator.rows(schema, 100, SEED, List.of());
        assertTrue(rows.stream().allMatch(row -> LocalDate.parse(row.get("day").asText()) != null));
        assertTrue(rows.stream().allMatch(row -> row.get("code").asText().length() <= 3));
    }

    private static ColumnSchema column(String name, Type type, boolean key) {
        ColumnSchema.ColumnSchemaBuilder builder = new ColumnSchema.ColumnSchemaBuilder(name, type)
                .key(key).nullable(!key);
        if (type == Type.DECIMAL) {
            builder.typeAttributes(new ColumnTypeAttributes.ColumnTypeAttributesBuilder()
                    .precision(38).scale(0).build());
        }
        return builder.build();
    }

    private static ColumnSchema varchar(String name, int length) {
        return new ColumnSchema.ColumnSchemaBuilder(name, Type.VARCHAR).key(false).nullable(true)
                .typeAttributes(new ColumnTypeAttributes.ColumnTypeAttributesBuilder().length(length).build()).build();
    }

    private static ColumnSchema varcharKey(String name, int length) {
        return new ColumnSchema.ColumnSchemaBuilder(name, Type.VARCHAR).key(true).nullable(false)
                .typeAttributes(new ColumnTypeAttributes.ColumnTypeAttributesBuilder().length(length).build()).build();
    }

    private static ColumnSchema decimal(String name, int precision, int scale) {
        return new ColumnSchema.ColumnSchemaBuilder(name, Type.DECIMAL).key(false).nullable(true)
                .typeAttributes(new ColumnTypeAttributes.ColumnTypeAttributesBuilder()
                        .precision(precision).scale(scale).build()).build();
    }

    private static ColumnSchema decimalKey(String name, int precision, int scale) {
        return new ColumnSchema.ColumnSchemaBuilder(name, Type.DECIMAL).key(true).nullable(false)
                .typeAttributes(new ColumnTypeAttributes.ColumnTypeAttributesBuilder()
                        .precision(precision).scale(scale).build()).build();
    }
}
