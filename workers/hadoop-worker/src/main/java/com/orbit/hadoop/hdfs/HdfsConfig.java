package com.orbit.hadoop.hdfs;

import com.fasterxml.jackson.databind.JsonNode;
import com.orbit.hadoop.job.JobJson;
import com.orbit.hadoop.model.ClusterConnectionConfig;
import com.orbit.hadoop.model.JobCluster;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.platform.PlatformProfile;

import java.util.ArrayList;
import java.util.List;

public record HdfsConfig(
        String id,
        String name,
        PlatformProfile platform,
        String defaultFs,
        String configPath,
        String username,
        List<String> allowedPaths,
        boolean kerberosEnabled,
        String kerberosPrincipal,
        String kerberosKeytabPath,
        String kerberosKrb5ConfPath
) {

    public static HdfsConfig from(JobCluster cluster) {
        if (cluster == null) {
            throw WorkerException.badRequest("job cluster must not be null");
        }
        if (!"hdfs".equalsIgnoreCase(cluster.type())) {
            throw WorkerException.unsupported("unsupported cluster type: " + cluster.type());
        }
        ClusterConnectionConfig source = cluster.config();
        if (source == null) {
            throw WorkerException.badRequest("job cluster config must not be null");
        }
        PlatformProfile platform = PlatformProfile.fromNullable(source.platform());
        if (platform == null) {
            throw WorkerException.badRequest("platform is required for HDFS cluster");
        }
        String defaultFs = trimToEmpty(source.defaultFs());
        String configPath = trimToEmpty(source.configPath());
        if (defaultFs.isEmpty() && configPath.isEmpty()) {
            throw WorkerException.badRequest("default_fs or config_path is required for HDFS");
        }
        boolean kerberos = Boolean.TRUE.equals(source.kerberosEnabled());
        String principal = trimToNull(source.kerberosPrincipal());
        String keytab = trimToNull(source.kerberosKeytabPath());
        String krb5 = trimToNull(source.kerberosKrb5ConfPath());
        if (kerberos) {
            if (principal == null || keytab == null) {
                throw WorkerException.badRequest("kerberos_principal and kerberos_keytab_path are required");
            }
        }
        List<String> allowed = new ArrayList<>();
        if (source.allowedPaths() != null) {
            for (String raw : source.allowedPaths()) {
                String normalized = HdfsPathGuard.normalize(raw, false);
                if (!allowed.contains(normalized)) {
                    allowed.add(normalized);
                }
            }
        }
        String id = cluster.id() == null ? "" : cluster.id();
        String name = cluster.name() == null || cluster.name().isBlank() ? id : cluster.name();
        String username = trimToNull(source.username());
        return new HdfsConfig(id, name, platform, defaultFs, configPath, username == null ? "hdfs" : username,
                List.copyOf(allowed), kerberos, principal, keytab, krb5);
    }

    private static String trimToEmpty(String value) {
        return value == null ? "" : value.trim();
    }

    private static String trimToNull(String value) {
        if (value == null) {
            return null;
        }
        String trimmed = value.trim();
        return trimmed.isEmpty() ? null : trimmed;
    }
}
