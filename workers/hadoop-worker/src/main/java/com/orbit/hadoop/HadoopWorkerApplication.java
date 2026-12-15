package com.orbit.hadoop;

import com.orbit.hadoop.config.DataSourceProperties;
import com.orbit.hadoop.config.KuduProperties;
import com.orbit.hadoop.config.WorkerProperties;
import com.orbit.hadoop.worker.WorkerProcess;
import org.springframework.boot.CommandLineRunner;
import org.springframework.boot.SpringApplication;
import org.springframework.boot.WebApplicationType;
import org.springframework.boot.autoconfigure.SpringBootApplication;
import org.springframework.boot.context.properties.EnableConfigurationProperties;

@SpringBootApplication
@EnableConfigurationProperties({WorkerProperties.class, KuduProperties.class, DataSourceProperties.class})
public class HadoopWorkerApplication implements CommandLineRunner {

    private final WorkerProcess workerProcess;

    public HadoopWorkerApplication(WorkerProcess workerProcess) {
        this.workerProcess = workerProcess;
    }

    @Override
    public void run(String... args) {
        workerProcess.run();
    }

    public static void main(String[] args) {
        SpringApplication app = new SpringApplication(HadoopWorkerApplication.class);
        app.setWebApplicationType(WebApplicationType.NONE);
        app.run(args);
    }
}
