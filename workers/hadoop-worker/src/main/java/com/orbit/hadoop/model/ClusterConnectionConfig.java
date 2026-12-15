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
        @JsonAlias("web_ui_base_urls") List<String> webUiBaseUrls,
        @JsonAlias("kerberos_enabled") Boolean kerberosEnabled,
        @JsonAlias("kerberos_principal") String kerberosPrincipal,
        @JsonAlias("kerberos_keytab_path") String kerberosKeytabPath,
        @JsonAlias("kerberos_krb5_conf_path") String kerberosKrb5ConfPath
) {

    /** 保留旧调用方与测试，Kerberos 默认关闭。 */
    public ClusterConnectionConfig(String masters, Integer operationTimeoutMs, Integer adminTimeoutMs,
                                   Integer connectTimeoutMs, Boolean webUiEnabled, Integer webUiPortOffset,
                                   String webUiScheme, List<String> webUiBaseUrls) {
        this(masters, operationTimeoutMs, adminTimeoutMs, connectTimeoutMs, webUiEnabled,
                webUiPortOffset, webUiScheme, webUiBaseUrls, null, null, null, null);
    }
}
