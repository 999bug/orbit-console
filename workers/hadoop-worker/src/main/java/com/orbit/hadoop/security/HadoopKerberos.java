package com.orbit.hadoop.security;

import com.orbit.hadoop.model.WorkerException;
import com.orbit.hadoop.platform.PlatformProfile;
import org.apache.hadoop.conf.Configuration;
import org.apache.hadoop.security.UserGroupInformation;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import javax.security.auth.login.AppConfigurationEntry;
import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.InvalidPathException;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.HashMap;
import java.util.Map;

/**
 * Hadoop UGI / JAAS Client / krb5.conf / zookeeper.server.principal 的统一设置入口。
 * 这些对象在 JVM 内是全局状态，Worker 串行执行作业，因此使用进程级锁串行设置。
 */
public final class HadoopKerberos {

    private static final Logger log = LoggerFactory.getLogger(HadoopKerberos.class);
    private static final String KRB5_CONF_PROPERTY = "java.security.krb5.conf";
    private static final String ZK_SERVER_PRINCIPAL_PROPERTY = "zookeeper.server.principal";
    private static final String KRB5_LOGIN_MODULE = "com.sun.security.auth.module.Krb5LoginModule";
    private static final String JAAS_CLIENT_CONTEXT = "Client";

    private HadoopKerberos() {
    }

    public static void validateCredentialFiles(String principal, String keytabPath, String krb5ConfPath) {
        if (principal == null || principal.isBlank() || containsControlChars(principal)) {
            throw WorkerException.badRequest("kerberos_principal is required when Kerberos is enabled");
        }
        String keytab = keytabPath == null ? "" : keytabPath.trim();
        if (keytab.isEmpty() || !keytab.startsWith("/") || containsControlChars(keytab)) {
            throw WorkerException.badRequest("kerberos_keytab_path must be an absolute path");
        }
        Path keytabFile;
        try {
            keytabFile = Paths.get(keytab);
        } catch (InvalidPathException e) {
            throw WorkerException.badRequest("invalid kerberos_keytab_path");
        }
        if (!Files.isRegularFile(keytabFile) || !Files.isReadable(keytabFile)) {
            throw WorkerException.kerberosAuthFailed("Kerberos keytab is not readable: " + keytab, null);
        }
        String krb5 = krb5ConfPath == null ? "" : krb5ConfPath.trim();
        if (!krb5.isEmpty()) {
            if (!krb5.startsWith("/") || containsControlChars(krb5)) {
                throw WorkerException.badRequest("kerberos_krb5_conf_path must be an absolute path");
            }
            Path krb5File;
            try {
                krb5File = Paths.get(krb5);
            } catch (InvalidPathException e) {
                throw WorkerException.badRequest("invalid kerberos_krb5_conf_path");
            }
            if (!Files.isRegularFile(krb5File) || !Files.isReadable(krb5File)) {
                throw WorkerException.kerberosAuthFailed("Kerberos krb5.conf is not readable: " + krb5, null);
            }
        }
    }

    public static void applyKrb5Conf(String krb5ConfPath) {
        synchronized (HadoopKerberos.class) {
            String normalized = krb5ConfPath == null ? "" : krb5ConfPath.trim();
            if (!normalized.isEmpty()) {
                System.setProperty(KRB5_CONF_PROPERTY, normalized);
            }
        }
    }

    public static String getKrb5Conf() {
        return System.getProperty(KRB5_CONF_PROPERTY);
    }

    public static void setKrb5Conf(String value) {
        if (value == null) {
            System.clearProperty(KRB5_CONF_PROPERTY);
        } else {
            System.setProperty(KRB5_CONF_PROPERTY, value);
        }
    }

    public static String getZookeeperPrincipal() {
        return System.getProperty(ZK_SERVER_PRINCIPAL_PROPERTY);
    }

    public static void setZookeeperPrincipal(String value) {
        if (value == null || value.isBlank()) {
            System.clearProperty(ZK_SERVER_PRINCIPAL_PROPERTY);
        } else {
            System.setProperty(ZK_SERVER_PRINCIPAL_PROPERTY, value);
        }
    }

