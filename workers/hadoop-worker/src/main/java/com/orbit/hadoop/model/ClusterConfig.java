package com.orbit.hadoop.model;

import com.fasterxml.jackson.annotation.JsonInclude;

import java.util.List;

/**
 * 单个作业显式携带的 Kudu 集群连接配置。
 */
@JsonInclude(JsonInclude.Include.NON_NULL)
public record ClusterConfig(
        String id,
        String name,
        String masters,
        Integer operationTimeoutMs,
        Integer adminTimeoutMs,
        Integer connectTimeoutMs,
        Boolean webUiEnabled,
        Integer webUiPortOffset,
        String webUiScheme,
        List<String> webUiBaseUrls,
        Boolean kerberosEnabled,
        String kerberosPrincipal,
        String kerberosKeytabPath,
        String kerberosKrb5ConfPath
) {

    /** 保留旧调用方与测试，Kerberos 默认关闭。 */
    public ClusterConfig(String id, String name, String masters, Integer operationTimeoutMs,
                         Integer adminTimeoutMs, Integer connectTimeoutMs, Boolean webUiEnabled,
                         Integer webUiPortOffset, String webUiScheme, List<String> webUiBaseUrls) {
        this(id, name, masters, operationTimeoutMs, adminTimeoutMs, connectTimeoutMs, webUiEnabled,
                webUiPortOffset, webUiScheme, webUiBaseUrls, null, null, null, null);
    }

    public int operationTimeout(int fallback) {
        return operationTimeoutMs == null || operationTimeoutMs <= 0 ? fallback : operationTimeoutMs;
    }

    public int adminTimeout(int fallback) {
        return adminTimeoutMs == null || adminTimeoutMs <= 0 ? fallback : adminTimeoutMs;
    }

    public int connectTimeout(int fallback) {
        return connectTimeoutMs == null || connectTimeoutMs <= 0 ? fallback : connectTimeoutMs;
    }

    public boolean webUi(boolean fallback) {
        return webUiEnabled == null ? fallback : webUiEnabled;
    }

    public int webUiPortOffset(int fallback) {
        return webUiPortOffset == null || webUiPortOffset < 0 ? fallback : webUiPortOffset;
    }

    public String webUiScheme(String fallback) {
        return webUiScheme == null || webUiScheme.isBlank() ? fallback : webUiScheme;
    }

    public List<String> webUiBaseUrls(List<String> fallback) {
        return webUiBaseUrls == null ? fallback : webUiBaseUrls;
    }

    public boolean kerberos() {
        return Boolean.TRUE.equals(kerberosEnabled);
    }

    public ClusterConfig withId(String newId) {
        return new ClusterConfig(newId, name, masters, operationTimeoutMs, adminTimeoutMs, connectTimeoutMs,
                webUiEnabled, webUiPortOffset, webUiScheme, webUiBaseUrls,
                kerberosEnabled, kerberosPrincipal, kerberosKeytabPath, kerberosKrb5ConfPath);
    }
}
