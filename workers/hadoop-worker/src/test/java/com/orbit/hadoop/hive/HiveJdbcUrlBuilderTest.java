package com.orbit.hadoop.hive;

import com.orbit.hadoop.model.ClusterConnectionConfig;
import com.orbit.hadoop.model.JobCluster;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.platform.PlatformProfile;
import org.junit.jupiter.api.Test;

import java.util.List;
import java.util.Map;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class HiveJdbcUrlBuilderTest {

    private static HiveConfig config(PlatformProfile platform, boolean ha, String address, int port, String quorum,
                                     int zkPort, String namespace, boolean kerberos, String hivePrincipal) {
        return new HiveConfig("1", "hive", platform, null, address, port, ha, quorum, zkPort, namespace,
                hivePrincipal, null, "hive", "secret", List.of(), kerberos,
                kerberos ? "orbit@EXAMPLE.COM" : null, kerberos ? "/etc/orbit.keytab" : null, null, null);
    }

    @Test
    void buildsDirectPlainUrl() {
        HiveConfig config = config(PlatformProfile.APACHE, false, "127.0.0.1", 10000, null, 2181,
                "hiveserver2", false, null);
        assertEquals("jdbc:hive2://127.0.0.1:10000/", HiveJdbcUrlBuilder.build(config, Map.of(), Map.of()));
    }

    @Test
    void buildsDirectKerberosUrlWithXmlPrincipalAndQop() {
        HiveConfig config = config(PlatformProfile.CDH6, false, "hive.example.test", 10000, null, 2181,
                "hiveserver2", true, null);
        String url = HiveJdbcUrlBuilder.build(config, Map.of(
                "hive.server2.authentication.kerberos.principal", "hive/_HOST@EXAMPLE.COM",
                "hive.server2.thrift.sasl.qop", "auth-conf"), Map.of());
        assertEquals("jdbc:hive2://hive.example.test:10000/;auth=KERBEROS;principal=hive/hive.example.test@EXAMPLE.COM;sasl.qop=auth-conf", url);
    }

    @Test
    void buildsHaUrlFromXmlAndHiveClientProperties() {
        HiveConfig config = config(PlatformProfile.FI651, true, null, 10000, null, 24002, "hiveserver2",
                false, null);
        String url = HiveJdbcUrlBuilder.build(config, Map.of(
                "hive.zookeeper.quorum", "zk-a,zk-b",
                "hive.zookeeper.client.port", "2181",
                "hive.server2.zookeeper.namespace", "hiveserver2"), Map.of(
                "zk.port", "24002", "zooKeeperNamespace", "custom_ns"));
        assertEquals("jdbc:hive2://zk-a:24002,zk-b:24002/;serviceDiscoveryMode=zooKeeper;zooKeeperNamespace=custom_ns", url);
    }

    @Test
    void usesFormValuesWhenNoXmlConfigProvided() {
        HiveConfig config = config(PlatformProfile.CDP7, true, null, 10000, "zk1, zk2", 2181,
                "hiveserver2", false, null);
        String url = HiveJdbcUrlBuilder.build(config, Map.of(), Map.of());
        assertEquals("jdbc:hive2://zk1:2181,zk2:2181/;serviceDiscoveryMode=zooKeeper;zooKeeperNamespace=hiveserver2", url);
    }

    @Test
    void keepsExplicitPortsInQuorum() {
        HiveConfig config = config(PlatformProfile.APACHE, true, null, 10000, "zk1:2182,zk2:2183", 2181,
                "hiveserver2", false, null);
        String url = HiveJdbcUrlBuilder.build(config, Map.of(), Map.of());
        assertEquals("jdbc:hive2://zk1:2182,zk2:2183/;serviceDiscoveryMode=zooKeeper;zooKeeperNamespace=hiveserver2", url);
    }

    @Test
    void usesExplicitServerPrincipalOverride() {
        HiveConfig config = config(PlatformProfile.CDP7, false, "hs2", 10000, null, 2181,
                "hiveserver2", true, "hive/custom@REALM");
        String url = HiveJdbcUrlBuilder.build(config, Map.of(
                "hive.server2.authentication.kerberos.principal", "hive/from-xml@REALM"), Map.of());
        assertTrue(url.contains("principal=hive/custom@REALM"));
    }

    @Test
    void rejectsKerberosWithoutPrincipal() {
        HiveConfig config = config(PlatformProfile.APACHE, false, "hs2", 10000, null, 2181,
                "hiveserver2", true, null);
        WorkerException error = assertThrows(WorkerException.class,
                () -> HiveJdbcUrlBuilder.build(config, Map.of(), Map.of()));
        assertEquals("VALIDATION_FAILED", error.getCode());
    }

    @Test
    void rejectsHaWithoutQuorum() {
        HiveConfig config = config(PlatformProfile.FI651, true, null, 10000, null, 24002,
                "hiveserver2", false, null);
        WorkerException error = assertThrows(WorkerException.class,
                () -> HiveJdbcUrlBuilder.build(config, Map.of(), Map.of()));
        assertEquals("VALIDATION_FAILED", error.getCode());
    }

    @Test
    void loadsConfigFromConnectionConfigAliases() {
        ClusterConnectionConfig source = new ClusterConnectionConfig(
                null, null, null, null, null, null, null, null,
                false, null, null, null,
                "fi6.5.1", null, null, true, null, null, null, null,
                "zk1", 24002, "hiveserver2", null, null, "pwd", List.of("orbit_test"),
                null, null, null, null, null, null);
        HiveConfig parsed = HiveConfig.from(new JobCluster("1", "hive", "hive", source));
        assertEquals(PlatformProfile.FI651, parsed.platform());
        assertTrue(parsed.ha());
        assertEquals("zk1", parsed.zkQuorum());
        assertEquals(List.of("orbit_test"), parsed.allowedDatabasePrefixes());
        assertTrue(parsed.password().equals("pwd"));
    }
}
