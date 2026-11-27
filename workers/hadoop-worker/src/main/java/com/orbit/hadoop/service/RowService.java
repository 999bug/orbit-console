package com.orbit.hadoop.service;

import com.orbit.hadoop.config.KuduProperties;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.kudu.KuduErrors;
import com.orbit.hadoop.kudu.KuduSessionTemplate;
import com.orbit.hadoop.kudu.KuduValueConverter;
import com.orbit.hadoop.kudu.PredicateBuilder;
import com.orbit.hadoop.kudu.SchemaMapper;
import com.orbit.hadoop.kudu.TableNameUtil;
import com.orbit.hadoop.model.ColumnDef;
import com.orbit.hadoop.model.FilterSpec;
import com.orbit.hadoop.model.MutationRequest;
import com.orbit.hadoop.model.MutationResult;
import com.orbit.hadoop.model.QueryRequest;
import com.orbit.hadoop.model.QueryResponse;
import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.ColumnSchema;
import org.apache.kudu.Schema;
import org.apache.kudu.client.AsyncKuduScanner;
import org.apache.kudu.client.KuduScanner;
import org.apache.kudu.client.KuduTable;
import org.apache.kudu.client.RowResult;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

/**
 * 行级查询与写入。查询使用有上限的 offset 扫描，不依赖 Kudu 不保证的全局顺序。
 */
public class RowService {

    private static final Logger log = LoggerFactory.getLogger(RowService.class);

    private final KuduConnectionManager connection;
    private final KuduSessionTemplate sessionTemplate;
    private final KuduProperties props;

    public RowService(KuduConnectionManager connection, KuduSessionTemplate sessionTemplate, KuduProperties props) {
        this.connection = connection;
        this.sessionTemplate = sessionTemplate;
        this.props = props;
    }

    public QueryResponse query(String tableName, QueryRequest request) {
        return query(tableName, request, null);
    }

    public QueryResponse query(String tableName, QueryRequest request, JobProgress progress) {
        requireTable(tableName);
        if (progress != null) {
            progress.checkCanceled();
        }
        long started = System.currentTimeMillis();
        KuduTable table = connection.table(tableName);
        Schema schema = table.getSchema();

        int limit = request == null || request.limit() == null
                ? props.getQuery().getDefaultLimit() : request.limit();
        if (limit < 1 || limit > props.getQuery().getMaxLimit()) {
            throw WorkerException.badRequest("limit must be in 1.." + props.getQuery().getMaxLimit());
        }
        int offset = request == null || request.offset() == null ? 0 : request.offset();
        if (offset < 0) {
            throw WorkerException.badRequest("offset must not be negative");
        }
        if (offset > props.getQuery().getMaxOffset()) {
            throw WorkerException.badRequest("offset must not exceed " + props.getQuery().getMaxOffset());
        }

        List<FilterSpec> filters = request == null ? List.of() : request.filters();
        PredicateBuilder.Plan plan = PredicateBuilder.build(schema, filters);
        List<String> projection = resolveProjection(schema, request == null ? null : request.columns(), plan);
        long scanLimit;
        if (plan.clientFiltered()) {
            scanLimit = props.getQuery().getMaxScanRows();
        } else {
            scanLimit = (long) offset + limit + 1;
            if (scanLimit > props.getQuery().getMaxScanRows()) {
                throw WorkerException.badRequest("offset + limit exceeds the scan row limit");
            }
        }

        List<Map<String, Object>> rows = new ArrayList<>(limit);
        int skipped = 0;
        int scanned = 0;
        boolean hasNext = false;
        boolean truncated = false;
        KuduScanner scanner = null;
        try {
            var builder = connection.client().newScannerBuilder(table)
                    .setProjectedColumnNames(projection)
                    .cacheBlocks(false)
                    .batchSizeBytes(props.getQuery().getBatchBytes())
                    .readMode(AsyncKuduScanner.ReadMode.READ_LATEST)
                    .scanRequestTimeout(connection.operationTimeoutMs())
                    .limit(scanLimit);
            for (var predicate : plan.predicates()) {
                builder.addPredicate(predicate);
            }
            scanner = builder.build();

            outer:
            while (scanner.hasMoreRows()) {
                if (progress != null) {
                    progress.checkCanceled();
                }
                for (RowResult row : scanner.nextRows()) {
                    if (progress != null) {
                        progress.checkCanceled();
                    }
                    scanned++;
                    progressRow(progress);
                    Map<String, Object> values = toMap(row, schema, projection);
                    if (!PredicateBuilder.matches(plan.clientFilters(), schema, values)) {
                        continue;
                    }
                    if (skipped < offset) {
                        skipped++;
                        continue;
                    }
                    if (rows.size() < limit) {
                        rows.add(values);
                    } else {
                        hasNext = true;
                        break outer;
                    }
                    if (scanned >= props.getQuery().getMaxScanRows()) {
                        truncated = true;
                        break outer;
                    }
                }
                if (scanned >= props.getQuery().getMaxScanRows()) {
                    truncated = scanner.hasMoreRows();
                    break;
                }
            }
        } catch (Exception e) {
            throw KuduErrors.translate(e, "query table " + tableName);
        } finally {
            if (scanner != null) {
                try {
                    scanner.close();
                } catch (Exception e) {
                    log.debug("failed to close kudu scanner: {}", e.getMessage());
                }
            }
        }

        List<ColumnDef> columns = new ArrayList<>();
        for (String name : projection) {
            columns.add(SchemaMapper.toDef(schema.getColumn(name)));
        }
        return new QueryResponse(columns, rows, limit, offset, rows.size(), hasNext, scanned,
                plan.clientFiltered(), System.currentTimeMillis() - started, truncated);
    }

