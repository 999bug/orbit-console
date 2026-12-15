package com.orbit.hadoop.platform;

import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class PlatformProfileTest {

    @Test
    void parsesAllSupportedProfiles() {
        assertEquals(PlatformProfile.APACHE, PlatformProfile.parse("apache"));
        assertEquals(PlatformProfile.CDH6, PlatformProfile.parse(" CDH6 "));
        assertEquals(PlatformProfile.CDP7, PlatformProfile.parse("cdp7"));
        assertEquals(PlatformProfile.FI651, PlatformProfile.parse("FI6.5.1"));
        assertTrue(PlatformProfile.isSupported("fi6.5.1"));
        assertFalse(PlatformProfile.isSupported("cdh5"));
        assertThrows(IllegalArgumentException.class, () -> PlatformProfile.parse("cdh5"));
        assertNull(PlatformProfile.fromNullable(" "));
    }

    @Test
    void exposesPlatformSpecificDefaults() {
        assertEquals(24002, PlatformProfile.FI651.defaultHiveZookeeperPort());
        assertEquals(2181, PlatformProfile.CDP7.defaultHiveZookeeperPort());
        assertEquals("zookeeper/hadoop.hadoop.com@HADOOP.COM",
                PlatformProfile.FI651.defaultZookeeperServerPrincipal());
        assertNull(PlatformProfile.CDP7.defaultZookeeperServerPrincipal());
        assertTrue(PlatformProfile.CDH6.normalizeCdh6DescribeOutput());
        assertFalse(PlatformProfile.APACHE.normalizeCdh6DescribeOutput());
    }
}
