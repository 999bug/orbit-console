package com.orbit.hadoop.job;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.config.KuduRuntime;
import com.orbit.hadoop.config.KuduRuntimeFactory;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.model.AutoCreateTableRequest;
import com.orbit.hadoop.model.AutoCreateTableResult;
import com.orbit.hadoop.model.ClusterConfig;
import com.orbit.hadoop.model.CreateTableRequest;
import com.orbit.hadoop.model.JobCluster;
import com.orbit.hadoop.model.JobResult;
import com.orbit.hadoop.model.MaintenanceRequest;
import com.orbit.hadoop.model.MaintenanceResult;
import com.orbit.hadoop.model.MutationRequest;
import com.orbit.hadoop.model.MutationResult;
import com.orbit.hadoop.model.QueryRequest;
import com.orbit.hadoop.model.TableCompareRequest;
import com.orbit.hadoop.model.TableRequests;
import com.orbit.hadoop.model.TestRunRequest;
import com.orbit.hadoop.model.TestRunResult;
import com.orbit.hadoop.model.WorkerError;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.model.WorkerJob;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.stereotype.Component;

import java.time.Clock;
import java.time.Instant;
import java.time.OffsetDateTime;
import java.time.format.DateTimeParseException;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/**
 * 作业执行边界：校验控制面下发的显式集群配置，并为每次作业创建、关闭独立运行时。
 */
@Component
public class KuduJobHandler implements JobHandler {

    private static final Logger log = LoggerFactory.getLogger(KuduJobHandler.class);
    private static final List<String> OPERATIONS = List.of(
            "kudu.cluster.test",
            "kudu.cluster.status",
            "kudu.tables.list",
            "kudu.table.describe",
            "kudu.table.query",
            "kudu.table.create",
            "kudu.table.drop",
            "kudu.tables.drop",
            "kudu.table.truncate",
            "kudu.table.rename",
            "kudu.table.columns.add",
            "kudu.table.columns.drop",
            "kudu.rows.mutate",
            "kudu.test.run",
            "kudu.tables.autocreate",
            "kudu.compare.run",
            "kudu.table.replicas"
    );

    private final KuduRuntimeFactory runtimeFactory;
    private final ObjectMapper mapper;
    private final Clock clock;

    @Autowired
    public KuduJobHandler(KuduRuntimeFactory runtimeFactory, ObjectMapper mapper) {
        this(runtimeFactory, mapper, Clock.systemUTC());
    }

    KuduJobHandler(KuduRuntimeFactory runtimeFactory, ObjectMapper mapper, Clock clock) {
        this.runtimeFactory = runtimeFactory;
        this.mapper = mapper;
        this.clock = clock;
    }

    public JobResult handle(WorkerJob job) {
        JobProgress progress = job == null || job.id() == null || job.dispatchToken() == null
                ? null : new JobProgress(job.id(), job.dispatchToken());
        return handle(job, progress);
    }

    public JobResult handle(WorkerJob job, JobProgress progress) {
        String dispatchToken = job == null ? null : job.dispatchToken();
        try {
            validateEnvelope(job);
            requireNotExpired(job.expiresAt());
            if (progress != null) {
                progress.checkCanceled();
            }
            ClusterConfig config = clusterConfig(job.payload().cluster());
            JobResult result = execute(job, config, dispatchToken, progress);
            if (progress != null && progress.cancelRequested() && !"canceled".equals(result.status())) {
                return JobResult.canceled(new WorkerError("JOB_CANCELED", "job was canceled", false), dispatchToken);
            }
            return result;
        } catch (WorkerException e) {
            if ("JOB_CANCELED".equals(e.getCode())) {
                return JobResult.canceled(e.toError(), dispatchToken);
            }
            return JobResult.failure(e.toError(), dispatchToken);
        } catch (Exception e) {
            if (progress != null && progress.cancelRequested()) {
                return JobResult.canceled(new WorkerError("JOB_CANCELED", "job was canceled", false), dispatchToken);
            }
            log.error("unexpected failure while handling job {}", job == null ? null : job.id(), e);
            return JobResult.failure(new WorkerError("INTERNAL", "worker could not execute the job", false),
                    dispatchToken);
        }
    }

