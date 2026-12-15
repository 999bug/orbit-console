package com.orbit.hadoop.job;

import com.orbit.hadoop.model.WorkerException;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.io.EOFException;
import java.net.ConnectException;
import java.net.NoRouteToHostException;
import java.net.SocketTimeoutException;
import java.net.UnknownHostException;

/**
 * 把数据源客户端的底层异常映射为稳定的 Worker 错误码，同时保留上游原始消息便于排障。
 */
public final class ErrorTranslator {

    private static final Logger log = LoggerFactory.getLogger(ErrorTranslator.class);

    private ErrorTranslator() {
    }

    public static WorkerException translate(String prefix, Throwable throwable) {
        Throwable current = throwable;
        while (current != null) {
            if (current instanceof WorkerException workerException) {
                return workerException;
            }
            if (current instanceof InterruptedException) {
                Thread.currentThread().interrupt();
                return WorkerException.canceled("job was canceled");
            }
            String simpleName = current.getClass().getSimpleName();
            String message = current.getMessage() == null ? "" : current.getMessage();
            if (simpleName.contains("NotFound") || message.contains("FileNotFoundException")) {
                return WorkerException.notFound(prefix + ": " + safeMessage(current));
            }
            if (simpleName.contains("AlreadyExists") || message.contains("FileAlreadyExistsException")) {
                return WorkerException.conflict("RESOURCE_EXISTS",
                        prefix + " resource already exists: " + safeMessage(current));
            }
            if (simpleName.equals("AccessControlException") || message.contains("Access denied")
                    || message.contains("Permission denied") || message.contains("not authorized")) {
                return WorkerException.datasourceError(prefix + "_PERMISSION_DENIED",
                        prefix + " permission denied: " + safeMessage(current), current);
            }
            if (current instanceof ConnectException || current instanceof UnknownHostException
                    || current instanceof NoRouteToHostException) {
                return WorkerException.datasourceUnavailable(prefix + "_UNAVAILABLE",
                        prefix + " is unavailable: " + safeMessage(current), current);
            }
            if (current instanceof SocketTimeoutException || current instanceof EOFException
                    || simpleName.contains("Timeout") || message.contains("timed out")) {
                return WorkerException.datasourceTimeout(prefix + "_TIMEOUT",
                        prefix + " request timed out: " + safeMessage(current), current);
            }
            if (current instanceof java.io.IOException
                    && (message.contains("Connection refused") || message.contains("Connection reset")
                    || message.contains("StandbyException") || message.contains("SafeMode")
                    || message.contains("No live nodes"))) {
                return WorkerException.datasourceUnavailable(prefix + "_UNAVAILABLE",
                        prefix + " is unavailable: " + safeMessage(current), current);
            }
            if (current instanceof java.sql.SQLException sqlException && "08S01".equals(sqlException.getSQLState())) {
                return WorkerException.datasourceUnavailable(prefix + "_UNAVAILABLE",
                        prefix + " is unavailable: " + safeMessage(current), current);
            }
            current = current.getCause() == current ? null : current.getCause();
        }
        log.debug("untranslated {} error", prefix, throwable);
        return WorkerException.datasourceError(prefix + "_ERROR",
                prefix + " operation failed: " + safeMessage(throwable), throwable);
    }

    public static String safeMessage(Throwable throwable) {
        Throwable cause = throwable;
        while (cause.getCause() != null && cause.getCause() != cause) {
            cause = cause.getCause();
        }
        String message = cause.getMessage();
        if (message == null || message.isBlank()) {
            message = cause.getClass().getSimpleName();
        }
        String normalized = message.replace('\r', ' ').replace('\n', ' ').trim();
        if (normalized.length() > 600) {
            normalized = normalized.substring(0, 600);
        }
        return normalized;
    }
}
