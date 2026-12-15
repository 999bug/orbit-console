package com.orbit.hadoop.config;

import org.springframework.boot.context.properties.ConfigurationProperties;

/**
 * HDFS/Hive/HBase 客户端进程级默认值；集群连接信息只来自作业携带的集群配置。
 */
@ConfigurationProperties(prefix = "orbit.datasource")
public class DataSourceProperties {

    private Hdfs hdfs = new Hdfs();
    private Hive hive = new Hive();
    private Hbase hbase = new Hbase();

    public Hdfs getHdfs() { return hdfs; }
    public void setHdfs(Hdfs hdfs) { this.hdfs = hdfs; }
    public Hive getHive() { return hive; }
    public void setHive(Hive hive) { this.hive = hive; }
    public Hbase getHbase() { return hbase; }
    public void setHbase(Hbase hbase) { this.hbase = hbase; }

    public static class Hdfs {
        private int previewMaxBytes = 262144;
        private int writeMaxBytes = 16 * 1024 * 1024;
        private int listMaxEntries = 1000;

        public int getPreviewMaxBytes() { return previewMaxBytes; }
        public void setPreviewMaxBytes(int previewMaxBytes) { this.previewMaxBytes = previewMaxBytes; }
        public int getWriteMaxBytes() { return writeMaxBytes; }
        public void setWriteMaxBytes(int writeMaxBytes) { this.writeMaxBytes = writeMaxBytes; }
        public int getListMaxEntries() { return listMaxEntries; }
        public void setListMaxEntries(int listMaxEntries) { this.listMaxEntries = listMaxEntries; }
    }

    public static class Hive {
        private int queryTimeoutSeconds = 60;
        private int maxRows = 500;
        private int maxReadOnlyRows = 200;

        public int getQueryTimeoutSeconds() { return queryTimeoutSeconds; }
        public void setQueryTimeoutSeconds(int queryTimeoutSeconds) { this.queryTimeoutSeconds = queryTimeoutSeconds; }
        public int getMaxRows() { return maxRows; }
        public void setMaxRows(int maxRows) { this.maxRows = maxRows; }
        public int getMaxReadOnlyRows() { return maxReadOnlyRows; }
        public void setMaxReadOnlyRows(int maxReadOnlyRows) { this.maxReadOnlyRows = maxReadOnlyRows; }
    }

    public static class Hbase {
        private int scanMaxRows = 500;
        private int scanMaxBytes = 1024 * 1024;
        private int rpcTimeoutMs = 30000;
        private int batchSize = 200;

        public int getScanMaxRows() { return scanMaxRows; }
        public void setScanMaxRows(int scanMaxRows) { this.scanMaxRows = scanMaxRows; }
        public int getScanMaxBytes() { return scanMaxBytes; }
        public void setScanMaxBytes(int scanMaxBytes) { this.scanMaxBytes = scanMaxBytes; }
        public int getRpcTimeoutMs() { return rpcTimeoutMs; }
        public void setRpcTimeoutMs(int rpcTimeoutMs) { this.rpcTimeoutMs = rpcTimeoutMs; }
        public int getBatchSize() { return batchSize; }
        public void setBatchSize(int batchSize) { this.batchSize = batchSize; }
    }
}
