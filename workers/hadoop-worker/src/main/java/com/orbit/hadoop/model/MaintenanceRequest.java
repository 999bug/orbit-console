package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonAlias;
import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.annotation.JsonNaming;

/** Kudu 维护操作请求。 */
public final class MaintenanceRequest {

    private MaintenanceRequest() {
    }

    @JsonIgnoreProperties(ignoreUnknown = true)
    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record Truncate(String table, String confirm, Boolean acknowledge,
                           @JsonAlias("maxRows") Integer maxRows) {
    }

    @JsonIgnoreProperties(ignoreUnknown = true)
    public record TablesDrop(String mode, String value, String confirm, Boolean acknowledge) {
    }
}
