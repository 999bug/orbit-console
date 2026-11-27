package com.orbit.hadoop.service;

import org.apache.kudu.ColumnSchema;
import org.apache.kudu.ColumnTypeAttributes;
import org.apache.kudu.Schema;
import org.apache.kudu.Type;
import org.apache.kudu.client.RowResult;
import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

class TableCompareSupportTest {

    @Test
    void signatureIgnoresOrderEncodingCompressionDefaultAndComment() {
        Schema left = new Schema(List.of(
                column("id", Type.INT32, true, false),
                decorated("name", Type.STRING, "PLAIN_ENCODING", null, null),
                decimal("amount", 10, 2), varchar("code", 8)));
        Schema right = new Schema(List.of(
                varchar("code", 8), decimal("amount", 10, 2),
                decorated("name", Type.STRING, "RLE", "default", "comment"),
                column("id", Type.INT32, true, false)));

        assertEquals(TableCompareSupport.schemaSignature(left), TableCompareSupport.schemaSignature(right));
        assertTrue(TableCompareSupport.schemaSignature(left).contains("amount:DECIMAL(10,2):nullable"));
        assertFalse(TableCompareSupport.signatureMap(left).equals(TableCompareSupport.signatureMap(new Schema(List.of(
                decimal("amount", 12, 2), varchar("code", 16), decorated("name", Type.STRING, "DICT_ENCODING", null, null),
                column("id", Type.INT32, true, false))))));
    }

    @Test
    void keepsPrimaryKeyOrderButCanonicalDataKeySortsNames() {
        Schema first = new Schema(List.of(column("id", Type.INT32, true, false),
                column("part", Type.STRING, true, false), column("value", Type.STRING, false, true)));
        Schema second = new Schema(List.of(column("part", Type.STRING, true, false),
                column("id", Type.INT32, true, false), column("value", Type.STRING, false, true)));
        RowResult row = mock(RowResult.class);
        when(row.isNull("id")).thenReturn(false);
        when(row.isNull("part")).thenReturn(false);
        when(row.isNull("value")).thenReturn(false);
        when(row.getInt("id")).thenReturn(7);
        when(row.getString("part")).thenReturn("a|b");
        when(row.getString("value")).thenReturn("x");

        assertEquals(List.of("id", "part"), TableCompareSupport.primaryKeyNames(first));
        assertEquals(List.of("part", "id"), TableCompareSupport.primaryKeyNames(second));
        assertEquals(TableCompareSupport.canonicalKey(row, first), TableCompareSupport.canonicalKey(row, second));
        assertEquals("id=7|part=\"a\\|b\"", TableCompareSupport.canonicalKey(row, first));
        assertNotEquals(TableCompareSupport.canonicalKey(row, first), TableCompareSupport.canonicalRow(row, first));
    }

    @Test
    void sampleValuesNeverExceedFiveHundredCharacters() {
        assertEquals(500, TableCompareSupport.abbrev("x".repeat(600)).length());
        assertEquals("short", TableCompareSupport.abbrev("short"));
    }

    private static ColumnSchema column(String name, Type type, boolean key, boolean nullable) {
        return new ColumnSchema.ColumnSchemaBuilder(name, type).key(key).nullable(key ? false : nullable).build();
    }

    private static ColumnSchema decorated(String name, Type type, String encoding, String defaultValue, String comment) {
        ColumnSchema.ColumnSchemaBuilder builder = new ColumnSchema.ColumnSchemaBuilder(name, type)
                .key(false).nullable(true).encoding(ColumnSchema.Encoding.valueOf(encoding.toUpperCase()));
        if (defaultValue != null) {
            builder.defaultValue(defaultValue);
        }
        if (comment != null) {
            builder.comment(comment);
        }
        return builder.build();
    }

    private static ColumnSchema decimal(String name, int precision, int scale) {
        return new ColumnSchema.ColumnSchemaBuilder(name, Type.DECIMAL).key(false).nullable(true)
                .typeAttributes(new ColumnTypeAttributes.ColumnTypeAttributesBuilder()
                        .precision(precision).scale(scale).build()).build();
    }

    private static ColumnSchema varchar(String name, int length) {
        return new ColumnSchema.ColumnSchemaBuilder(name, Type.VARCHAR).key(false).nullable(true)
                .typeAttributes(new ColumnTypeAttributes.ColumnTypeAttributesBuilder().length(length).build()).build();
    }
}
