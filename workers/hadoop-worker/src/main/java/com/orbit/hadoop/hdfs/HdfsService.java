package com.orbit.hadoop.hdfs;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.annotation.JsonNaming;
import com.orbit.hadoop.config.DataSourceProperties;
import com.orbit.hadoop.job.ErrorTranslator;
import com.orbit.hadoop.job.JobJson;
import com.orbit.hadoop.job.JobProgress;
import com.orbit.hadoop.job.TestRunResponse;
import com.orbit.hadoop.job.TestTargetResult;
import com.orbit.hadoop.model.WorkerException;
import org.apache.hadoop.fs.FSDataInputStream;
import org.apache.hadoop.fs.FSDataOutputStream;
import org.apache.hadoop.fs.FileStatus;
import org.apache.hadoop.fs.Path;

import java.nio.charset.StandardCharsets;
import java.security.SecureRandom;
import java.time.Instant;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Base64;
import java.util.Collections;
import java.util.Comparator;
import java.util.List;

public class HdfsService {

    private static final SecureRandom RANDOM = new SecureRandom();

    private final HdfsConnectionManager connection;
    private final HdfsConfig config;
    private final DataSourceProperties.Hdfs props;

    public HdfsService(HdfsConnectionManager connection, HdfsConfig config, DataSourceProperties.Hdfs props) {
        this.connection = connection;
        this.config = config;
        this.props = props == null ? new DataSourceProperties.Hdfs() : props;
    }

    public HdfsProbe probe() {
        long start = System.currentTimeMillis();
        return connection.call(fs -> {
            fs.getFileStatus(new Path("/"));
            return new HdfsProbe(true, fs.getUri().toString(), System.currentTimeMillis() - start);
        });
    }

    public HdfsList list(JsonNode request, JobProgress progress) {
        String path = normalizeScoped(JobJson.requiredText(request, "path"), true);
        int limit = JobJson.intInRange(request, "limit", Math.min(props.getListMaxEntries(), 1000), 1, 5000);
        return connection.call(fs -> {
            checkCanceled(progress);
            FileStatus[] statuses = fs.listStatus(new Path(path));
            List<HdfsStat> entries = new ArrayList<>();
            for (FileStatus status : statuses) {
                entries.add(toStat(status));
            }
            entries.sort(Comparator.comparing(HdfsStat::name));
            boolean truncated = entries.size() > limit;
            if (truncated) {
                entries = new ArrayList<>(entries.subList(0, limit));
            }
            return new HdfsList(path, entries, truncated);
        });
    }

    public HdfsStat stat(JsonNode request) {
        String path = normalizeScoped(JobJson.requiredText(request, "path"), true);
        return connection.call(fs -> toStat(fs.getFileStatus(new Path(path))));
    }

    public HdfsOperationResult mkdir(JsonNode request) {
        String path = normalizeScoped(JobJson.requiredText(request, "path"), true);
        return connection.call(fs -> {
            Path target = new Path(path);
            if (fs.exists(target) && !fs.getFileStatus(target).isDirectory()) {
                throw WorkerException.conflict("RESOURCE_EXISTS", "path exists and is not a directory: " + path);
            }
            boolean created = fs.mkdirs(target);
            if (!created && !fs.exists(target)) {
                throw WorkerException.datasourceError("HDFS_ERROR", "failed to create directory: " + path, null);
            }
            return new HdfsOperationResult(path, true);
        });
    }

    public HdfsWriteResult write(JsonNode request, JobProgress progress) {
        String rawPath = JobJson.requiredText(request, "path");
        String path = normalizeScoped(rawPath, false);
        requireConfirm(request, rawPath, path);
        boolean append = JobJson.optionalBool(request, "append", false);
        boolean overwrite = JobJson.optionalBool(request, "overwrite", false);
        if (append && overwrite) {
            throw WorkerException.badRequest("append and overwrite cannot both be true");
        }
        byte[] payload = readPayload(request);
        if (payload.length > props.getWriteMaxBytes()) {
            throw WorkerException.badRequest("payload exceeds HDFS write limit of " + props.getWriteMaxBytes() + " bytes");
        }
        checkCanceled(progress);
        return connection.call(fs -> {
            Path target = new Path(path);
            if (fs.exists(target) && fs.getFileStatus(target).isDirectory()) {
                throw WorkerException.badRequest("cannot write to a directory: " + path);
            }
            long written;
            if (append) {
                try (FSDataOutputStream out = fs.append(target)) {
                    out.write(payload);
                    out.hflush();
                    written = out.getPos();
                }
            } else {
                try (FSDataOutputStream out = fs.create(target, overwrite)) {
                    out.write(payload);
                    out.hflush();
                    written = out.getPos();
                }
            }
            return new HdfsWriteResult(path, written, payload.length, append);
        });
    }

