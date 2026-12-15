package com.orbit.hadoop.job;

import com.orbit.hadoop.hbase.HBaseJobHandler;
import com.orbit.hadoop.hdfs.HdfsJobHandler;
import com.orbit.hadoop.hive.HiveJobHandler;
import com.orbit.hadoop.model.JobResult;
import com.orbit.hadoop.model.WorkerJob;
import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

class JobRouterTest {

    private static WorkerJob job(String operation) {
        return new WorkerJob("job-1", 1L, operation, null, "dispatch-1", "2099-01-01T00:00:00Z");
    }

    @Test
    void routesByOperationPrefix() {
        KuduJobHandler kudu = mock(KuduJobHandler.class);
        HdfsJobHandler hdfs = mock(HdfsJobHandler.class);
        HiveJobHandler hive = mock(HiveJobHandler.class);
        HBaseJobHandler hbase = mock(HBaseJobHandler.class);
        JobResult success = JobResult.success("ok", "dispatch-1");
        when(kudu.handle(any(WorkerJob.class), any(JobProgress.class))).thenReturn(success);
        when(hdfs.handle(any(WorkerJob.class), any(JobProgress.class))).thenReturn(success);
        when(hive.handle(any(WorkerJob.class), any(JobProgress.class))).thenReturn(success);
        when(hbase.handle(any(WorkerJob.class), any(JobProgress.class))).thenReturn(success);
        JobRouter router = new JobRouter(kudu, hdfs, hive, hbase);

        assertEquals(success, router.handle(job("kudu.tables.list"), new JobProgress("job-1", "dispatch-1")));
        assertEquals(success, router.handle(job("hdfs.fs.list"), new JobProgress("job-1", "dispatch-1")));
        assertEquals(success, router.handle(job("hive.tables.list"), new JobProgress("job-1", "dispatch-1")));
        assertEquals(success, router.handle(job("hbase.rows.scan"), new JobProgress("job-1", "dispatch-1")));
        verify(kudu).handle(any(WorkerJob.class), any(JobProgress.class));
        verify(hdfs).handle(any(WorkerJob.class), any(JobProgress.class));
        verify(hive).handle(any(WorkerJob.class), any(JobProgress.class));
        verify(hbase).handle(any(WorkerJob.class), any(JobProgress.class));
    }

    @Test
    void rejectsUnknownOperationAndMissingJob() {
        JobRouter router = new JobRouter(mock(KuduJobHandler.class), mock(HdfsJobHandler.class),
                mock(HiveJobHandler.class), mock(HBaseJobHandler.class));
        JobResult unknown = router.handle(job("spark.submit"), null);
        assertEquals("failed", unknown.status());
        JobResult missing = router.handle(null, null);
        assertEquals("failed", missing.status());
    }
}
