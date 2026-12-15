package com.orbit.hadoop.hdfs;

import com.orbit.hadoop.model.ClusterConnectionConfig;
import com.orbit.hadoop.model.JobCluster;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.platform.PlatformProfile;
import org.apache.hadoop.fs.Path;
import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

class HdfsPathGuardTest {

    private static HdfsConfig config(List<String> allowed) {
        return new HdfsConfig("1", "hdfs", PlatformProfile.APACHE, "hdfs://nn:8020", null, "hdfs",
                allowed, false, null, null, null);
    }

    @Test
    void normalizesAbsolutePaths() {
        assertEquals("/backup-test", HdfsPathGuard.normalize("/backup-test/", false));
        assertEquals("/backup-test/a.txt", HdfsPathGuard.normalize("/backup-test//a.txt", false));
        assertEquals("/", HdfsPathGuard.normalize("/", true));
        assertEquals("/hbase", HdfsPathGuard.normalize("hdfs://10.1.135.135:8020/hbase", false));
        assertEquals("/", HdfsPathGuard.normalize("hdfs://10.1.135.135:8020/", true));
        assertEquals("/hbase", HdfsService.canonicalPath(new Path("hdfs://10.1.135.135:8020/hbase")));
    }

    @Test
    void rejectsRelativeTraversalAndRootWhenNotAllowed() {
        for (String bad : new String[]{"", "relative", "/a/../b", "/./a", "/a\u0001", "/", "http://host/a", "hdfs://host"}) {
            assertThrows(WorkerException.class, () -> HdfsPathGuard.normalize(bad, false), bad);
        }
        assertThrows(WorkerException.class, () -> HdfsPathGuard.normalize("/", false));
    }

    @Test
    void enforcesAllowedScope() {
        HdfsConfig config = config(List.of("/backup-test"));
        HdfsPathGuard.requireInScope(config, "/backup-test");
        HdfsPathGuard.requireInScope(config, "/backup-test/a/b");
        assertThrows(WorkerException.class, () -> HdfsPathGuard.requireInScope(config, "/backup-test2/a"));
        assertThrows(WorkerException.class, () -> HdfsPathGuard.requireInScope(config, "/other"));
        HdfsConfig unrestricted = config(List.of());
        HdfsPathGuard.requireInScope(unrestricted, "/anything");
    }

    @Test
    void protectsRootAndAllowedRootFromDeleteOrRename() {
        HdfsConfig config = config(List.of("/backup-test"));
        assertThrows(WorkerException.class, () -> HdfsPathGuard.requireNotProtectedRoot(config, "/"));
        assertThrows(WorkerException.class, () -> HdfsPathGuard.requireNotProtectedRoot(config, "/backup-test"));
        HdfsPathGuard.requireNotProtectedRoot(config, "/backup-test/a");
    }

    @Test
    void parsesConfigAndAliases() {
        ClusterConnectionConfig source = new ClusterConnectionConfig(
                null, null, null, null, null, null, null, null,
                false, null, null, null,
                "cdp7", "hdfs://cluster", "/etc/hadoop/conf", false, "backup_user",
                List.of("/backup-test/"), null, null, null, null, null,
                null, null, null, null, null, null, null, null, null, null);
        HdfsConfig parsed = HdfsConfig.from(new JobCluster("1", "hdfs", "hdfs", source));
        assertEquals(PlatformProfile.CDP7, parsed.platform());
        assertEquals("hdfs://cluster", parsed.defaultFs());
        assertEquals("backup_user", parsed.username());
        assertEquals(List.of("/backup-test"), parsed.allowedPaths());
        assertThrows(WorkerException.class, () -> HdfsPathGuard.requireInScope(parsed, "/elsewhere"));
    }
}