    public HdfsReadResult read(JsonNode request) {
        String path = normalizeScoped(JobJson.requiredText(request, "path"), false);
        long offset = JobJson.optionalLong(request, "offset", 0L);
        int requested = JobJson.intInRange(request, "max_bytes", props.getPreviewMaxBytes(), 1, props.getPreviewMaxBytes());
        if (offset < 0) {
            throw WorkerException.badRequest("offset must not be negative");
        }
        return connection.call(fs -> {
            FileStatus status = fs.getFileStatus(new Path(path));
            if (status.isDirectory()) {
                throw WorkerException.badRequest("cannot read a directory: " + path);
            }
            if (offset > status.getLen()) {
                throw WorkerException.badRequest("offset exceeds file length");
            }
            int toRead = (int) Math.min(requested, Math.max(0, status.getLen() - offset));
            byte[] buffer = new byte[toRead];
            int read = 0;
            try (FSDataInputStream in = fs.open(new Path(path))) {
                in.seek(offset);
                while (read < toRead) {
                    int count = in.read(buffer, read, toRead - read);
                    if (count < 0) {
                        break;
                    }
                    read += count;
                }
            }
            byte[] content = read == buffer.length ? buffer : Arrays.copyOf(buffer, read);
            return new HdfsReadResult(path, status.getLen(), offset, read, offset + read < status.getLen(),
                    Base64.getEncoder().encodeToString(content));
        });
    }

    public HdfsOperationResult rename(JsonNode request) {
        String rawPath = JobJson.requiredText(request, "path");
        String path = normalizeScoped(rawPath, false);
        HdfsPathGuard.requireNotProtectedRoot(config, path);
        requireConfirm(request, rawPath, path);
        String destination = normalizeScoped(JobJson.requiredText(request, "destination"), false);
        HdfsPathGuard.requireNotProtectedRoot(config, destination);
        return connection.call(fs -> {
            Path source = new Path(path);
            Path target = new Path(destination);
            if (!fs.exists(source)) {
                throw WorkerException.notFound("HDFS path not found: " + path);
            }
            if (fs.exists(target)) {
                throw WorkerException.conflict("RESOURCE_EXISTS", "destination already exists: " + destination);
            }
            if (!fs.rename(source, target)) {
                throw WorkerException.datasourceError("HDFS_ERROR", "rename failed: " + path + " -> " + destination, null);
            }
            return new HdfsOperationResult(destination, true);
        });
    }

    public HdfsOperationResult delete(JsonNode request, JobProgress progress) {
        String rawPath = JobJson.requiredText(request, "path");
        String path = normalizeScoped(rawPath, false);
        HdfsPathGuard.requireNotProtectedRoot(config, path);
        requireConfirm(request, rawPath, path);
        boolean recursive = JobJson.optionalBool(request, "recursive", false);
        checkCanceled(progress);
        return connection.call(fs -> {
            Path target = new Path(path);
            if (!fs.exists(target)) {
                throw WorkerException.notFound("HDFS path not found: " + path);
            }
            FileStatus status = fs.getFileStatus(target);
            if (status.isDirectory() && !recursive) {
                throw WorkerException.badRequest("directory delete requires recursive=true");
            }
            if (!fs.delete(target, recursive)) {
                throw WorkerException.datasourceError("HDFS_ERROR", "delete failed: " + path, null);
            }
            return new HdfsOperationResult(path, true);
        });
    }

