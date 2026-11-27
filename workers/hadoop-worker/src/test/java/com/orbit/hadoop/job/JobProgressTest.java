package com.orbit.hadoop.job;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.model.WorkerException;
import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class JobProgressTest {

    @Test
    void snapshotsCountersAndUsesSnakeCaseJson() throws Exception {
        JobProgress progress = new JobProgress("job-1", "dispatch-1");
        progress.addProcessed(7);
        progress.addDeleted(5);
        progress.addFailed(2);
        progress.totalEstimate(10);
        progress.message("scanning");

        JsonNode json = new ObjectMapper().valueToTree(progress.snapshot());

        assertEquals("job-1", json.get("job_id").asText());
        assertEquals("dispatch-1", json.get("dispatch_token").asText());
        assertEquals(7, json.get("processed").asLong());
        assertEquals(5, json.get("deleted").asLong());
        assertEquals(2, json.get("failed").asLong());
        assertEquals(10, json.get("total_estimate").asLong());
        assertEquals("scanning", json.get("message").asText());
    }

    @Test
    void unknownEstimateIsOmittedAndCancellationUsesWorkerContract() {
        JobProgress progress = new JobProgress("job-1", "dispatch-1");
        assertNull(progress.snapshot().totalEstimate());
        assertFalse(progress.cancelRequested());
        progress.requestCancel();

        WorkerException error = assertThrows(WorkerException.class, progress::checkCanceled);

        assertEquals("JOB_CANCELED", error.getCode());
        assertTrue(progress.cancelRequested());
    }
}
