package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;

@JsonIgnoreProperties(ignoreUnknown = true)
public record JobCluster(String id, String name, String type, ClusterConnectionConfig config) {
}
