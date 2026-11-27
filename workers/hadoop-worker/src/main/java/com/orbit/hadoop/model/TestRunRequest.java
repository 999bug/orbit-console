package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;

import java.util.List;

@JsonIgnoreProperties(ignoreUnknown = true)
public record TestRunRequest(List<String> tables, TestActionSpec actions) {
}