    public TestRunResponse testRun(JsonNode request, JobProgress progress) {
        JsonNode actionsNode = JobJson.optionalNode(request, "actions");
        if (actionsNode == null || !actionsNode.isObject()) {
            throw WorkerException.badRequest("actions must be a JSON object");
        }
        List<String> targets = JobJson.optionalTextList(request, "targets");
        if (targets.isEmpty() || targets.size() > 20) {
            throw WorkerException.badRequest("targets must contain 1-20 paths");
        }
        HdfsTestActions spec = HdfsTestActions.from(actionsNode);
        spec.validate();
        int actionCount = spec.enabledActions();
        if (progress != null) {
            progress.totalEstimate((long) targets.size() * actionCount);
        }
        List<TestTargetResult> results = new ArrayList<>();
        for (String rawTarget : targets) {
            checkCanceled(progress);
            String target = HdfsPathGuard.normalize(rawTarget, false);
            HdfsPathGuard.requireInScope(config, target);
            if (progress != null) {
                progress.message("testing " + target);
            }
            try {
                results.add(testTarget(target, spec, progress));
            } catch (WorkerException e) {
                if ("JOB_CANCELED".equals(e.getCode())) {
                    throw e;
                }
                if (progress != null) {
                    progress.addFailed(1);
                }
                results.add(new TestTargetResult(target, 0, 0, 0, null, 1, e.getMessage()));
            } catch (Exception e) {
                if (progress != null) {
                    progress.addFailed(1);
                }
                results.add(new TestTargetResult(target, 0, 0, 0, null, 1, ErrorTranslator.safeMessage(e)));
            }
        }
        if (progress != null) {
            progress.message("HDFS test actions complete for " + results.size() + " target(s)");
        }
        return new TestRunResponse(List.copyOf(results), "completed HDFS test actions");
    }

    private TestTargetResult testTarget(String target, HdfsTestActions spec, JobProgress progress) {
        int deleted = 0;
        int added = 0;
        int modified = 0;
        int failed = 0;
        List<String> notes = new ArrayList<>();
        checkCanceled(progress);
        connection.call(fs -> {
            Path directory = new Path(target);
            if (fs.exists(directory) && !fs.getFileStatus(directory).isDirectory()) {
                throw WorkerException.badRequest("HDFS test target is not a directory: " + target);
            }
            if (!fs.exists(directory)) {
                fs.mkdirs(directory);
            }
            return null;
        });
        if (spec.createFiles) {
            for (int index = 0; index < spec.createCount; index++) {
                checkCanceled(progress);
                try {
                    String fileName = "bk_" + System.currentTimeMillis() + "_" + randomSuffix() + ".dat";
                    String path = normalizeScoped(target + "/" + fileName, false);
                    byte[] bytes = randomBytes(spec.randomSize());
                    connection.call(fs -> {
                        try (FSDataOutputStream out = fs.create(new Path(path), false)) {
                            out.write(bytes);
                            out.hflush();
                        }
                        return null;
                    });
                    added++;
                    recordProcessed(progress, false);
                } catch (WorkerException e) {
                    if ("JOB_CANCELED".equals(e.getCode())) {
                        throw e;
                    }
                    failed++;
                    recordProcessed(progress, true);
                    notes.add("create failed: " + e.getMessage());
                } catch (Exception e) {
                    failed++;
                    recordProcessed(progress, true);
                    notes.add("create failed: " + ErrorTranslator.safeMessage(e));
                }
            }
        }
        if (spec.appendFiles) {
            for (int index = 0; index < spec.appendCount; index++) {
                checkCanceled(progress);
                try {
                    List<String> files = listFiles(target);
                    if (files.isEmpty()) {
                        notes.add("append skipped: no files");
                        recordProcessed(progress, false);
                        continue;
                    }
                    String path = files.get(RANDOM.nextInt(files.size()));
                    byte[] bytes = randomBytes(spec.randomSize());
                    connection.call(fs -> {
                        try (FSDataOutputStream out = fs.append(new Path(path))) {
                            out.write(bytes);
                            out.hflush();
                        }
                        return null;
                    });
                    modified++;
                    recordProcessed(progress, false);
                } catch (WorkerException e) {
                    if ("JOB_CANCELED".equals(e.getCode())) {
                        throw e;
                    }
                    failed++;
                    recordProcessed(progress, true);
                    notes.add("append failed: " + e.getMessage());
                } catch (Exception e) {
                    failed++;
                    recordProcessed(progress, true);
                    notes.add("append failed: " + ErrorTranslator.safeMessage(e));
                }
            }
        }
        if (spec.renameFiles) {
            for (int index = 0; index < spec.renameCount; index++) {
                checkCanceled(progress);
                try {
                    List<String> files = listFiles(target);
                    if (files.isEmpty()) {
                        notes.add("rename skipped: no files");
                        recordProcessed(progress, false);
                        continue;
                    }
                    String source = files.get(RANDOM.nextInt(files.size()));
                    String destination = normalizeScoped(source + ".renamed_" + randomSuffix(), false);
                    connection.call(fs -> {
                        if (fs.exists(new Path(destination))) {
                            throw WorkerException.conflict("RESOURCE_EXISTS", "rename destination exists");
                        }
                        if (!fs.rename(new Path(source), new Path(destination))) {
                            throw WorkerException.datasourceError("HDFS_ERROR", "rename failed", null);
                        }
                        return null;
                    });
                    modified++;
                    recordProcessed(progress, false);
                } catch (WorkerException e) {
                    if ("JOB_CANCELED".equals(e.getCode())) {
                        throw e;
                    }
                    failed++;
                    recordProcessed(progress, true);
                    notes.add("rename failed: " + e.getMessage());
                } catch (Exception e) {
                    failed++;
                    recordProcessed(progress, true);
                    notes.add("rename failed: " + ErrorTranslator.safeMessage(e));
                }
            }
        }
        if (spec.deleteFiles) {
            for (int index = 0; index < spec.deleteCount; index++) {
                checkCanceled(progress);
                try {
                    List<String> files = listFiles(target);
                    if (files.isEmpty()) {
                        notes.add("delete skipped: no files");
                        recordProcessed(progress, false);
                        continue;
                    }
                    String path = files.get(RANDOM.nextInt(files.size()));
                    connection.call(fs -> {
                        if (!fs.delete(new Path(path), false)) {
                            throw WorkerException.notFound("HDFS file not found: " + path);
                        }
                        return null;
                    });
                    deleted++;
                    if (progress != null) {
                        progress.addProcessed(1);
                        progress.addDeleted(1);
                    }
                } catch (WorkerException e) {
                    if ("JOB_CANCELED".equals(e.getCode())) {
                        throw e;
                    }
                    failed++;
                    recordProcessed(progress, true);
                    notes.add("delete failed: " + e.getMessage());
                } catch (Exception e) {
                    failed++;
                    recordProcessed(progress, true);
                    notes.add("delete failed: " + ErrorTranslator.safeMessage(e));
                }
            }
        }
        String message = notes.isEmpty() ? null : String.join("; ", notes);
        if (message != null && message.length() > 1000) {
            message = message.substring(0, 1000);
        }
        return new TestTargetResult(target, deleted, added, modified, null, failed, message);
    }

