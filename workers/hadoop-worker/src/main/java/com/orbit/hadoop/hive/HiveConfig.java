package com.orbit.hadoop.hive;

import com.orbit.hadoop.model.ClusterConnectionConfig;
import com.orbit.hadoop.model.JobCluster;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.platform.PlatformProfile;

import java.util.ArrayList;
import java.util.List;

public record HiveConfig(
        String id,
        String name,
        PlatformProfile platform,
        String configPath,
        String address,
        int port,
        boolean ha,
        String zkQuorum,
        int zkPort,
        String zkNamespace,
        String hiveServerPrincipal,
        String saslQop,
        String username,
        String password,
        List<String> allowedDatabasePrefixes,
        boolean kerberosEnabled,
        String kerberosPrincipal,
        String kerberosKeytabPath,
        String kerberosKrb5ConfPath,
        String zookeeperServerPrincipal
) {

    public static HiveConfig from(JobCluster cluster) {
        if (cluster == null) {
            throw WorkerException.badRequest("job cluster must not be null");
        }
        if (!"hive".equalsIgnoreCase(cluster.type())) {
            throw WorkerException.unsupported("unsupported cluster type: " + cluster.type());
        }
        ClusterConnectionConfig source = cluster.config();
        if (source == null) {
            throw WorkerException.badRequest("job cluster config must not be null");
        }
        PlatformProfile platform = PlatformProfile.fromNullable(source.platform());
        if (platform == null) {
            throw WorkerException.badRequest("platform is required for Hive cluster");
        }
        String configPath = trimToNull(source.configPath());
        String address = trimToNull(source.address());
        boolean ha = Boolean.TRUE.equals(source.ha());
        String zkQuorum = trimToNull(source.zkQuorum());
        int port = source.port() == null || source.port() <= 0 ? 10000 : source.port();
        int zkPort = source.zkPort() == null || source.zkPort() <= 0
                ? platform.defaultHiveZookeeperPort() : source.zkPort();
        String zkNamespace = trimToNull(source.zkNamespace());
        if (zkNamespace == null) {
            zkNamespace = "hiveserver2";
        }
        if (ha) {
            if (zkQuorum == null && configPath == null) {
                throw WorkerException.badRequest("zk_quorum or config_path is required for Hive HA");
            }
        } else {
            if (address == null) {
                throw WorkerException.badRequest("address is required for Hive direct connection");
            }
            if (port < 1 || port > 65535) {
                throw WorkerException.badRequest("invalid Hive port");
            }
        }
        boolean kerberos = Boolean.TRUE.equals(source.kerberosEnabled());
        String principal = trimToNull(source.kerberosPrincipal());
        String keytab = trimToNull(source.kerberosKeytabPath());
        String krb5 = trimToNull(source.kerberosKrb5ConfPath());
        if (kerberos && (principal == null || keytab == null)) {
            throw WorkerException.badRequest("kerberos_principal and kerberos_keytab_path are required");
        }
        List<String> prefixes = new ArrayList<>();
        if (source.allowedDatabasePrefixes() != null) {
            for (String prefix : source.allowedDatabasePrefixes()) {
                if (prefix != null && !prefix.isBlank()) {
                    prefixes.add(prefix.trim().toLowerCase(java.util.Locale.ROOT));
                }
            }
        }
        String id = cluster.id() == null ? "" : cluster.id();
        String name = cluster.name() == null || cluster.name().isBlank() ? id : cluster.name();
        return new HiveConfig(id, name, platform, configPath, address, port, ha, zkQuorum, zkPort, zkNamespace,
                trimToNull(source.hiveServerPrincipal()), trimToNull(source.saslQop()),
                trimToNull(source.username()), source.password(), List.copyOf(prefixes),
                kerberos, principal, keytab, krb5, trimToNull(source.zookeeperServerPrincipal()));
    }

    public boolean isDatabaseInScope(String database) {
        if (allowedDatabasePrefixes.isEmpty()) {
            return true;
        }
        String value = database == null ? "" : database.trim().toLowerCase(java.util.Locale.ROOT);
        for (String prefix : allowedDatabasePrefixes) {
            if (value.startsWith(prefix)) {
                return true;
            }
        }
        return false;
    }

    public void requireDatabaseInScope(String database) {
        if (!isDatabaseInScope(database)) {
            throw WorkerException.outOfScope("Hive database is out of the configured scope: " + database);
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
