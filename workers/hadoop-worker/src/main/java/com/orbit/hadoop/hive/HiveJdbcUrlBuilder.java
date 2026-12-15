package com.orbit.hadoop.hive;

import com.orbit.hadoop.model.WorkerException;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/**
 * 按平台与 XML/hiveclient.properties 构造 Hive JDBC URL（直连/HA/Kerberos）。
 */
public final class HiveJdbcUrlBuilder {

    private HiveJdbcUrlBuilder() {
    }

    public static String build(HiveConfig config, Map<String, String> xmlProps, Map<String, String> clientProps) {
        StringBuilder url = new StringBuilder("jdbc:hive2://");
        if (config.ha()) {
            String quorum = firstNonBlank(effective(xmlProps, clientProps, "hive.zookeeper.quorum"), config.zkQuorum());
            if (quorum == null) {
                throw WorkerException.badRequest("hive.zookeeper.quorum is required for Hive HA");
            }
            String portText = firstNonBlank(effective(xmlProps, clientProps, "hive.zookeeper.client.port"),
                    String.valueOf(config.zkPort()));
            String namespace = firstNonBlank(
                    effective(xmlProps, clientProps, "hive.server2.zookeeper.namespace"), config.zkNamespace());
            if (namespace == null || namespace.isBlank()) {
                namespace = "hiveserver2";
            }
            List<String> hosts = new ArrayList<>();
            for (String raw : quorum.split(",")) {
                String host = raw.trim();
                if (host.isEmpty()) {
                    continue;
                }
                if (host.contains(":")) {
                    hosts.add(host);
                } else {
                    hosts.add(host + ":" + portText);
                }
            }
            if (hosts.isEmpty()) {
                throw WorkerException.badRequest("hive.zookeeper.quorum must not be empty");
            }
            url.append(String.join(",", hosts)).append("/");
            url.append(";serviceDiscoveryMode=zooKeeper;zooKeeperNamespace=").append(namespace);
        } else {
            url.append(config.address()).append(":").append(config.port()).append("/");
        }
        if (config.kerberosEnabled()) {
            String principal = firstNonBlank(config.hiveServerPrincipal(),
                    effective(xmlProps, clientProps, "hive.server2.authentication.kerberos.principal"));
            if (principal == null) {
                throw WorkerException.badRequest("hive server principal is required for Kerberos");
            }
            if (!config.ha() && principal.contains("_HOST")) {
                String host = config.address();
                int colon = host.indexOf(':');
                if (colon >= 0) {
                    host = host.substring(0, colon);
                }
                principal = principal.replace("_HOST", host);
            }
            String qop = firstNonBlank(effective(xmlProps, clientProps, "hive.server2.thrift.sasl.qop"), config.saslQop());
            url.append(";auth=KERBEROS;principal=").append(principal);
            if (qop != null) {
                url.append(";sasl.qop=").append(qop.toLowerCase(Locale.ROOT));
            }
        }
        return url.toString();
    }

    private static String effective(Map<String, String> xmlProps, Map<String, String> clientProps, String key) {
        if (clientProps != null) {
            String mapped = mapClientKey(key);
            if (mapped != null) {
                String value = clientProps.get(mapped);
                if (value != null && !value.isBlank()) {
                    return value.trim();
                }
            }
            String direct = clientProps.get(key);
            if (direct != null && !direct.isBlank()) {
                return direct.trim();
            }
        }
        if (xmlProps != null) {
            String value = xmlProps.get(key);
            if (value != null && !value.isBlank()) {
                return value.trim();
            }
        }
        return null;
    }

    private static String mapClientKey(String key) {
        return switch (key) {
            case "hive.zookeeper.quorum" -> "zk.quorum";
            case "hive.zookeeper.client.port" -> "zk.port";
            case "hive.server2.zookeeper.namespace" -> "zooKeeperNamespace";
            default -> null;
        };
    }

    private static String firstNonBlank(String first, String second) {
        if (first != null && !first.isBlank()) {
            return first.trim();
        }
        if (second != null && !second.isBlank()) {
            return second.trim();
        }
        return null;
    }
}
