package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonAlias;
import com.fasterxml.jackson.annotation.JsonIgnoreProperties;

import java.util.List;

@JsonIgnoreProperties(ignoreUnknown = true)
public record ClusterConnectionConfig(
        String masters,
        @JsonAlias("operation_timeout_ms") Integer operationTimeoutMs,
        @JsonAlias("admin_timeout_ms") Integer adminTimeoutMs,
        @JsonAlias("connect_timeout_ms") Integer connectTimeoutMs,
        @JsonAlias("web_ui_enabled") Boolean webUiEnabled,
        @JsonAlias("web_ui_port_offset") Integer webUiPortOffset,
        @JsonAlias("web_ui_scheme") String webUiScheme,
        @JsonAlias("web_ui_base_urls") List<String> webUiBaseUrls
) {
}
