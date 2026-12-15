package com.orbit.hadoop.job;

import com.orbit.hadoop.model.JobResult;
import com.orbit.hadoop.model.WorkerJob;

public interface JobHandler {

    JobResult handle(WorkerJob job);

    JobResult handle(WorkerJob job, JobProgress progress);
}
