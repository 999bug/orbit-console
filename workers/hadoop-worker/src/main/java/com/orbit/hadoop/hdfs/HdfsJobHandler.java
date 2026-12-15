package com.orbit.hadoop.hdfs;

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
public class HdfsJobHandler implements JobHandler {

    private static final Logger log = LoggerFactory.getLogger(HdfsJobHandler.class);

    private final DataSourceProperties properties;
    private final ObjectMapper mapper;

    @Autowired
    public HdfsJobHandler(DataSourceProperties properties, ObjectMapper mapper) {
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
            String operation = JobEnvelope.validate(job, "hdfs");
            HdfsConfig config = HdfsConfig.from(job.payload().cluster());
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
            log.error("unexpected failure while handling HDFS job {}", job == null ? null : job.id(), e);
            return JobResult.failure(new WorkerError("INTERNAL", "worker could not execute the job", false),
                    dispatchToken);
        }
    }

    private JobResult execute(String operation, HdfsConfig config, WorkerJob job, String dispatchToken,
                              JobProgress progress) {
        try (HdfsConnectionManager connection = new HdfsConnectionManager(config)) {
            HdfsService service = new HdfsService(connection, config, properties.getHdfs());
            JsonNode request = JobJson.requireObject(job.payload().request());
            return switch (operation) {
                case "hdfs.cluster.test" -> JobResult.success(service.probe(), dispatchToken);
                case "hdfs.fs.list" -> JobResult.success(service.list(request, progress), dispatchToken);
                case "hdfs.fs.stat" -> JobResult.success(service.stat(request), dispatchToken);
                case "hdfs.fs.mkdir" -> JobResult.success(service.mkdir(request), dispatchToken);
                case "hdfs.fs.write" -> JobResult.success(service.write(request, progress), dispatchToken);
                case "hdfs.fs.read" -> JobResult.success(service.read(request), dispatchToken);
                case "hdfs.fs.rename" -> JobResult.success(service.rename(request), dispatchToken);
                case "hdfs.fs.delete" -> JobResult.success(service.delete(request, progress), dispatchToken);
                case "hdfs.test.run" -> testResult(service.testRun(request, progress), dispatchToken);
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
