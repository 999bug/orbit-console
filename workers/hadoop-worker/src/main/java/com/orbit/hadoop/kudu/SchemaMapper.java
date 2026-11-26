package com.orbit.hadoop.kudu;

import com.orbit.hadoop.model.ColumnDef;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.ColumnTypeAttributes;
import org.apache.kudu.Type;

import java.util.Locale;

/**
 * ColumnSchema 与作业请求 ColumnDef 的双向映射。
 */
public final class SchemaMapper {

    private SchemaMapper() {
    }

    public static ColumnDef toDef(ColumnSchema column) {
        Integer precision = null;
        Integer scale = null;
        Integer length = null;
        ColumnTypeAttributes attributes = column.getTypeAttributes();
        if (attributes != null) {
            if (attributes.hasPrecision()) {
                precision = attributes.getPrecision();
            }
            if (attributes.hasScale()) {
                scale = attributes.getScale();
            }
            if (attributes.hasLength()) {
                length = attributes.getLength();
            }
        }
        int blockSize = column.getDesiredBlockSize();
        return new ColumnDef(
                column.getName(),
                column.getType().name(),
                column.isKey(),
                column.isNullable(),
                precision,
                scale,
                length,
                column.getEncoding() == null ? null : column.getEncoding().name(),
                column.getCompressionAlgorithm() == null ? null : column.getCompressionAlgorithm().name(),
                blockSize > 0 ? blockSize : null,
                KuduValueConverter.formatDefault(column.getDefaultValue()),
                column.getComment()
        );
    }

    public static Type parseType(String raw) {
        if (raw == null || raw.isBlank()) {
            throw WorkerException.badRequest("column type must not be blank");
        }
        try {
            return Type.valueOf(raw.trim().toUpperCase(Locale.ROOT));
        } catch (IllegalArgumentException e) {
            throw WorkerException.badRequest("unsupported column type: " + raw);
        }
    }

    public static ColumnSchema toSchema(ColumnDef def) {
        if (def == null || def.name() == null || def.name().isBlank()) {
            throw WorkerException.badRequest("column name must not be blank");
        }
        String name = def.name().trim();
        Type type = parseType(def.type());
        boolean key = def.key();
        if (key && !KuduValueConverter.canBePrimaryKey(type)) {
            throw WorkerException.badRequest("Kudu does not allow " + type + " as a primary key: " + name);
        }

        ColumnSchema.ColumnSchemaBuilder builder = new ColumnSchema.ColumnSchemaBuilder(name, type)
                .key(key)
                .nullable(key ? false : def.nullable());
        if (type == Type.DECIMAL) {
            if (def.precision() == null) {
                throw WorkerException.badRequest("DECIMAL column requires precision: " + name);
            }
            int precision = def.precision();
            int scale = def.scale() == null ? 0 : def.scale();
            if (precision < 1 || precision > 38) {
                throw WorkerException.badRequest("DECIMAL precision must be in 1..38: " + name);
            }
            if (scale < 0 || scale > precision) {
                throw WorkerException.badRequest("DECIMAL scale must be in 0..precision: " + name);
            }
            builder.typeAttributes(new ColumnTypeAttributes.ColumnTypeAttributesBuilder()
                    .precision(precision).scale(scale).build());
        } else if (type == Type.VARCHAR) {
            if (def.length() == null) {
                throw WorkerException.badRequest("VARCHAR column requires length: " + name);
            }
            int length = def.length();
            if (length < 1 || length > 65535) {
                throw WorkerException.badRequest("VARCHAR length must be in 1..65535: " + name);
            }
            builder.typeAttributes(new ColumnTypeAttributes.ColumnTypeAttributesBuilder().length(length).build());
        }

        if (def.encoding() != null && !def.encoding().isBlank()) {
            try {
                builder.encoding(ColumnSchema.Encoding.valueOf(def.encoding().trim().toUpperCase(Locale.ROOT)));
            } catch (IllegalArgumentException e) {
                throw WorkerException.badRequest("unknown encoding for column " + name + ": " + def.encoding());
            }
        }
        if (def.compression() != null && !def.compression().isBlank()) {
            try {
                builder.compressionAlgorithm(ColumnSchema.CompressionAlgorithm.valueOf(
                        def.compression().trim().toUpperCase(Locale.ROOT)));
            } catch (IllegalArgumentException e) {
                throw WorkerException.badRequest("unknown compression for column " + name + ": " + def.compression());
            }
        }
        if (def.blockSizeBytes() != null && def.blockSizeBytes() > 0) {
            builder.desiredBlockSize(def.blockSizeBytes());
        }
        if (def.comment() != null && !def.comment().isBlank()) {
            builder.comment(def.comment());
        }
        Object defaultValue;
        try {
            defaultValue = KuduValueConverter.defaultValue(type, def.defaultValue());
        } catch (IllegalArgumentException | ArithmeticException e) {
            throw WorkerException.badRequest("invalid default value for column " + name + ": "
                    + (e.getMessage() == null ? e.getClass().getSimpleName() : e.getMessage()));
        }
        if (defaultValue != null) {
            builder.defaultValue(defaultValue);
        }
        if (!key && !def.nullable() && defaultValue == null) {
            throw WorkerException.badRequest("non-nullable non-key column requires a default value: " + name);
        }
        return builder.build();
    }
}
