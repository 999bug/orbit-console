package com.orbit.hadoop.hive;

import com.orbit.hadoop.job.ErrorTranslator;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.security.HadoopKerberos;
import org.apache.hadoop.conf.Configuration;
import org.apache.hadoop.security.UserGroupInformation;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.io.IOException;
import java.io.InputStream;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.security.PrivilegedExceptionAction;
import java.sql.Connection;
import java.sql.DriverManager;
import java.sql.SQLException;
import java.sql.Statement;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Properties;

/**
 * 单次 Hive 作业的连接工厂：加载 hive-site.xml / hiveclient.properties，按平台构造 JDBC URL 与 Kerberos 会话。
 */
public class HiveConnectionManager implements AutoCloseable {

    private static final Logger log = LoggerFactory.getLogger(HiveConnectionManager.class);

    private final HiveConfig config;
    private final Map<String, String> xmlProps;
    private final Map<String, String> clientProps;
    private final String jdbcUrl;
    private final Object authLock = new Object();
    private volatile UserGroupInformation ugi;
    private String previousKrb5Conf;
    private String previousZkPrincipal;
    private boolean closed;

    public HiveConnectionManager(HiveConfig config) {
        this.config = config;
        ConfigFiles files = loadConfigFiles(config.configPath());
        this.xmlProps = files.xmlProps;
        this.clientProps = files.clientProps;
        this.jdbcUrl = HiveJdbcUrlBuilder.build(config, xmlProps, clientProps);
    }

    public String jdbcUrl() {
        return jdbcUrl;
    }

    @FunctionalInterface
    public interface SqlCall<T> {
        T apply(Connection connection) throws Exception;
    }

    public <T> T withConnection(SqlCall<T> action) {
        try {
            UserGroupInformation current = ensureAuth();
            return current.doAs((PrivilegedExceptionAction<T>) () -> {
                try (Connection connection = openConnection()) {
                    return action.apply(connection);
                }
            });
        } catch (Exception e) {
            throw ErrorTranslator.translate("HIVE", e);
        }
    }

    private UserGroupInformation ensureAuth() {
        UserGroupInformation current = ugi;
        if (current != null) {
            return current;
        }
        synchronized (authLock) {
            if (ugi == null) {
                if (closed) {
                    throw WorkerException.badRequest("Hive connection manager is closed");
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
                    String user = config.username() == null || config.username().isBlank() ? "hive" : config.username();
                    ugi = UserGroupInformation.createRemoteUser(user);
                }
            }
            return ugi;
        }
    }

    private Connection openConnection() throws Exception {
        Class.forName("org.apache.hive.jdbc.HiveDriver");
        Properties properties = new Properties();
        if (config.username() != null && !config.username().isBlank()) {
            properties.setProperty("user", config.username());
        }
        if (config.password() != null && !config.password().isEmpty()) {
            properties.setProperty("password", config.password());
        }
        log.debug("opening Hive JDBC connection for cluster {} platform {}", config.name(), config.platform().id());
        Connection connection = DriverManager.getConnection(jdbcUrl, properties);
        try (Statement statement = connection.createStatement()) {
            statement.execute("SET ROLE ADMIN");
        } catch (SQLException e) {
            log.debug("Hive session has no admin role: {}", ErrorTranslator.safeMessage(e));
        }
        return connection;
    }

    @Override
    public void close() {
        synchronized (authLock) {
            if (closed) {
                return;
            }
            closed = true;
            if (config.kerberosEnabled()) {
                HadoopKerberos.setKrb5Conf(previousKrb5Conf);
                HadoopKerberos.setZookeeperPrincipal(previousZkPrincipal);
            }
        }
    }

    private static ConfigFiles loadConfigFiles(String configPath) {
        if (configPath == null || configPath.isBlank()) {
            return new ConfigFiles(Map.of(), Map.of());
        }
        Path path;
        try {
            path = Paths.get(configPath);
        } catch (Exception e) {
            throw WorkerException.badRequest("invalid Hive config_path: " + configPath);
        }
        List<Path> xmlFiles = new ArrayList<>();
        Path dir;
        if (Files.isDirectory(path)) {
            dir = path;
            addIfExists(xmlFiles, path.resolve("hive-site.xml"));
            addIfExists(xmlFiles, path.resolve("core-site.xml"));
            addIfExists(xmlFiles, path.resolve("hivemetastore-site.xml"));
        } else if (Files.isRegularFile(path)) {
            xmlFiles.add(path);
            dir = path.getParent();
            if (dir != null) {
                for (String name : List.of("hive-site.xml", "core-site.xml", "hivemetastore-site.xml")) {
                    Path sibling = dir.resolve(name);
                    if (!sibling.equals(path) && Files.isRegularFile(sibling)) {
                        xmlFiles.add(sibling);
                    }
                }
            }
        } else {
            throw WorkerException.badRequest("Hive config_path does not exist: " + configPath);
        }
        Configuration conf = new Configuration(false);
        for (Path file : xmlFiles) {
            try {
                conf.addResource(file.toUri().toURL());
            } catch (Exception e) {
                throw WorkerException.badRequest("invalid Hive config file: " + file);
            }
        }
        Map<String, String> xmlProps = new HashMap<>();
        for (Map.Entry<String, String> entry : conf) {
            xmlProps.put(entry.getKey(), entry.getValue());
        }
        Map<String, String> client = new HashMap<>();
        Path clientFile = dir == null ? null : dir.resolve("hiveclient.properties");
        if (clientFile != null && Files.isRegularFile(clientFile)) {
            Properties properties = new Properties();
            try (InputStream stream = Files.newInputStream(clientFile)) {
                properties.load(stream);
            } catch (IOException e) {
                log.warn("failed to load hiveclient.properties: {}", ErrorTranslator.safeMessage(e));
            }
            for (String key : properties.stringPropertyNames()) {
                client.put(key, properties.getProperty(key));
            }
        }
        return new ConfigFiles(Map.copyOf(xmlProps), Map.copyOf(client));
    }

    private static void addIfExists(List<Path> files, Path path) {
        if (Files.isRegularFile(path)) {
            files.add(path);
        }
    }

    private record ConfigFiles(Map<String, String> xmlProps, Map<String, String> clientProps) {
    }
}
