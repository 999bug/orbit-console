package com.orbit.hadoop.hbase;

import com.orbit.hadoop.config.DataSourceProperties;
import com.orbit.hadoop.job.ErrorTranslator;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.security.HadoopKerberos;
import org.apache.hadoop.conf.Configuration;
import org.apache.hadoop.hbase.HBaseConfiguration;
import org.apache.hadoop.hbase.client.Connection;
import org.apache.hadoop.hbase.client.ConnectionFactory;
import org.apache.hadoop.security.UserGroupInformation;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.security.PrivilegedExceptionAction;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import java.util.stream.Stream;

/**
 * 单次 HBase 作业连接持有者：加载 hbase-site.xml / core-site.xml / hdfs-site.xml 并支持 Kerberos。
 */
public class HBaseConnectionManager implements AutoCloseable {

    private static final Logger log = LoggerFactory.getLogger(HBaseConnectionManager.class);

    private final HBaseConfig config;
    private final Configuration hadoopConf;
    private final Object lock = new Object();
    private volatile UserGroupInformation ugi;
    private volatile Connection connection;
    private String previousKrb5Conf;
    private String previousZkPrincipal;
    private boolean closed;

    public HBaseConnectionManager(HBaseConfig config, DataSourceProperties.Hbase props) {
        this.config = config;
        this.hadoopConf = buildConfiguration(config, props == null ? new DataSourceProperties.Hbase() : props);
    }

    @FunctionalInterface
    public interface HBaseCall<T> {
        T apply(Connection connection) throws Exception;
    }

    public <T> T withConnection(HBaseCall<T> action) {
        try {
            UserGroupInformation current = ensureAuth();
            return current.doAs((PrivilegedExceptionAction<T>) () -> {
                Connection conn = ensureConnection();
                return action.apply(conn);
            });
        } catch (Exception e) {
            throw ErrorTranslator.translate("HBASE", e);
        }
    }

    Configuration configuration() {
        return hadoopConf;
    }

    private UserGroupInformation ensureAuth() {
        UserGroupInformation current = ugi;
        if (current != null) {
            return current;
        }
        synchronized (lock) {
            if (ugi == null) {
                if (closed) {
                    throw WorkerException.badRequest("HBase connection manager is closed");
                }
                if (config.kerberosEnabled()) {
                    previousKrb5Conf = HadoopKerberos.getKrb5Conf();
                    previousZkPrincipal = HadoopKerberos.getZookeeperPrincipal();
                    HadoopKerberos.validateCredentialFiles(config.kerberosPrincipal(),
                            config.kerberosKeytabPath(), config.kerberosKrb5ConfPath());
                    HadoopKerberos.applyKrb5Conf(config.kerberosKrb5ConfPath());
                    HadoopKerberos.setZookeeperPrincipal(HadoopKerberos.resolveZookeeperPrincipal(
                            config.platform(), config.zookeeperServerPrincipal()));
                    ugi = HadoopKerberos.login(config.kerberosPrincipal(), config.kerberosKeytabPath(),
                            config.kerberosKrb5ConfPath());
                    HadoopKerberos.configureJaasClient(config.kerberosPrincipal(), config.kerberosKeytabPath());
                } else {
                    ugi = UserGroupInformation.createRemoteUser("hbase");
                }
            }
            return ugi;
        }
    }

    private Connection ensureConnection() throws IOException {
        Connection existing = connection;
        if (existing != null) {
            return existing;
        }
        synchronized (lock) {
            if (connection == null) {
                if (closed) {
                    throw new IOException("HBase connection manager is closed");
                }
                connection = ConnectionFactory.createConnection(hadoopConf);
                log.info("HBase connection created for cluster {} ({})", config.name(), config.platform().id());
            }
            return connection;
        }
    }

    private static Configuration buildConfiguration(HBaseConfig config, DataSourceProperties.Hbase props) {
        Configuration conf = HBaseConfiguration.create();
        loadConfigDirectory(conf, config.configDir());
        if (config.zookeeperQuorum() != null && !config.zookeeperQuorum().isBlank()) {
            conf.set("hbase.zookeeper.quorum", config.zookeeperQuorum());
        }
        String xmlPort = conf.get("hbase.zookeeper.property.clientPort");
        if (xmlPort == null || xmlPort.isBlank()) {
            conf.setInt("hbase.zookeeper.property.clientPort", config.zookeeperPort());
        }
        String xmlZnode = conf.get("zookeeper.znode.parent");
        if (xmlZnode == null || xmlZnode.isBlank()) {
            conf.set("zookeeper.znode.parent", config.znodeParent());
        }
        int timeout = props.getRpcTimeoutMs() > 0 ? props.getRpcTimeoutMs() : 30000;
        conf.setInt("hbase.rpc.timeout", timeout);
        conf.setInt("hbase.client.operation.timeout", timeout * 2);
        conf.setInt("hbase.client.scanner.timeout.period", timeout);
        conf.setInt("hbase.client.retries.number", 3);
        conf.setInt("hbase.client.pause", 500);
        if (config.kerberosEnabled()) {
            conf.set("hbase.security.authentication", "kerberos");
            conf.set("hadoop.security.authentication", "kerberos");
        }
        return conf;
    }

    private static void loadConfigDirectory(Configuration conf, String configDir) {
        if (configDir == null || configDir.isBlank()) {
            return;
        }
        Path path;
        try {
            path = Paths.get(configDir);
        } catch (Exception e) {
            throw WorkerException.badRequest("invalid HBase config_dir: " + configDir);
        }
        if (Files.isRegularFile(path)) {
            addResource(conf, path);
            return;
        }
        if (!Files.isDirectory(path)) {
            throw WorkerException.badRequest("HBase config_dir does not exist: " + configDir);
        }
        List<Path> files = new ArrayList<>();
        try (Stream<Path> stream = Files.list(path)) {
            stream.filter(Files::isRegularFile)
                    .filter(file -> file.getFileName().toString().toLowerCase(java.util.Locale.ROOT).endsWith(".xml"))
                    .forEach(files::add);
        } catch (IOException e) {
            throw WorkerException.badRequest("failed to read HBase config_dir: " + configDir);
        }
        files.sort(Comparator.comparing(file -> file.getFileName().toString()));
        for (Path file : files) {
            addResource(conf, file);
        }
    }

    private static void addResource(Configuration conf, Path file) {
        try {
            conf.addResource(file.toUri().toURL());
        } catch (Exception e) {
            throw WorkerException.badRequest("invalid HBase config file: " + file);
        }
    }

    @Override
    public void close() {
        synchronized (lock) {
            if (closed) {
                return;
            }
            closed = true;
            Connection current = connection;
            connection = null;
            if (current != null) {
                try {
                    current.close();
                } catch (IOException e) {
                    log.warn("failed to close HBase connection: {}", ErrorTranslator.safeMessage(e));
                }
            }
            if (config.kerberosEnabled()) {
                HadoopKerberos.setKrb5Conf(previousKrb5Conf);
                HadoopKerberos.setZookeeperPrincipal(previousZkPrincipal);
            }
        }
    }
}
