package com.orbit.hadoop.hive;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.config.DataSourceProperties;
import com.orbit.hadoop.job.JobEnvelope;
import com.orbit.hadoop.job.JobHandler;
import com.orbit.hadoop.job.JobJson;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.job.TestRunResponse;
import com.orbit.hadoop.model.JobResult;
import com.orbit.hadoop.model.WorkerError;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.model.WorkerJob;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.stereotype.Component;

@Component
public class HiveJobHandler implements JobHandler {

    private static final Logger log = LoggerFactory.getLogger(HiveJobHandler.class);

    private final DataSourceProperties properties;
    private final ObjectMapper mapper;

    @Autowired
    public HiveJobHandler(DataSourceProperties properties, ObjectMapper mapper) {
        this.properties = properties;
        this.mapper = mapper;
    }

    @Override
    public JobResult handle(WorkerJob job) {
        JobProgress progress = job == null || job.id() == null || job.dispatchToken() == null
                ? null : new JobProgress(job.id(), job.dispatchToken());
        return handle(job, progress);
    }

    @Override
    public JobResult handle(WorkerJob job, JobProgress progress) {
        String dispatchToken = job == null ? null : job.dispatchToken();
        try {
            String operation = JobEnvelope.validate(job, "hive");
            HiveConfig config = HiveConfig.from(job.payload().cluster());
            if (progress != null) {
                progress.checkCanceled();
            }
            JobResult result = execute(operation, config, job, dispatchToken, progress);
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
            log.error("unexpected failure while handling Hive job {}", job == null ? null : job.id(), e);
            return JobResult.failure(new WorkerError("INTERNAL", "worker could not execute the job", false),
                    dispatchToken);
        }
    }

    private JobResult execute(String operation, HiveConfig config, WorkerJob job, String dispatchToken,
                              JobProgress progress) {
        try (HiveConnectionManager connection = new HiveConnectionManager(config)) {
            HiveService service = new HiveService(connection, config, properties.getHive());
            JsonNode request = JobJson.requireObject(job.payload().request());
            return switch (operation) {
                case "hive.cluster.test" -> JobResult.success(service.probe(), dispatchToken);
                case "hive.databases.list" -> JobResult.success(service.listDatabases(), dispatchToken);
                case "hive.database.create" -> JobResult.success(service.createDatabase(request), dispatchToken);
                case "hive.database.drop" -> JobResult.success(service.dropDatabase(request), dispatchToken);
                case "hive.tables.list" -> JobResult.success(service.listTables(request), dispatchToken);
                case "hive.table.describe" -> JobResult.success(service.describeTable(request), dispatchToken);
                case "hive.table.query" -> JobResult.success(service.queryTable(request), dispatchToken);
                case "hive.sql.readonly" -> JobResult.success(service.readOnlyQuery(request), dispatchToken);
                case "hive.table.create" -> JobResult.success(service.createTable(request), dispatchToken);
                case "hive.table.drop" -> JobResult.success(service.dropTable(request), dispatchToken);
                case "hive.table.rename" -> JobResult.success(service.renameTable(request), dispatchToken);
                case "hive.table.columns.add" -> JobResult.success(service.addColumn(request), dispatchToken);
                case "hive.partitions.list" -> JobResult.success(service.listPartitions(request), dispatchToken);
                case "hive.partition.add" -> JobResult.success(service.addPartition(request), dispatchToken);
                case "hive.partition.drop" -> JobResult.success(service.dropPartition(request), dispatchToken);
                case "hive.rows.insert" -> JobResult.success(service.insertRows(request), dispatchToken);
                case "hive.table.truncate" -> JobResult.success(service.truncateTable(request), dispatchToken);
                case "hive.test.run" -> testResult(service.testRun(request, progress), dispatchToken);
                default -> throw WorkerException.unsupported("unsupported operation: " + job.operation());
            };
        }
    }

    private JobResult testResult(TestRunResponse response, String dispatchToken) {
        long failed = response.results().stream().mapToLong(com.orbit.hadoop.job.TestTargetResult::failed).sum();
        if (failed == 0) {
            return JobResult.success(response, dispatchToken);
        }
        return new JobResult("failed", response,
                "TEST_PARTIAL_FAILURE: " + failed + " failure(s)", dispatchToken);
    }
}