    private List<String> listFiles(String directory) {
        return connection.call(fs -> {
            List<String> files = new ArrayList<>();
            if (!fs.exists(new Path(directory))) {
                return files;
            }
            FileStatus[] statuses = fs.listStatus(new Path(directory));
            for (FileStatus status : statuses) {
                String name = status.getPath().getName();
                if (status.isFile() && !name.startsWith(".") && !name.startsWith("_")) {
                    files.add(canonicalPath(status.getPath()));
                }
            }
            Collections.shuffle(files, RANDOM);
            return files;
        });
    }

    private byte[] readPayload(JsonNode request) {
        JsonNode contentNode = JobJson.optionalNode(request, "content_base64");
        if (contentNode != null) {
            if (!contentNode.isTextual()) {
                throw WorkerException.badRequest("content_base64 must be a string");
            }
            try {
                return Base64.getDecoder().decode(contentNode.asText());
            } catch (IllegalArgumentException e) {
                throw WorkerException.badRequest("content_base64 is not valid base64");
            }
        }
        JsonNode generate = JobJson.optionalNode(request, "generate");
        if (generate != null) {
            if (!generate.isObject()) {
                throw WorkerException.badRequest("generate must be an object");
            }
            int bytes = JobJson.intInRange(generate, "bytes", 64, 1, props.getWriteMaxBytes());
            String pattern = JobJson.optionalText(generate, "pattern");
            if (pattern == null || pattern.isEmpty()) {
                return randomBytes(bytes);
            }
            byte[] patternBytes = pattern.getBytes(StandardCharsets.UTF_8);
            byte[] result = new byte[bytes];
            for (int index = 0; index < bytes; index++) {
                result[index] = patternBytes[index % patternBytes.length];
            }
            return result;
        }
        throw WorkerException.badRequest("content_base64 or generate is required");
    }

    private String normalizeScoped(String raw, boolean allowRoot) {
        String path = HdfsPathGuard.normalize(raw, allowRoot);
        HdfsPathGuard.requireInScope(config, path);
        return path;
    }

    private static void requireConfirm(JsonNode request, String rawPath, String normalizedPath) {
        String confirm = JobJson.optionalText(request, "confirm");
        String trimmedRaw = rawPath == null ? "" : rawPath.trim();
        if (confirm == null || (!confirm.equals(normalizedPath) && !confirm.equals(trimmedRaw))) {
            throw WorkerException.confirmationRequired(normalizedPath);
        }
    }

