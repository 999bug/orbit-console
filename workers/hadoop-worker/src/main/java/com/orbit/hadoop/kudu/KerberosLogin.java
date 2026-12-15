package com.orbit.hadoop.kudu;

import com.orbit.hadoop.model.WorkerException;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import javax.security.auth.Subject;
import javax.security.auth.kerberos.KerberosKey;
import javax.security.auth.kerberos.KerberosPrincipal;
import javax.security.auth.kerberos.KerberosTicket;
import javax.security.auth.kerberos.KeyTab;
import javax.security.auth.login.AppConfigurationEntry;
import javax.security.auth.login.Configuration;
import javax.security.auth.login.LoginContext;
import javax.security.auth.login.LoginException;
import java.nio.file.Files;
import java.nio.file.InvalidPathException;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.HashMap;
import java.util.HashSet;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.Executors;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * 基于 keytab 的 Kudu Kerberos 登录：为每个作业创建独立 Subject，并在 TGT 到期前自动续期。
 * Kudu 客户端只在创建时绑定 Subject，因此后续刷新通过替换同一 Subject 内的 Kerberos 凭据完成。
 */
public class KerberosLogin implements AutoCloseable {

    private static final Logger log = LoggerFactory.getLogger(KerberosLogin.class);
    private static final Object KRB5_CONFIG_LOCK = new Object();
    private static final String INITIAL_KRB5_CONF = System.getProperty("java.security.krb5.conf");
    private static final String LOGIN_CONTEXT_NAME = "orbit-kudu-kerberos";
    private static final String KRB5_LOGIN_MODULE = "com.sun.security.auth.module.Krb5LoginModule";
    private static final long MIN_REFRESH_DELAY_MS = 30_000L;
    private static final long RETRY_REFRESH_DELAY_MS = 60_000L;
    private static final long MAX_PRE_EXPIRY_MARGIN_MS = 300_000L;

    private final String principal;
    private final String keytabPath;
    private final String krb5ConfPath;
    private final Object loginLock = new Object();
    private final AtomicBoolean closed = new AtomicBoolean(false);
    private volatile Subject subject;
    private volatile ScheduledExecutorService scheduler;

    public KerberosLogin(String principal, String keytabPath, String krb5ConfPath) {
        this.principal = requirePrincipal(principal);
        this.keytabPath = requireAbsolutePath(keytabPath, "kerberos_keytab_path");
        String normalizedKrb5Conf = krb5ConfPath == null ? "" : krb5ConfPath.trim();
        if (!normalizedKrb5Conf.isEmpty()) {
            requireAbsolutePath(normalizedKrb5Conf, "kerberos_krb5_conf_path");
        }
        this.krb5ConfPath = normalizedKrb5Conf;
    }

    public Subject login() {
        Subject existing = subject;
        if (existing != null) {
            return existing;
        }
        synchronized (loginLock) {
            if (subject != null) {
                return subject;
            }
            if (closed.get()) {
                throw WorkerException.kerberosAuthFailed("Kerberos login is already closed", null);
            }
            Subject authenticated = performLogin();
            if (closed.get()) {
                throw WorkerException.kerberosAuthFailed("Kerberos login is already closed", null);
            }
            ScheduledExecutorService executor = Executors.newSingleThreadScheduledExecutor(runnable -> {
                Thread thread = new Thread(runnable, "kudu-kerberos-refresh");
                thread.setDaemon(true);
                return thread;
            });
            scheduler = executor;
            subject = authenticated;
            scheduleNextRefresh(authenticated, executor);
            log.info("kerberos login succeeded for principal {}", principal);
            return authenticated;
        }
    }

    @Override
    public void close() {
        if (!closed.compareAndSet(false, true)) {
            return;
        }
        synchronized (loginLock) {
            ScheduledExecutorService executor = scheduler;
            scheduler = null;
            if (executor != null) {
                executor.shutdownNow();
            }
        }
    }