    private JobResult execute(WorkerJob job, ClusterConfig config, String dispatchToken, JobProgress progress) {
        try (KuduRuntime runtime = runtimeFactory.create(config)) {
            String operation = job.operation().trim().toLowerCase(Locale.ROOT);
            return switch (operation) {
                case "kudu.cluster.test" -> {
                    var probe = runtime.probe();
                    if (probe.ok()) {
                        yield success(probe, dispatchToken);
                    }
                    String message = probe.error() == null || probe.error().isBlank()
                            ? "Kudu cluster is unavailable" : probe.error();
                    yield JobResult.failure(new WorkerError("KUDU_UNAVAILABLE", message, true), dispatchToken);
                }
                case "kudu.cluster.status" -> success(runtime.status().status(), dispatchToken);
                case "kudu.tables.list" -> success(runtime.catalog().list(), dispatchToken);
                case "kudu.table.describe" -> {
                    TableRequests.Table request = bind(job, TableRequests.Table.class, true);
                    yield success(runtime.schema().detail(requireTable(request.table())), dispatchToken);
                }
                case "kudu.table.query" -> {
                    TableRequests.Table request = bind(job, TableRequests.Table.class, true);
                    QueryRequest query = bind(job, QueryRequest.class, true);
                    yield success(runtime.rows().query(requireTable(request.table()), query, progress), dispatchToken);
                }
                case "kudu.table.create" -> {
                    CreateTableRequest request = bind(job, CreateTableRequest.class, true);
                    runtime.ddl().create(request);
                    yield success(Map.of("table", request.name().trim()), dispatchToken);
                }
                case "kudu.table.drop" -> {
                    TableRequests.Drop request = bind(job, TableRequests.Drop.class, true);
                    runtime.ddl().drop(requireTable(request.table()), request.confirm());
                    yield success(Map.of("table", request.table().trim(), "dropped", true), dispatchToken);
                }
                case "kudu.tables.drop" -> {
                    MaintenanceRequest.TablesDrop request = bind(job, MaintenanceRequest.TablesDrop.class, true);
                    yield maintenanceResult(runtime.maintenance().drop(request, progress), dispatchToken);
                }
                case "kudu.table.truncate" -> {
                    MaintenanceRequest.Truncate request = bind(job, MaintenanceRequest.Truncate.class, true);
                    yield maintenanceResult(runtime.maintenance().truncate(request, progress), dispatchToken);
                }
                case "kudu.table.rename" -> {
                    TableRequests.Rename request = bind(job, TableRequests.Rename.class, true);
                    runtime.ddl().rename(requireTable(request.table()), request.newName());
                    yield success(Map.of("table", request.table().trim(), "newName", request.newName().trim()),
                            dispatchToken);
                }
                case "kudu.table.columns.add" -> {
                    TableRequests.AddColumn request = bind(job, TableRequests.AddColumn.class, true);
                    runtime.ddl().addColumn(requireTable(request.table()), request.column());
                    yield success(Map.of("table", request.table().trim(), "column", request.column().name()),
                            dispatchToken);
                }
                case "kudu.table.columns.drop" -> {
                    TableRequests.DropColumn request = bind(job, TableRequests.DropColumn.class, true);
                    runtime.ddl().dropColumn(requireTable(request.table()), request.column());
                    yield success(Map.of("table", request.table().trim(), "column", request.column()), dispatchToken);
                }
                case "kudu.rows.mutate" -> {
                    TableRequests.Mutate request = bind(job, TableRequests.Mutate.class, true);
                    MutationResult result = runtime.rows().mutate(requireTable(request.table()),
                            new MutationRequest(request.op(), request.rows(), request.stopOnError()), progress);
                    yield mutationResult(result, dispatchToken);
                }
                case "kudu.test.run" -> {
                    TestRunRequest request = bind(job, TestRunRequest.class, true);
                    yield testResult(runtime.testActions().run(request, progress), dispatchToken);
                }
                case "kudu.tables.autocreate" -> {
                    AutoCreateTableRequest request = bind(job, AutoCreateTableRequest.class, true);
                    yield autoCreateResult(runtime.autoTables().create(request, progress), dispatchToken);
                }
                case "kudu.compare.run" -> {
                    TableCompareRequest request = bind(job, TableCompareRequest.class, true);
                    JobCluster target = requireTargetCluster(job);
                    ClusterConfig targetConfig = clusterConfig(target);
                    if (progress != null) {
                        progress.checkCanceled();
                    }
                    try (KuduRuntime right = runtimeFactory.create(targetConfig)) {
                        yield success(runtime.compare().compare(runtime.connection(), right.connection(), config,
                                targetConfig, request, progress), dispatchToken);
                    }
                }
                case "kudu.table.replicas" -> throw WorkerException.unsupported(
                        "Kudu Client 1.17.1 does not support changing table replica counts");
                default -> throw WorkerException.unsupported("unsupported operation: " + job.operation());
            };
        }
    }

