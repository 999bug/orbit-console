package com.orbit.hadoop.hdfs;

import com.orbit.hadoop.job.ErrorTranslator;
import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.security.HadoopKerberos;
import org.apache.hadoop.conf.Configuration;
import org.apache.hadoop.fs.FileSystem;
import org.apache.hadoop.security.UserGroupInformation;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.io.IOException;
import java.net.MalformedURLException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.security.PrivilegedExceptionAction;

/**
 * 单次作业的 HDFS FileSystem 持有者：按作业建立独立 Configuration/UGI，作业结束关闭。
 */
public class HdfsConnectionManager implements AutoCloseable {

    private static final Logger log = LoggerFactory.getLogger(HdfsConnectionManager.class);

    private final HdfsConfig config;
    private final Object initLock = new Object();
    private volatile UserGroupInformation ugi;
    private volatile FileSystem fileSystem;
    private String previousKrb5Conf;
    private boolean closed;

    public HdfsConnectionManager(HdfsConfig config) {
        this.config = config;
    }

    @FunctionalInterface
    public interface FsCall<T> {
        T apply(FileSystem fs) throws Exception;
    }

    public <T> T call(FsCall<T> action) {
        try {
            UserGroupInformation current = ensureUgi();
            return current.doAs((PrivilegedExceptionAction<T>) () -> action.apply(ensureFileSystem(current)));
        } catch (Exception e) {
            throw ErrorTranslator.translate("HDFS", e);
        }
    }

    private UserGroupInformation ensureUgi() throws IOException {
        UserGroupInformation current = ugi;
        if (current != null) {
            return current;
        }
        synchronized (initLock) {
            if (ugi == null) {
                if (closed) {
                    throw WorkerException.badRequest("HDFS connection manager is closed");
                }
                if (config.kerberosEnabled()) {
                    previousKrb5Conf = HadoopKerberos.getKrb5Conf();
                    ugi = HadoopKerberos.login(config.kerberosPrincipal(), config.kerberosKeytabPath(),
                            config.kerberosKrb5ConfPath());
                } else {
                    ugi = UserGroupInformation.createRemoteUser(config.username());
                }
            }
            return ugi;
        }
    }

    private FileSystem ensureFileSystem(UserGroupInformation current) throws IOException {
        FileSystem existing = fileSystem;
        if (existing != null) {
            return existing;
        }
        synchronized (initLock) {
            if (fileSystem == null) {
                Configuration conf = buildConfiguration();
                fileSystem = FileSystem.get(conf);
                log.info("HDFS filesystem created for cluster {} ({})", config.name(), config.platform().id());
            }
            return fileSystem;
        }
    }

    Configuration buildConfiguration() {
        Configuration conf = new Configuration();
        loadConfigResources(conf);
        if (!config.defaultFs().isEmpty()) {
            conf.set("fs.defaultFS", config.defaultFs());
        }
        conf.set("fs.hdfs.impl", "org.apache.hadoop.hdfs.DistributedFileSystem");
        conf.setBoolean("fs.hdfs.impl.disable.cache", true);
        if (config.kerberosEnabled()) {
            conf.set("hadoop.security.authentication", "kerberos");
        }
        return conf;
    }

    private void loadConfigResources(Configuration conf) {
        String configPath = config.configPath();
        if (configPath == null || configPath.isBlank()) {
            return;
        }
        Path path;
        try {
            path = Paths.get(configPath);
        } catch (Exception e) {
            throw WorkerException.badRequest("invalid HDFS config_path: " + configPath);
        }
        if (Files.isDirectory(path)) {
            addIfExists(conf, path.resolve("core-site.xml"));
            addIfExists(conf, path.resolve("hdfs-site.xml"));
        } else if (Files.isRegularFile(path)) {
            addResource(conf, path);
            String fileName = path.getFileName().toString();
            if ("core-site.xml".equalsIgnoreCase(fileName) && path.getParent() != null) {
                addIfExists(conf, path.getParent().resolve("hdfs-site.xml"));
            } else if ("hdfs-site.xml".equalsIgnoreCase(fileName) && path.getParent() != null) {
                addIfExists(conf, path.getParent().resolve("core-site.xml"));
            }
        } else {
            throw WorkerException.badRequest("HDFS config_path does not exist: " + configPath);
        }
    }

    private void addIfExists(Configuration conf, Path path) {
        if (Files.isRegularFile(path)) {
            addResource(conf, path);
        }
    }

    private void addResource(Configuration conf, Path path) {
        try {
            conf.addResource(path.toUri().toURL());
        } catch (MalformedURLException e) {
            throw WorkerException.badRequest("invalid HDFS config file: " + path);
        }
    }

    @Override
    public void close() {
        synchronized (initLock) {
            if (closed) {
                return;
            }
            closed = true;
            FileSystem current = fileSystem;
            fileSystem = null;
            if (current != null) {
                try {
                    current.close();
                } catch (IOException e) {
                    log.warn("failed to close HDFS filesystem: {}", ErrorTranslator.safeMessage(e));
                }
            }
            if (config.kerberosEnabled()) {
                HadoopKerberos.setKrb5Conf(previousKrb5Conf);
            }
        }
    }
}