    private static void checkCanceled(JobProgress progress) {
        if (progress != null) {
            progress.checkCanceled();
        }
    }

    private static void recordProcessed(JobProgress progress, boolean failed) {
        if (progress == null) {
            return;
        }
        progress.addProcessed(1);
        if (failed) {
            progress.addFailed(1);
        }
    }

    private static HdfsStat toStat(FileStatus status) {
        return new HdfsStat(
                canonicalPath(status.getPath()),
                status.getPath().getName(),
                status.isDirectory(),
                status.getLen(),
                status.getPermission() == null ? "" : status.getPermission().toString(),
                status.getOwner(),
                status.getGroup(),
                status.getModificationTime() > 0 ? Instant.ofEpochMilli(status.getModificationTime()).toString() : null
        );
    }

    static String canonicalPath(Path path) {
        String value = path.toUri().getPath();
        if (value == null || value.isEmpty()) {
            value = path.toUri().getRawPath();
        }
        if (value == null || value.isEmpty()) {
            value = path.toString();
        }
        int separator = value.indexOf("://");
        if (separator > 0) {
            String rest = value.substring(separator + 3);
            int slash = rest.indexOf('/');
            value = slash >= 0 ? rest.substring(slash) : "/";
        }
        return value.isEmpty() ? "/" : value;
    }

    private static byte[] randomBytes(int size) {
        byte[] bytes = new byte[size];
        RANDOM.nextBytes(bytes);
        return bytes;
    }

    private static String randomSuffix() {
        return Long.toHexString(RANDOM.nextLong() & Long.MAX_VALUE);
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record HdfsProbe(boolean ok, String fsDefaultFs, long elapsedMs) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record HdfsStat(String path, String name, boolean isDir, long size, String mode, String owner,
                           String group, String modified) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record HdfsList(String path, List<HdfsStat> entries, boolean truncated) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record HdfsOperationResult(String path, boolean ok) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record HdfsWriteResult(String path, long size, int bytesWritten, boolean appended) {
    }

    @JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
    public record HdfsReadResult(String path, long size, long offset, int length, boolean truncated,
                                 String contentBase64) {
    }

    private static final class HdfsTestActions {
        boolean createFiles;
        int createCount = 5;
        boolean appendFiles;
        int appendCount = 5;
        boolean deleteFiles;
        int deleteCount = 5;
        boolean renameFiles;
        int renameCount = 5;
        int minBytes = 16;
        int maxBytes = 256;

        static HdfsTestActions from(JsonNode node) {
            HdfsTestActions actions = new HdfsTestActions();
            actions.createFiles = JobJson.optionalBool(node, "create_files", false);
            actions.createCount = JobJson.optionalInt(node, "create_count", 5);
            actions.appendFiles = JobJson.optionalBool(node, "append_files", false);
            actions.appendCount = JobJson.optionalInt(node, "append_count", 5);
            actions.deleteFiles = JobJson.optionalBool(node, "delete_files", false);
            actions.deleteCount = JobJson.optionalInt(node, "delete_count", 5);
            actions.renameFiles = JobJson.optionalBool(node, "rename_files", false);
            actions.renameCount = JobJson.optionalInt(node, "rename_count", 5);
            actions.minBytes = JobJson.optionalInt(node, "min_bytes", 16);
            actions.maxBytes = JobJson.optionalInt(node, "max_bytes", 256);
            return actions;
        }

        void validate() {
            if (!createFiles && !appendFiles && !deleteFiles && !renameFiles) {
                throw WorkerException.badRequest("at least one HDFS test action is required");
            }
            validateCount(createFiles, createCount, "create_count");
            validateCount(appendFiles, appendCount, "append_count");
            validateCount(deleteFiles, deleteCount, "delete_count");
            validateCount(renameFiles, renameCount, "rename_count");
            if (minBytes < 1 || maxBytes < minBytes || maxBytes > 16 * 1024 * 1024) {
                throw WorkerException.badRequest("invalid byte range");
            }
        }

        private static void validateCount(boolean enabled, int count, String field) {
            if (enabled && (count < 1 || count > 100)) {
                throw WorkerException.badRequest(field + " must be between 1 and 100");
            }
        }

        int enabledActions() {
            int count = 0;
            if (createFiles) count++;
            if (appendFiles) count++;
            if (deleteFiles) count++;
            if (renameFiles) count++;
            return count;
        }

        int randomSize() {
            return minBytes + RANDOM.nextInt(maxBytes - minBytes + 1);
        }
    }
}
