package com.orbit.hadoop.kudu;

import com.fasterxml.jackson.databind.JsonNode;
import com.orbit.hadoop.config.KuduProperties;
import com.orbit.hadoop.model.MutationResult;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.client.KuduSession;
import org.apache.kudu.client.KuduTable;
import org.apache.kudu.client.Operation;
import org.apache.kudu.client.OperationResponse;
import org.apache.kudu.client.PartialRow;
import org.apache.kudu.client.SessionConfiguration;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/**
 * 行写入模板：每次调用使用独立 KuduSession，手动分批刷写并逐行校验响应。
 */
public class KuduSessionTemplate {

    private static final Logger log = LoggerFactory.getLogger(KuduSessionTemplate.class);
    private static final int MAX_ROWS_PER_REQUEST = 5000;
    private static final int MAX_ROW_ERRORS = 200;

    private final KuduConnectionManager connection;
    private final KuduProperties props;

    public KuduSessionTemplate(KuduConnectionManager connection, KuduProperties props) {
        this.connection = connection;
        this.props = props;
    }

    public MutationResult apply(String tableName, String opRaw, List<Map<String, JsonNode>> rows,
                                boolean stopOnError) {
        requireWritableTable(tableName);
        if (rows == null || rows.isEmpty()) {
            throw WorkerException.badRequest("rows must not be empty");
        }
        if (rows.size() > MAX_ROWS_PER_REQUEST) {
            throw WorkerException.badRequest("a single mutation accepts at most " + MAX_ROWS_PER_REQUEST + " rows");
        }
        String op = opRaw == null ? "UPSERT" : opRaw.trim().toUpperCase(Locale.ROOT);
        if (!List.of("INSERT", "UPSERT", "UPDATE", "DELETE").contains(op)) {
            throw WorkerException.badRequest("unsupported mutation operation: " + opRaw);
        }

        KuduTable table = connection.table(tableName);
        Schema schema = table.getSchema();
        int batchSize = Math.max(1, props.getWrite().getBatchSize());
        Acc acc = new Acc();
        List<Integer> pending = new ArrayList<>(batchSize);
        KuduSession session = connection.client().newSession();
        session.setFlushMode(SessionConfiguration.FlushMode.MANUAL_FLUSH);
        session.setMutationBufferSpace(batchSize);
        session.setTimeoutMillis(connection.operationTimeoutMs());
        try {
            for (int index = 0; index < rows.size(); index++) {
                Map<String, JsonNode> values = rows.get(index);
                if (values == null) {
                    acc.fail(index, "-", "row data is null");
                    if (stopOnError) {
                        break;
                    }
                    continue;
                }
                try {
                    Operation operation = buildOperation(table, op);
                    fill(operation.getRow(), schema, values, op);
                    session.apply(operation);
                    pending.add(index);
                } catch (Exception e) {
                    acc.fail(index, keyOf(schema, values), safeMessage(e));
                    if (stopOnError) {
                        break;
                    }
                }
                if (pending.size() >= batchSize) {
                    flush(session, pending, acc);
                }
                if (stopOnError && acc.failed > 0) {
                    break;
                }
            }
            flush(session, pending, acc);
        } finally {
            try {
                session.close();
            } catch (Exception e) {
                log.warn("failed to close kudu session: {}", safeMessage(e));
            }
        }
        return new MutationResult(op, rows.size(), acc.applied, acc.failed, acc.errors);
    }

    private static void requireWritableTable(String tableName) {
        if (tableName == null || tableName.isBlank()) {
            throw WorkerException.badRequest("table must not be blank");
        }
        if (TableNameUtil.isSystemTable(tableName)) {
            throw WorkerException.badRequest("system tables are read-only");
        }
    }

    private static Operation buildOperation(KuduTable table, String op) {
        return switch (op) {
            case "INSERT" -> table.newInsert();
            case "UPDATE" -> table.newUpdate();
            case "DELETE" -> table.newDelete();
            default -> table.newUpsert();
        };
    }

    private static void fill(PartialRow row, Schema schema, Map<String, JsonNode> values, String op) {
        for (ColumnSchema key : schema.getPrimaryKeyColumns()) {
            JsonNode value = values.get(key.getName());
            if (!values.containsKey(key.getName()) || value == null || value.isNull()) {
                throw new IllegalArgumentException("missing primary key column " + key.getName());
            }
        }
        boolean isDelete = "DELETE".equals(op);
        for (Map.Entry<String, JsonNode> entry : values.entrySet()) {
            ColumnSchema column = schema.getColumn(entry.getKey());
            if (column == null) {
                throw new IllegalArgumentException("unknown column: " + entry.getKey());
            }
            if (isDelete && !column.isKey()) {
                continue;
            }
            try {
                KuduValueConverter.write(row, column, entry.getValue());
            } catch (IllegalArgumentException e) {
                throw new IllegalArgumentException("column " + column.getName() + ": " + e.getMessage(), e);
            }
        }
    }

    private static String keyOf(Schema schema, Map<String, JsonNode> values) {
        StringBuilder key = new StringBuilder("(");
        List<ColumnSchema> columns = schema.getPrimaryKeyColumns();
        for (int index = 0; index < columns.size(); index++) {
            String name = columns.get(index).getName();
            if (index > 0) {
                key.append(", ");
            }
            JsonNode value = values.get(name);
            key.append(name).append('=').append(value == null ? "null" : value.asText());
        }
        return key.append(')').toString();
    }

    private void flush(KuduSession session, List<Integer> pending, Acc acc) {
        if (pending.isEmpty()) {
            return;
        }
        List<OperationResponse> responses;
        try {
            responses = session.flush();
        } catch (Exception e) {
            WorkerException translated = KuduErrors.translate(e, "flush mutation");
            for (Integer rowIndex : pending) {
                acc.fail(rowIndex, "-", translated.getMessage());
            }
            pending.clear();
            return;
        }
        if (responses == null) {
            for (Integer rowIndex : pending) {
                acc.fail(rowIndex, "-", "Kudu returned no mutation response");
            }
            pending.clear();
            return;
        }
        for (int index = 0; index < pending.size(); index++) {
            int rowIndex = pending.get(index);
            OperationResponse response = index < responses.size() ? responses.get(index) : null;
            if (response == null) {
                acc.fail(rowIndex, "-", "Kudu returned no mutation response");
            } else if (response.hasRowError()) {
                acc.fail(rowIndex, "-", response.getRowError() == null
                        ? "mutation failed" : safeMessage(response.getRowError().toString()));
            } else {
                acc.applied++;
            }
        }
        pending.clear();
    }

    private static String safeMessage(Throwable throwable) {
        return safeMessage(throwable.getMessage(), throwable.getClass().getSimpleName());
    }

    private static String safeMessage(String message) {
        return safeMessage(message, "mutation failed");
    }

    private static String safeMessage(String message, String fallback) {
        String normalizedMessage = message == null || message.isBlank() ? fallback : message;
        String normalized = normalizedMessage.replace('\r', ' ').replace('\n', ' ').trim();
        return normalized.length() > 1000 ? normalized.substring(0, 1000) : normalized;
    }

    private static final class Acc {
        private int applied;
        private int failed;
        private final List<MutationResult.RowError> errors = new ArrayList<>();

        void fail(int rowIndex, String rowKey, String message) {
            failed++;
            if (errors.size() < MAX_ROW_ERRORS) {
                errors.add(new MutationResult.RowError(rowIndex, rowKey, message));
            }
        }
    }
}