    private JobResult mutationResult(MutationResult result, String dispatchToken) {
        if (result.failed() == 0) {
            return success(result, dispatchToken);
        }
        String message = result.failed() + " of " + result.requested() + " row mutations failed";
        WorkerError error = new WorkerError("MUTATION_PARTIAL_FAILURE", message, false);
        Map<String, Object> details = new LinkedHashMap<>();
        details.put("error", error);
        details.put("mutation", result);
        return new JobResult("failed", details, error.code() + ": " + message, dispatchToken);
    }

    private JobResult maintenanceResult(MaintenanceResult result, String dispatchToken) {
        if (result.failed() == 0) {
            return success(result, dispatchToken);
        }
        String message = result.failed() + " maintenance operation(s) failed";
        return new JobResult("failed", result, "MAINTENANCE_PARTIAL_FAILURE: " + message, dispatchToken);
    }

    private JobResult testResult(TestRunResult result, String dispatchToken) {
        if (result.tables().stream().allMatch(table -> table.failed() == 0)) {
            return success(result, dispatchToken);
        }
        long failed = result.tables().stream().mapToLong(table -> table.failed()).sum();
        return new JobResult("failed", result, "TEST_PARTIAL_FAILURE: " + failed + " failure(s)", dispatchToken);
    }

    private JobResult autoCreateResult(AutoCreateTableResult result, String dispatchToken) {
        if (result.failed() == 0) {
            return success(result, dispatchToken);
        }
        return new JobResult("failed", result,
                "AUTO_CREATE_PARTIAL_FAILURE: " + result.failed() + " failure(s)", dispatchToken);
    }

    private JobResult success(Object result, String dispatchToken) {
        return JobResult.success(result, dispatchToken);
    }

    private void validateEnvelope(WorkerJob job) {
        if (job == null) {
            throw WorkerException.badRequest("job must not be null");
        }
        if (job.id() == null || job.id().isBlank()) {
            throw WorkerException.badRequest("job id must not be blank");
        }
        if (job.dispatchToken() == null || job.dispatchToken().isBlank()) {
            throw WorkerException.badRequest("dispatch token must not be blank");
        }
        if (job.operation() == null || job.operation().isBlank()) {
            throw WorkerException.badRequest("operation must not be blank");
        }
        String operation = job.operation().trim().toLowerCase(Locale.ROOT);
        if (!OPERATIONS.contains(operation)) {
            throw WorkerException.unsupported("unsupported operation: " + job.operation());
        }
        if (job.payload() == null || job.payload().cluster() == null) {
            throw WorkerException.badRequest("job cluster must not be null");
        }
        JobCluster cluster = job.payload().cluster();
        if (!"kudu".equalsIgnoreCase(cluster.type())) {
            throw WorkerException.unsupported("unsupported cluster type: " + cluster.type());
        }
        if (cluster.config() == null) {
            throw WorkerException.badRequest("job cluster config must not be null");
        }
        if (job.clusterId() == null || cluster.id() == null || cluster.id().isBlank()) {
            throw WorkerException.badRequest("job and payload cluster ids are required");
        }
        if (!String.valueOf(job.clusterId()).equals(cluster.id())) {
            throw WorkerException.badRequest("job and payload cluster ids do not match");
        }
        if (cluster.config().masters() == null || cluster.config().masters().isBlank()
                || KuduConnectionManager.normalize(cluster.config().masters()).isEmpty()) {
            throw WorkerException.badRequest("Kudu masters must use host:port[,host:port] format");
        }
        if ("kudu.compare.run".equals(operation)) {
            validateTargetCluster(job.targetCluster());
        }
    }