    public static String resolveZookeeperPrincipal(PlatformProfile platform, String override) {
        if (override != null && !override.isBlank()) {
            return override.trim();
        }
        return platform == null ? null : platform.defaultZookeeperServerPrincipal();
    }

    /**
     * 为当前作业创建独立 UGI（不依赖全局 loginUser），调用方应在 ugi.doAs 中创建并使用客户端连接。
     */
    public static UserGroupInformation login(String principal, String keytabPath, String krb5ConfPath) {
        validateCredentialFiles(principal, keytabPath, krb5ConfPath);
        synchronized (HadoopKerberos.class) {
            applyKrb5Conf(krb5ConfPath);
            Configuration conf = new Configuration(false);
            conf.set("hadoop.security.authentication", "kerberos");
            conf.setBoolean("hadoop.kerberos.keytab.login.autorenewal.enabled", true);
            conf.setLong("hadoop.kerberos.min.seconds.before.relogin", 60L);
            UserGroupInformation.setConfiguration(conf);
            try {
                UserGroupInformation ugi = UserGroupInformation.loginUserFromKeytabAndReturnUGI(
                        principal.trim(), keytabPath.trim());
                try {
                    UserGroupInformation.setLoginUser(ugi);
                } catch (RuntimeException ignored) {
                    // 不同作业切换 principal 时全局 loginUser 可能无法替换，doAs 仍可提供当前 UGI。
                    log.debug("could not replace global login user for principal {}", principal);
                }
                return ugi;
            } catch (IOException e) {
                throw WorkerException.kerberosAuthFailed(
                        "Kerberos login failed for principal " + principal + ": " + shortMessage(e), e);
            }
        }
    }

    /**
     * 为 Hive JDBC 2.x / HBase 客户端设置名为 Client 的 JAAS Krb5LoginModule 配置。
     */
    public static void configureJaasClient(String principal, String keytabPath) {
        synchronized (HadoopKerberos.class) {
            javax.security.auth.login.Configuration.setConfiguration(
                    new ClientJaasConfiguration(principal.trim(), keytabPath.trim()));
        }
    }

    public static String shortMessage(Throwable throwable) {
        Throwable cause = throwable;
        while (cause.getCause() != null && cause.getCause() != cause) {
            cause = cause.getCause();
        }
        String message = cause.getMessage();
        if (message == null || message.isBlank()) {
            message = cause.getClass().getSimpleName();
        }
        String normalized = message.replace('\r', ' ').replace('\n', ' ').trim();
        return normalized.length() > 500 ? normalized.substring(0, 500) : normalized;
    }

    private static boolean containsControlChars(String value) {
        for (int index = 0; index < value.length(); index++) {
            char c = value.charAt(index);
            if (c < 0x20 || c == 0x7f) {
                return true;
            }
        }
        return false;
    }

    private static final class ClientJaasConfiguration extends javax.security.auth.login.Configuration {

        private final AppConfigurationEntry[] entries;

        private ClientJaasConfiguration(String principal, String keytabPath) {
            Map<String, String> options = new HashMap<>();
            options.put("useKeyTab", "true");
            options.put("keyTab", keytabPath);
            options.put("principal", principal);
            options.put("storeKey", "true");
            options.put("doNotPrompt", "true");
            options.put("useTicketCache", "false");
            options.put("refreshKrb5Config", "true");
            options.put("isInitiator", "true");
            this.entries = new AppConfigurationEntry[]{
                    new AppConfigurationEntry(KRB5_LOGIN_MODULE,
                            AppConfigurationEntry.LoginModuleControlFlag.REQUIRED, options)
            };
        }

        @Override
        public AppConfigurationEntry[] getAppConfigurationEntry(String name) {
            return JAAS_CLIENT_CONTEXT.equals(name) ? entries.clone() : null;
        }
    }
}
