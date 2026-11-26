package com.orbit.hadoop.worker;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.annotation.JsonProperty;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.config.WorkerProperties;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.stereotype.Component;

import java.io.IOException;
import java.nio.file.AtomicMoveNotSupportedException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.nio.file.attribute.PosixFilePermission;
import java.util.EnumSet;
import java.util.Optional;
import java.util.Set;

@Component
public class WorkerCredentialStore {

    private static final Logger log = LoggerFactory.getLogger(WorkerCredentialStore.class);
    private static final long MAX_STATE_BYTES = 64 * 1024;
    private static final Set<PosixFilePermission> OWNER_ONLY = EnumSet.of(PosixFilePermission.OWNER_READ, PosixFilePermission.OWNER_WRITE);

    private final WorkerProperties properties;
    private final ObjectMapper mapper;

    public WorkerCredentialStore(WorkerProperties properties, ObjectMapper mapper) {
        this.properties = properties;
        this.mapper = mapper;
    }

    public Optional<Credentials> load(String server, String workerName) {
        Path path = statePath();
        if (path == null || !Files.exists(path)) {
            return Optional.empty();
        }
        try {
            if (!Files.isRegularFile(path) || Files.size(path) > MAX_STATE_BYTES) {
                throw new IllegalStateException("worker credential state has an invalid size or type");
            }
            Credentials credentials = mapper.readValue(Files.readAllBytes(path), Credentials.class);
            if (credentials == null || credentials.workerToken() == null || credentials.workerToken().isBlank()
                    || credentials.workerId() == null || credentials.workerId().isBlank()
                    || !normalizeServer(server).equals(credentials.server())
                    || !workerName.equals(credentials.workerName())) {
                return Optional.empty();
            }
            return Optional.of(credentials);
        } catch (IOException e) {
            throw new IllegalStateException("could not read worker credential state; redeploy the worker", e);
        }
    }

    public void save(String server, String workerName, String workerId, String workerToken) {
        Path path = statePath();
        if (path == null) {
            return;
        }
        Path temporary = null;
        try {
            Path parent = path.toAbsolutePath().getParent();
            Files.createDirectories(parent);
            temporary = Files.createTempFile(parent, ".orbit-worker-state-", ".tmp");
            restrictPermissions(temporary);
            mapper.writeValue(Files.newOutputStream(temporary), new Credentials(
                    normalizeServer(server), workerName, workerId, workerToken));
            restrictPermissions(temporary);
            try {
                Files.move(temporary, path, StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING);
            } catch (AtomicMoveNotSupportedException e) {
                Files.move(temporary, path, StandardCopyOption.REPLACE_EXISTING);
            }
            temporary = null;
            restrictPermissions(path);
        } catch (IOException e) {
            throw new IllegalStateException("could not persist worker credentials; service restart would require redeployment", e);
        } finally {
            if (temporary != null) {
                try {
                    Files.deleteIfExists(temporary);
                } catch (IOException e) {
                    log.warn("could not remove temporary worker credential state");
                }
            }
        }
    }

    public void clear() {
        Path path = statePath();
        if (path == null) {
            return;
        }
        try {
            Files.deleteIfExists(path);
        } catch (IOException e) {
            throw new IllegalStateException("could not clear rejected worker credentials", e);
        }
    }

    private Path statePath() {
        if (properties.getStateFile() == null || properties.getStateFile().isBlank()) {
            return null;
        }
        return Path.of(properties.getStateFile()).toAbsolutePath().normalize();
    }

    private static String normalizeServer(String server) {
        String normalized = server.trim();
        while (normalized.endsWith("/")) {
            normalized = normalized.substring(0, normalized.length() - 1);
        }
        return normalized;
    }

    private static void restrictPermissions(Path path) throws IOException {
        try {
            Files.setPosixFilePermissions(path, OWNER_ONLY);
        } catch (UnsupportedOperationException ignored) {
            return;
        }
    }

    @JsonIgnoreProperties(ignoreUnknown = true)
    public record Credentials(
            @JsonProperty("server") String server,
            @JsonProperty("worker_name") String workerName,
            @JsonProperty("worker_id") String workerId,
            @JsonProperty("worker_token") String workerToken) {
    }
}