    private static void validateTargetCluster(JobCluster cluster) {
        if (cluster == null) {
            throw WorkerException.badRequest("target_cluster is required for cross-cluster compare");
        }
        if (cluster.id() == null || cluster.id().isBlank()) {
            throw WorkerException.badRequest("target cluster id is required");
        }
        if (!"kudu".equalsIgnoreCase(cluster.type())) {
            throw WorkerException.unsupported("unsupported target cluster type: " + cluster.type());
        }
        if (cluster.config() == null) {
            throw WorkerException.badRequest("target cluster config must not be null");
        }
        if (cluster.config().masters() == null || cluster.config().masters().isBlank()
                || KuduConnectionManager.normalize(cluster.config().masters()).isEmpty()) {
            throw WorkerException.badRequest("target Kudu masters must use host:port[,host:port] format");
        }
    }

    private static JobCluster requireTargetCluster(WorkerJob job) {
        validateTargetCluster(job.targetCluster());
        return job.targetCluster();
    }

    private ClusterConfig clusterConfig(JobCluster cluster) {
        var source = cluster.config();
        String id = cluster.id();
        String name = cluster.name();
        if (name == null || name.isBlank()) {
            name = id;
        }
        return new ClusterConfig(id, name, source.masters(), source.operationTimeoutMs(),
                source.adminTimeoutMs(), source.connectTimeoutMs(), source.webUiEnabled(),
                source.webUiPortOffset(), source.webUiScheme(), source.webUiBaseUrls(),
                source.kerberosEnabled(), source.kerberosPrincipal(), source.kerberosKeytabPath(),
                source.kerberosKrb5ConfPath());
    }

    private void requireNotExpired(String expiresAt) {
        if (expiresAt == null || expiresAt.isBlank()) {
            throw WorkerException.badRequest("job expires_at is required");
        }
        Instant expiry = parseExpiry(expiresAt);
        if (!expiry.isAfter(clock.instant())) {
            throw WorkerException.conflict("JOB_EXPIRED", "job has expired and will not be executed");
        }
    }

    private static Instant parseExpiry(String value) {
        try {
            return OffsetDateTime.parse(value).toInstant();
        } catch (DateTimeParseException e) {
            return parseInstant(value);
        }
    }

    private static Instant parseInstant(String value) {
        try {
            return Instant.parse(value);
        } catch (DateTimeParseException e) {
            throw WorkerException.badRequest("job expires_at must be an RFC 3339 timestamp");
        }
    }

    private <T> T bind(WorkerJob job, Class<T> type, boolean required) {
        JsonNode request = job.payload().request();
        if (request == null || request.isNull()) {
            if (required) {
                throw WorkerException.badRequest("job request must not be null");
            }
            return null;
        }
        if (!request.isObject()) {
            throw WorkerException.badRequest("job request must be a JSON object");
        }
        return bindNested(request, job.operation(), type);
    }

    private <T> T bindNested(JsonNode node, String description, Class<T> type) {
        if (node == null || node.isNull()) {
            throw WorkerException.badRequest(description + " request must not be null");
        }
        if (!node.isObject()) {
            throw WorkerException.badRequest(description + " request must be a JSON object");
        }
        try {
            T value = mapper.convertValue(node, type);
            if (value == null) {
                throw WorkerException.badRequest(description + " request must not be null");
            }
            return value;
        } catch (WorkerException e) {
            throw e;
        } catch (IllegalArgumentException e) {
            log.debug("invalid {} request: {}", description, e.getMessage());
            throw WorkerException.badRequest("invalid " + description + " request");
        }
    }

    private static String requireTable(String table) {
        if (table == null || table.isBlank()) {
            throw WorkerException.badRequest("table must not be blank");
        }
        return table;
    }
}
