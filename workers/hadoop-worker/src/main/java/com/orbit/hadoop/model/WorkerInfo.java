package com.orbit.hadoop.model;

import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.annotation.JsonNaming;

import java.net.InetAddress;
import java.net.UnknownHostException;

@JsonNaming(PropertyNamingStrategies.SnakeCaseStrategy.class)
public record WorkerInfo(String version, String hostname, String os, String arch) {

    public static WorkerInfo detect(String version) {
        String hostname;
        try {
            hostname = InetAddress.getLocalHost().getHostName();
        } catch (UnknownHostException e) {
            hostname = "unknown-host";
        }
        return new WorkerInfo(version, hostname, System.getProperty("os.name", "unknown"),
                System.getProperty("os.arch", "unknown"));
    }
}
