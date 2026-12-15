package com.orbit.hadoop.config;

import com.orbit.hadoop.platform.PlatformProfile;

import java.io.IOException;
import java.io.InputStream;
import java.util.Properties;

/**
 * 读取 Maven profile 写入的 profile.properties，未设置时按 apache 处理。
 */
public final class ProfileConfig {

    private static final String RESOURCE = "profile.properties";
    private static final String DEFAULT_PLATFORM = "apache";
    private static volatile String cachedPlatform;

    private ProfileConfig() {
    }

    public static String profileType() {
        String platform = cachedPlatform;
        if (platform != null) {
            return platform;
        }
        platform = load();
        cachedPlatform = platform;
        return platform;
    }

    private static String load() {
        Properties properties = new Properties();
        try (InputStream stream = ProfileConfig.class.getClassLoader().getResourceAsStream(RESOURCE)) {
            if (stream != null) {
                properties.load(stream);
            }
        } catch (IOException ignored) {
            return DEFAULT_PLATFORM;
        }
        String value = properties.getProperty("profile.type", DEFAULT_PLATFORM);
        if (value == null || value.isBlank() || value.startsWith("@") || value.startsWith("${")) {
            return DEFAULT_PLATFORM;
        }
        String trimmed = value.trim();
        return PlatformProfile.isSupported(trimmed) ? PlatformProfile.fromNullable(trimmed).id() : DEFAULT_PLATFORM;
    }

    static void resetForTests() {
        cachedPlatform = null;
    }
}
