package com.orbit.hadoop.platform;

import java.util.Locale;

/**
 * 大数据平台差异集中点：Hive/HBase/HDFS 的默认端口、ZK SASL principal 与 SQL 方言差异都从这里取。
 */
public enum PlatformProfile {
    APACHE("apache"),
    CDH6("cdh6"),
    CDP7("cdp7"),
    FI651("fi6.5.1");

    private final String id;

    PlatformProfile(String id) {
        this.id = id;
    }

    public String id() {
        return id;
    }

    public static boolean isSupported(String raw) {
        return fromNullable(raw) != null;
    }

    public static PlatformProfile parse(String raw) {
        PlatformProfile profile = fromNullable(raw);
        if (profile == null) {
            throw new IllegalArgumentException("unsupported platform: " + raw);
        }
        return profile;
    }

    public static PlatformProfile fromNullable(String raw) {
        if (raw == null || raw.isBlank()) {
            return null;
        }
        String value = raw.trim().toLowerCase(Locale.ROOT);
        for (PlatformProfile profile : values()) {
            if (profile.id.equals(value)) {
                return profile;
            }
        }
        return null;
    }

    /** FusionInsight 6.5.1 的 ZooKeeper 默认使用 24002 端口，其余平台默认 2181。 */
    public int defaultHiveZookeeperPort() {
        return this == FI651 ? 24002 : 2181;
    }

    /** 仅 FusionInsight 默认注入 zookeeper.server.principal；其余平台由配置或 XML 决定。 */
    public String defaultZookeeperServerPrincipal() {
        return this == FI651 ? "zookeeper/hadoop.hadoop.com@HADOOP.COM" : null;
    }

    public boolean normalizeCdh6DescribeOutput() {
        return this == CDH6;
    }
}
