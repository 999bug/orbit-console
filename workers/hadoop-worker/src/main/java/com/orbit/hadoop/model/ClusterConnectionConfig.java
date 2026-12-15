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
        @JsonAlias("kerberos_krb5_conf_path") String kerberosKrb5ConfPath,
        String platform,
        @JsonAlias("default_fs") String defaultFs,
        @JsonAlias("config_path") String configPath,
        Boolean ha,
        String username,
        @JsonAlias("allowed_paths") List<String> allowedPaths,
        String address,
        Integer port,
        @JsonAlias("zk_quorum") String zkQuorum,
        @JsonAlias("zk_port") Integer zkPort,
        @JsonAlias("zk_namespace") String zkNamespace,
        @JsonAlias("hive_server_principal") String hiveServerPrincipal,
        @JsonAlias("sasl_qop") String saslQop,
        String password,
        @JsonAlias("allowed_database_prefixes") List<String> allowedDatabasePrefixes,
        @JsonAlias("config_dir") String configDir,
        @JsonAlias("zookeeper_quorum") String zookeeperQuorum,
        @JsonAlias("zookeeper_port") Integer zookeeperPort,
        @JsonAlias("znode_parent") String znodeParent,
        @JsonAlias("zookeeper_server_principal") String zookeeperServerPrincipal,
        @JsonAlias("allowed_namespaces") List<String> allowedNamespaces
) {

    /** 保留旧调用方与测试，Kerberos 默认关闭。 */
    public ClusterConnectionConfig(String masters, Integer operationTimeoutMs, Integer adminTimeoutMs,
                                   Integer connectTimeoutMs, Boolean webUiEnabled, Integer webUiPortOffset,
                                   String webUiScheme, List<String> webUiBaseUrls) {
        this(masters, operationTimeoutMs, adminTimeoutMs, connectTimeoutMs, webUiEnabled,
                webUiPortOffset, webUiScheme, webUiBaseUrls, null, null, null, null,
                null, null, null, null, null, null, null, null, null, null, null,
                null, null, null, null, null, null, null, null, null, null);
    }

    /** 保留 Kudu Kerberos 单测使用的 12 参构造器。 */
    public ClusterConnectionConfig(String masters, Integer operationTimeoutMs, Integer adminTimeoutMs,
                                   Integer connectTimeoutMs, Boolean webUiEnabled, Integer webUiPortOffset,
                                   String webUiScheme, List<String> webUiBaseUrls, Boolean kerberosEnabled,
                                   String kerberosPrincipal, String kerberosKeytabPath, String kerberosKrb5ConfPath) {
        this(masters, operationTimeoutMs, adminTimeoutMs, connectTimeoutMs, webUiEnabled,
                webUiPortOffset, webUiScheme, webUiBaseUrls, kerberosEnabled, kerberosPrincipal,
                kerberosKeytabPath, kerberosKrb5ConfPath, null, null, null, null, null, null, null, null,
                null, null, null, null, null, null, null, null, null, null, null, null, null);
    }
}
