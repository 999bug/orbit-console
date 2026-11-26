package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.annotation.JsonNaming;

@JsonIgnoreProperties(ignoreUnknown = true)
@JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
public record WorkerJob(
        String id,
        Long clusterId,
        String operation,
        Payload payload,
        String dispatchToken,
        String expiresAt
) {

    @JsonIgnoreProperties(ignoreUnknown = true)
    public record Payload(JobCluster cluster, JsonNode request) {
    }
}