    public MutationResult mutate(String tableName, MutationRequest request) {
        return mutate(tableName, request, null);
    }

    public MutationResult mutate(String tableName, MutationRequest request, JobProgress progress) {
        requireTable(tableName);
        if (TableNameUtil.isSystemTable(tableName)) {
            throw WorkerException.badRequest("system tables are read-only");
        }
        if (request == null) {
            throw WorkerException.badRequest("mutation request must not be null");
        }
        boolean stopOnError = Boolean.TRUE.equals(request.stopOnError());
        MutationResult result = sessionTemplate.apply(tableName, request.op(), request.rows(), stopOnError, progress);
        if (progress != null) {
            progress.addProcessed(result.requested());
            progress.addDeleted(result.applied());
            progress.addFailed(result.failed());
        }
        return result;
    }

    private static void progressRow(JobProgress progress) {
        if (progress != null) {
            progress.addProcessed(1);
        }
    }

    private static void requireTable(String tableName) {
        if (tableName == null || tableName.isBlank()) {
            throw WorkerException.badRequest("table must not be blank");
        }
    }

    private static List<String> resolveProjection(Schema schema, List<String> requested,
                                                  PredicateBuilder.Plan plan) {
        Set<String> columns = new LinkedHashSet<>();
        if (requested == null || requested.isEmpty()) {
            schema.getColumns().forEach(column -> columns.add(column.getName()));
        } else {
            for (String name : requested) {
                if (name == null || name.isBlank()) {
                    continue;
                }
                if (schema.getColumn(name) == null) {
                    throw WorkerException.badRequest("column does not exist: " + name);
                }
                columns.add(name);
            }
            if (columns.isEmpty()) {
                schema.getColumns().forEach(column -> columns.add(column.getName()));
            }
            for (PredicateBuilder.ClientFilter filter : plan.clientFilters()) {
                columns.add(filter.column());
            }
        }
        return new ArrayList<>(columns);
    }

    private static Map<String, Object> toMap(RowResult row, Schema schema, List<String> projection) {
        Map<String, Object> values = new LinkedHashMap<>();
        for (String name : projection) {
            ColumnSchema column = schema.getColumn(name);
            if (column != null) {
                values.put(name, KuduValueConverter.read(row, column));
            }
        }
        return values;
    }
}
