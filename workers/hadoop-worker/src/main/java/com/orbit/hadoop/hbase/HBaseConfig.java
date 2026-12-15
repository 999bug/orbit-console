package com.orbit.hadoop.hbase;

import com.orbit.hadoop.model.ClusterConnectionConfig;
import com.orbit.hadoop.model.JobCluster;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.platform.PlatformProfile;

import java.util.ArrayList;
import java.util.List;

public record HBaseConfig(
        String id,
        String name,
        PlatformProfile platform,
        String configDir,
        String zookeeperQuorum,
        int zookeeperPort,
        String znodeParent,
        String zookeeperServerPrincipal,
        List<String> allowedNamespaces,
        boolean kerberosEnabled,
        String kerberosPrincipal,
        String kerberosKeytabPath,
        String kerberosKrb5ConfPath
) {

    public static HBaseConfig from(JobCluster cluster) {
        if (cluster == null) {
            throw WorkerException.badRequest("job cluster must not be null");
        }
        if (!"hbase".equalsIgnoreCase(cluster.type())) {
            throw WorkerException.unsupported("unsupported cluster type: " + cluster.type());
        }
        ClusterConnectionConfig source = cluster.config();
        if (source == null) {
            throw WorkerException.badRequest("job cluster config must not be null");
        }
        PlatformProfile platform = PlatformProfile.fromNullable(source.platform());
        if (platform == null) {
            throw WorkerException.badRequest("platform is required for HBase cluster");
        }
        String configDir = trimToNull(source.configDir());
        String quorum = trimToNull(source.zookeeperQuorum());
        if (configDir == null && quorum == null) {
            throw WorkerException.badRequest("config_dir or zookeeper_quorum is required for HBase");
        }
        int port = source.zookeeperPort() == null || source.zookeeperPort() <= 0 ? 2181 : source.zookeeperPort();
        String znode = trimToNull(source.znodeParent());
        if (znode == null) {
            znode = "/hbase";
        }
        boolean kerberos = Boolean.TRUE.equals(source.kerberosEnabled());
        String principal = trimToNull(source.kerberosPrincipal());
        String keytab = trimToNull(source.kerberosKeytabPath());
        String krb5 = trimToNull(source.kerberosKrb5ConfPath());
        if (kerberos && (principal == null || keytab == null)) {
            throw WorkerException.badRequest("kerberos_principal and kerberos_keytab_path are required");
        }
        List<String> namespaces = new ArrayList<>();
        if (source.allowedNamespaces() != null) {
            for (String namespace : source.allowedNamespaces()) {
                if (namespace != null && !namespace.isBlank()) {
                    namespaces.add(namespace.trim());
                }
            }
        }
        String id = cluster.id() == null ? "" : cluster.id();
        String name = cluster.name() == null || cluster.name().isBlank() ? id : cluster.name();
        return new HBaseConfig(id, name, platform, configDir, quorum, port, znode,
                trimToNull(source.zookeeperServerPrincipal()), List.copyOf(namespaces),
                kerberos, principal, keytab, krb5);
    }

    public boolean isNamespaceInScope(String namespace) {
        if (allowedNamespaces.isEmpty()) {
            return true;
        }
        for (String allowed : allowedNamespaces) {
            if (allowed.equals(namespace)) {
                return true;
            }
        }
        return false;
    }

    public void requireNamespaceInScope(String namespace) {
        if (!isNamespaceInScope(namespace)) {
            throw WorkerException.outOfScope("HBase namespace is out of the configured scope: " + namespace);
        }
    }

    private static String trimToNull(String value) {
        if (value == null) {
            return null;
        }
        String trimmed = value.trim();
        return trimmed.isEmpty() ? null : trimmed;
    }
}
