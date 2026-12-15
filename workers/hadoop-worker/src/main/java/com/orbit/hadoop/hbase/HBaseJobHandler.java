package com.orbit.hadoop.hbase;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.config.DataSourceProperties;
import com.orbit.hadoop.job.JobEnvelope;
import com.orbit.hadoop.job.JobHandler;
import com.orbit.hadoop.job.JobJson;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.job.TestRunResponse;
import com.orbit.hadoop.job.TestTargetResult;
import com.orbit.hadoop.model.JobResult;
import com.orbit.hadoop.model.WorkerError;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.model.WorkerJob;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.stereotype.Component;

@Component
public class HBaseJobHandler implements JobHandler {

    private static final Logger log = LoggerFactory.getLogger(HBaseJobHandler.class);

    private final DataSourceProperties properties;
    private final ObjectMapper mapper;

    @Autowired
    public HBaseJobHandler(DataSourceProperties properties, ObjectMapper mapper) {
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
            String operation = JobEnvelope.validate(job, "hbase");
            HBaseConfig config = HBaseConfig.from(job.payload().cluster());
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
            log.error("unexpected failure while handling HBase job {}", job == null ? null : job.id(), e);
            return JobResult.failure(new WorkerError("INTERNAL", "worker could not execute the job", false),
                    dispatchToken);
        }
    }

    private JobResult execute(String operation, HBaseConfig config, WorkerJob job, String dispatchToken,
                              JobProgress progress) {
        try (HBaseConnectionManager connection = new HBaseConnectionManager(config, properties.getHbase())) {
            HBaseService service = new HBaseService(connection, config, properties.getHbase());
            JsonNode request = JobJson.requireObject(job.payload().request());
            return switch (operation) {
                case "hbase.cluster.test" -> JobResult.success(service.probe(), dispatchToken);
                case "hbase.namespaces.list" -> JobResult.success(service.listNamespaces(), dispatchToken);
                case "hbase.namespace.create" -> JobResult.success(service.createNamespace(request), dispatchToken);
                case "hbase.namespace.delete" -> JobResult.success(service.deleteNamespace(request), dispatchToken);
                case "hbase.tables.list" -> JobResult.success(service.listTables(request), dispatchToken);
                case "hbase.table.describe" -> JobResult.success(service.describeTable(request), dispatchToken);
                case "hbase.table.create" -> JobResult.success(service.createTable(request), dispatchToken);
                case "hbase.table.drop" -> JobResult.success(service.dropTable(request), dispatchToken);
                case "hbase.table.truncate" -> JobResult.success(service.truncateTable(request), dispatchToken);
                case "hbase.rows.get" -> JobResult.success(service.getRow(request), dispatchToken);
                case "hbase.rows.scan" -> JobResult.success(service.scanRows(request, progress), dispatchToken);
                case "hbase.rows.put" -> JobResult.success(service.putRows(request, progress), dispatchToken);
                case "hbase.rows.delete" -> JobResult.success(service.deleteRow(request), dispatchToken);
                case "hbase.test.run" -> testResult(service.testRun(request, progress), dispatchToken);
                default -> throw WorkerException.unsupported("unsupported operation: " + job.operation());
            };
        }
    }

    private JobResult testResult(TestRunResponse response, String dispatchToken) {
        long failed = response.results().stream().mapToLong(TestTargetResult::failed).sum();
        if (failed == 0) {
            return JobResult.success(response, dispatchToken);
        }
        return new JobResult("failed", response,
                "TEST_PARTIAL_FAILURE: " + failed + " failure(s)", dispatchToken);
    }
}
