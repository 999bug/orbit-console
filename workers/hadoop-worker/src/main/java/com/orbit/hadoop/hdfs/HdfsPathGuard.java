package com.orbit.hadoop.hdfs;

import com.orbit.hadoop.model.WorkerException;

import java.util.List;

/**
 * HDFS 绝对路径规范化与范围校验；拒绝 . / .. 段，防止越出配置的测试范围。
 */
public final class HdfsPathGuard {

    private HdfsPathGuard() {
    }

    public static String normalize(String raw, boolean allowRoot) {
        if (raw == null) {
            throw WorkerException.badRequest("path is required");
        }
        if (containsControlChars(raw)) {
            throw WorkerException.badRequest("invalid HDFS path");
        }
        String value = raw.trim();
        if (value.isEmpty() || value.length() > 1024) {
            throw WorkerException.badRequest("invalid HDFS path");
        }
        int schemeSeparator = value.indexOf("://");
        if (schemeSeparator > 0) {
            String scheme = value.substring(0, schemeSeparator);
            if (!(scheme.equalsIgnoreCase("hdfs") || scheme.equalsIgnoreCase("webhdfs")
                    || scheme.equalsIgnoreCase("swebhdfs") || scheme.equalsIgnoreCase("viewfs"))) {
                throw WorkerException.badRequest("HDFS path must be absolute: " + value);
            }
            String rest = value.substring(schemeSeparator + 3);
            int slash = rest.indexOf('/');
            if (slash <= 0 || rest.substring(0, slash).trim().isEmpty()) {
                throw WorkerException.badRequest("invalid HDFS path: " + value);
            }
            value = rest.substring(slash);
        }
        if (!value.startsWith("/")) {
            throw WorkerException.badRequest("HDFS path must be absolute: " + value);
        }
        StringBuilder normalized = new StringBuilder();
        for (String segment : value.split("/")) {
            if (segment.isEmpty()) {
                continue;
            }
            if (segment.equals(".") || segment.equals("..")) {
                throw WorkerException.badRequest("HDFS path must not contain . or .. segments: " + value);
            }
            normalized.append('/').append(segment);
        }
        String result = normalized.length() == 0 ? "/" : normalized.toString();
        if ("/".equals(result) && !allowRoot) {
            throw WorkerException.badRequest("HDFS root path is not allowed");
        }
        return result;
    }

    public static void requireInScope(HdfsConfig config, String path) {
        List<String> allowed = config.allowedPaths();
        if (allowed == null || allowed.isEmpty()) {
            return;
        }
        for (String root : allowed) {
            String trimmed = root.endsWith("/") ? root.substring(0, root.length() - 1) : root;
            if (path.equals(trimmed) || path.startsWith(trimmed + "/")) {
                return;
            }
        }
        throw WorkerException.outOfScope("HDFS path is out of the configured scope: " + path);
    }

    public static void requireNotProtectedRoot(HdfsConfig config, String path) {
        if ("/".equals(path)) {
            throw WorkerException.badRequest("HDFS root path cannot be modified or deleted");
        }
        for (String root : config.allowedPaths()) {
            String trimmed = root.endsWith("/") ? root.substring(0, root.length() - 1) : root;
            if (path.equals(trimmed)) {
                throw WorkerException.badRequest("configured allowed root cannot be deleted or renamed: " + path);
            }
        }
    }

    private static boolean containsControlChars(String value) {
        for (int index = 0; index < value.length(); index++) {
            char c = value.charAt(index);
            if (c < 0x20 || c == 0x7f) {
                return true;
            }
        }
        return false;
    }
}
