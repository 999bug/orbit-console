package com.orbit.hadoop.worker;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.config.WorkerProperties;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Optional;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

class WorkerCredentialStoreTest {

    @TempDir
    Path directory;

    @Test
    void persistsCredentialsAtomicallyAndRejectsDifferentWorkerIdentity() throws Exception {
        Path state = directory.resolve("nested/worker-state.json");
        WorkerProperties properties = new WorkerProperties();
        properties.setStateFile(state.toString());
        WorkerCredentialStore store = new WorkerCredentialStore(properties, new ObjectMapper());

        store.save("https://console.example.test/", "worker-1", "7", "worker-token");

        assertTrue(Files.exists(state));
        assertEquals(Optional.of(new WorkerCredentialStore.Credentials(
                        "https://console.example.test", "worker-1", "7", "worker-token")),
                store.load("https://console.example.test", "worker-1"));
        assertEquals(Optional.empty(), store.load("https://other.example.test", "worker-1"));
        assertEquals(Optional.empty(), store.load("https://console.example.test", "worker-2"));

        store.clear();

        assertEquals(Optional.empty(), store.load("https://console.example.test", "worker-1"));
    }
}
