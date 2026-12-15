package com.orbit.hadoop.hbase;

import com.orbit.hadoop.model.ClusterConnectionConfig;
import com.orbit.hadoop.model.JobCluster;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.platform.PlatformProfile;
import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class HBaseConfigTest {

    @Test
    void parsesHBaseConnectionConfig() {
        ClusterConnectionConfig source = new ClusterConnectionConfig(
                null, null, null, null, null, null, null, null,
                false, null, null, null,
                "cdh6", null, null, null, null, null, null, null, null, null, null,
                null, null, null, null, "/etc/hbase/conf", "zk1,zk2", 2181, "/hbase", null,
                List.of("orbit_test"));
        HBaseConfig config = HBaseConfig.from(new JobCluster("1", "hbase", "hbase", source));
        assertEquals(PlatformProfile.CDH6, config.platform());
        assertEquals("/etc/hbase/conf", config.configDir());
        assertEquals("zk1,zk2", config.zookeeperQuorum());
        assertEquals("/hbase", config.znodeParent());
        config.requireNamespaceInScope("orbit_test");
        assertThrows(WorkerException.class, () -> config.requireNamespaceInScope("default"));
    }

    @Test
    void requiresConfigDirOrQuorumAndPlatform() {
        ClusterConnectionConfig noQuorum = new ClusterConnectionConfig(
                null, null, null, null, null, null, null, null,
                false, null, null, null,
                "apache", null, null, null, null, null, null, null, null, null, null,
                null, null, null, null, null, null, null, null, null, null);
        assertThrows(WorkerException.class, () -> HBaseConfig.from(new JobCluster("1", "h", "hbase", noQuorum)));

        ClusterConnectionConfig noPlatform = new ClusterConnectionConfig(
                null, null, null, null, null, null, null, null,
                false, null, null, null,
                null, null, null, null, null, null, null, null, null, null, null,
                null, null, null, null, null, "zk1", null, null, null, null);
        assertThrows(WorkerException.class, () -> HBaseConfig.from(new JobCluster("1", "h", "hbase", noPlatform)));
    }

    @Test
    void defaultsZNodeAndPort() {
        ClusterConnectionConfig source = new ClusterConnectionConfig(
                null, null, null, null, null, null, null, null,
                false, null, null, null,
                "cdp7", null, null, null, null, null, null, null, null, null, null,
                null, null, null, null, null, "zk1", null, null, null, null);
        HBaseConfig config = HBaseConfig.from(new JobCluster("1", "h", "hbase", source));
        assertEquals(2181, config.zookeeperPort());
        assertEquals("/hbase", config.znodeParent());
        assertTrue(config.allowedNamespaces().isEmpty());
    }
}