    private void scheduleNextRefresh(Subject current, ScheduledExecutorService executor) {
        if (closed.get()) {
            return;
        }
        scheduleRefresh(executor, nextRefreshDelayMs(current), () -> refresh(executor));
    }

    private void scheduleRefresh(ScheduledExecutorService executor, long delayMs, Runnable task) {
        try {
            executor.schedule(task, delayMs, TimeUnit.MILLISECONDS);
        } catch (RejectedExecutionException e) {
            log.debug("kerberos refresh scheduler rejected task: {}", e.getMessage());
        }
    }

    private long nextRefreshDelayMs(Subject current) {
        KerberosTicket tgt = current == null ? null : findTgt(current);
        if (tgt == null || tgt.getEndTime() == null) {
            return RETRY_REFRESH_DELAY_MS;
        }
        long now = System.currentTimeMillis();
        long end = tgt.getEndTime().getTime();
        long start = tgt.getStartTime() == null ? now : tgt.getStartTime().getTime();
        long lifetime = Math.max(end - start, 0L);
        long renewBefore = Math.max(lifetime / 5, MAX_PRE_EXPIRY_MARGIN_MS);
        return Math.max(end - renewBefore - now, MIN_REFRESH_DELAY_MS);
    }

    private void refresh(ScheduledExecutorService executor) {
        if (closed.get()) {
            return;
        }
        try {
            Subject fresh = performLogin();
            Subject current = subject;
            if (current == null) {
                subject = fresh;
                scheduleNextRefresh(fresh, executor);
            } else {
                replaceCredentials(current, fresh);
                scheduleNextRefresh(current, executor);
            }
            log.info("kerberos ticket refreshed for principal {}", principal);
        } catch (RuntimeException e) {
            log.warn("kerberos ticket refresh failed for principal {}: {}", principal, shortMessage(e));
            if (!closed.get()) {
                scheduleRefresh(executor, RETRY_REFRESH_DELAY_MS, () -> refresh(executor));
            }
        }
    }

    private Subject performLogin() {
        validateCredentialFiles();
        synchronized (KRB5_CONFIG_LOCK) {
            applyKrb5Config();
            Configuration configuration = new Configuration() {
                @Override
                public AppConfigurationEntry[] getAppConfigurationEntry(String name) {
                    return new AppConfigurationEntry[]{
                            new AppConfigurationEntry(KRB5_LOGIN_MODULE,
                                    AppConfigurationEntry.LoginModuleControlFlag.REQUIRED, jaasOptions())
                    };
                }
            };
            LoginContext context;
            try {
                context = new LoginContext(LOGIN_CONTEXT_NAME, new Subject(), null, configuration);
                context.login();
            } catch (LoginException e) {
                throw WorkerException.kerberosAuthFailed(
                        "Kerberos login failed for principal " + principal + ": " + shortMessage(e), e);
            }
            Subject authenticated = context.getSubject();
            if (authenticated == null || authenticated.getPrincipals(KerberosPrincipal.class).isEmpty()
                    || findTgt(authenticated) == null) {
                throw WorkerException.kerberosAuthFailed(
                        "Kerberos login returned no TGT for principal " + principal, null);
            }
            return authenticated;
        }
    }

    private Map<String, String> jaasOptions() {
        Map<String, String> options = new HashMap<>();
        options.put("useKeyTab", "true");
        options.put("keyTab", keytabPath);
        options.put("principal", principal);
        options.put("storeKey", "true");
        options.put("doNotPrompt", "true");
        options.put("refreshKrb5Config", "true");
        options.put("isInitiator", "true");
        options.put("debug", Boolean.toString(Boolean.getBoolean("kudu.jaas.debug")));
        return options;
    }

    private void applyKrb5Config() {
        if (!krb5ConfPath.isEmpty()) {
            System.setProperty("java.security.krb5.conf", krb5ConfPath);
        } else if (INITIAL_KRB5_CONF == null) {
            System.clearProperty("java.security.krb5.conf");
        } else {
            System.setProperty("java.security.krb5.conf", INITIAL_KRB5_CONF);
        }
    }

