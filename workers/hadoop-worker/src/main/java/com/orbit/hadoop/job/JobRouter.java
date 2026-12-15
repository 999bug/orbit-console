package com.orbit.hadoop.job;

import com.orbit.hadoop.hbase.HBaseJobHandler;
import com.orbit.hadoop.hdfs.HdfsJobHandler;
import com.orbit.hadoop.hive.HiveJobHandler;
import com.orbit.hadoop.model.JobResult;
import com.orbit.hadoop.model.WorkerError;
import com.orbit.hadoop.model.WorkerJob;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.context.annotation.Primary;
import org.springframework.stereotype.Component;

import java.util.Locale;

/**
 * 按 operation 前缀把作业分派给各数据源 Handler，保持 Kudu 现有协议不变。
 */
@Primary
@Component
public class JobRouter implements JobHandler {

    private final KuduJobHandler kuduHandler;
    private final HdfsJobHandler hdfsHandler;
    private final HiveJobHandler hiveHandler;
    private final HBaseJobHandler hbaseHandler;

    @Autowired
    public JobRouter(KuduJobHandler kuduHandler, HdfsJobHandler hdfsHandler,
                     HiveJobHandler hiveHandler, HBaseJobHandler hbaseHandler) {
        this.kuduHandler = kuduHandler;
        this.hdfsHandler = hdfsHandler;
        this.hiveHandler = hiveHandler;
        this.hbaseHandler = hbaseHandler;
    }

    @Override
    public JobResult handle(WorkerJob job) {
        return route(job, job == null || job.id() == null || job.dispatchToken() == null
                ? null : new JobProgress(job.id(), job.dispatchToken()));
    }

    @Override
    public JobResult handle(WorkerJob job, JobProgress progress) {
        return route(job, progress);
    }

    private JobResult route(WorkerJob job, JobProgress progress) {
        if (job == null || job.operation() == null) {
            return JobResult.failure(new WorkerError("VALIDATION_FAILED", "job operation is required", false),
                    job == null ? null : job.dispatchToken());
        }
        String operation = job.operation().trim().toLowerCase(Locale.ROOT);
        JobHandler handler;
        if (operation.startsWith("kudu.")) {
            handler = kuduHandler;
        } else if (operation.startsWith("hdfs.")) {
            handler = hdfsHandler;
        } else if (operation.startsWith("hive.")) {
            handler = hiveHandler;
        } else if (operation.startsWith("hbase.")) {
            handler = hbaseHandler;
        } else {
            return JobResult.failure(new WorkerError("UNSUPPORTED", "unsupported operation: " + job.operation(), false),
                    job.dispatchToken());
        }
        return progress == null ? handler.handle(job) : handler.handle(job, progress);
    }
}
