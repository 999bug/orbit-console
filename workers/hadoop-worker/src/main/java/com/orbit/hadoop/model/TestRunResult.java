package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonInclude;

import java.util.List;

@JsonInclude(JsonInclude.Include.NON_NULL)
public record TestRunResult(List<TestTableResult> tables) {

    @JsonInclude(JsonInclude.Include.NON_NULL)
    public record TestTableResult(String table, int deleted, int added, String column,
                                  int failed, String message) {
    }
}