    private void validateCredentialFiles() {
        Path keytab;
        try {
            keytab = Paths.get(keytabPath);
        } catch (InvalidPathException e) {
            throw WorkerException.kerberosAuthFailed("invalid Kerberos keytab path: " + keytabPath, e);
        }
        if (!Files.isRegularFile(keytab) || !Files.isReadable(keytab)) {
            throw WorkerException.kerberosAuthFailed("Kerberos keytab is not readable: " + keytabPath, null);
        }
        if (!krb5ConfPath.isEmpty()) {
            Path krb5Conf;
            try {
                krb5Conf = Paths.get(krb5ConfPath);
            } catch (InvalidPathException e) {
                throw WorkerException.kerberosAuthFailed(
                        "invalid Kerberos krb5.conf path: " + krb5ConfPath, e);
            }
            if (!Files.isRegularFile(krb5Conf) || !Files.isReadable(krb5Conf)) {
                throw WorkerException.kerberosAuthFailed(
                        "Kerberos krb5.conf is not readable: " + krb5ConfPath, null);
            }
        }
    }

    private static void replaceCredentials(Subject target, Subject fresh) {
        Set<Object> targetCredentials = target.getPrivateCredentials();
        Set<Object> freshCredentials = new HashSet<>(fresh.getPrivateCredentials());
        synchronized (targetCredentials) {
            targetCredentials.addAll(freshCredentials);
            targetCredentials.removeIf(credential ->
                    isKerberosCredential(credential) && !freshCredentials.contains(credential));
        }
        if (target.getPrincipals(KerberosPrincipal.class).isEmpty()) {
            target.getPrincipals().addAll(fresh.getPrincipals());
        }
    }

    private static boolean isKerberosCredential(Object credential) {
        return credential instanceof KerberosTicket || credential instanceof KerberosKey
                || credential instanceof KeyTab;
    }

    private static KerberosTicket findTgt(Subject subject) {
        Set<KerberosTicket> tickets = subject.getPrivateCredentials(KerberosTicket.class);
        synchronized (tickets) {
            for (KerberosTicket ticket : tickets) {
                KerberosPrincipal server = ticket.getServer();
                if (server != null && server.getName().startsWith("krbtgt/")) {
                    return ticket;
                }
            }
        }
        return null;
    }

    private static String requirePrincipal(String value) {
        String normalized = value == null ? "" : value.trim();
        if (normalized.isEmpty()) {
            throw WorkerException.badRequest("kerberos_principal is required when Kerberos is enabled");
        }
        boolean hasWhitespace = normalized.chars().anyMatch(c -> Character.isWhitespace(c));
        if (normalized.length() > 512 || containsControlChars(normalized) || hasWhitespace) {
            throw WorkerException.badRequest("invalid kerberos_principal");
        }
        return normalized;
    }

    private static String requireAbsolutePath(String value, String field) {
        String normalized = value == null ? "" : value.trim();
        if (normalized.isEmpty()) {
            throw WorkerException.badRequest(field + " is required when Kerberos is enabled");
        }
        if (normalized.length() > 1024 || containsControlChars(normalized) || !normalized.startsWith("/")) {
            throw WorkerException.badRequest(field + " must be an absolute path");
        }
        return normalized;
    }

    private static boolean containsControlChars(String value) {
        return value.chars().anyMatch(c -> c < 0x20 || c == 0x7f);
    }

    private static String shortMessage(Throwable throwable) {
        Throwable cause = throwable;
        while (cause.getCause() != null && cause.getCause() != cause) {
            cause = cause.getCause();
        }
        String message = cause.getMessage();
        if (message == null || message.isBlank()) {
            message = cause.getClass().getSimpleName();
        }
        String normalized = message.replace('\r', ' ').replace('\n', ' ').trim();
        return normalized.length() > 300 ? normalized.substring(0, 300) : normalized;
    }
}
