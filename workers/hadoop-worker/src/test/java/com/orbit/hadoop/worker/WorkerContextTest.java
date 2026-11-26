package com.orbit.hadoop.worker;

import com.orbit.hadoop.config.KuduProperties;
import com.orbit.hadoop.config.KuduRuntimeFactory;
import com.orbit.hadoop.config.WorkerJacksonConfig;
import com.orbit.hadoop.config.WorkerProperties;
import com.orbit.hadoop.job.KuduJobHandler;
import org.junit.jupiter.api.Test;
import org.springframework.boot.test.context.runner.ApplicationContextRunner;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;

import static org.assertj.core.api.Assertions.assertThat;

class WorkerContextTest {

    private final ApplicationContextRunner contextRunner = new ApplicationContextRunner()
            .withUserConfiguration(TestConfiguration.class, WorkerJacksonConfig.class,
                    KuduRuntimeFactory.class, KuduJobHandler.class, ControlPlaneClient.class,
                    WorkerCredentialStore.class, WorkerProcess.class);

    @Test
    void wiresWorkerComponentsWithoutStartingCommandLineRunner() {
        contextRunner.run(context -> {
            assertThat(context).hasNotFailed();
            assertThat(context).hasSingleBean(WorkerProcess.class);
            assertThat(context).hasSingleBean(ControlPlaneClient.class);
            assertThat(context).hasSingleBean(KuduJobHandler.class);
            assertThat(context).hasSingleBean(KuduRuntimeFactory.class);
        });
    }

    @Configuration(proxyBeanMethods = false)
    static class TestConfiguration {

        @Bean
        WorkerProperties workerProperties() {
            WorkerProperties properties = new WorkerProperties();
            properties.setServer("http://127.0.0.1:8080");
            return properties;
        }

        @Bean
        KuduProperties kuduProperties() {
            return new KuduProperties();
        }

    }
}
