package com.orbit.hadoop.config;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.model.ClusterConfig;
import org.springframework.stereotype.Component;

@Component
public class KuduRuntimeFactory {

    private final KuduProperties props;
    private final ObjectMapper mapper;

    public KuduRuntimeFactory(KuduProperties props, ObjectMapper mapper) {
        this.props = props;
        this.mapper = mapper;
    }

    public KuduRuntime create(ClusterConfig config) {
        return new KuduRuntime(config, props, mapper);
    }
}
