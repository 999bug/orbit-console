package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.databind.JsonNode;

import java.util.List;
import java.util.Map;

public final class TableRequests {

    private TableRequests() {
    }

    @JsonIgnoreProperties(ignoreUnknown = true)
    public record Table(String table) {
    }

    @JsonIgnoreProperties(ignoreUnknown = true)
    public record Drop(String table, String confirm, Boolean acknowledge) {
    }

    @JsonIgnoreProperties(ignoreUnknown = true)
    public record Rename(String table, String newName) {
    }

    @JsonIgnoreProperties(ignoreUnknown = true)
    public record AddColumn(String table, ColumnDef column) {
    }

    @JsonIgnoreProperties(ignoreUnknown = true)
    public record DropColumn(String table, String column) {
    }

    @JsonIgnoreProperties(ignoreUnknown = true)
    public record Mutate(
            String table,
            String op,
            List<Map<String, JsonNode>> rows,
            Boolean stopOnError
    ) {
    }
}
