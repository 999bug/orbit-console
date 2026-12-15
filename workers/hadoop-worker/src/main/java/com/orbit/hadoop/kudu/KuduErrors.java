package com.orbit.hadoop.kudu;

import com.orbit.hadoop.model.WorkerException;
import org.apache.kudu.client.KuduException;
import org.apache.kudu.client.Status;
import org.ietf.jgss.GSSException;

import javax.security.auth.login.LoginException;
import java.util.Locale;
import java.util.concurrent.TimeoutException;

/**
 * 将 Kudu SDK 异常翻译成与传输无关的作业错误。
 */
public final class KuduErrors {

    private KuduErrors() {
    }

    public static WorkerException translate(Throwable throwable, String context) {
        if (throwable == null) {
            return WorkerException.internal(context + ": unknown error", null);
        }
        for (Throwable cause = throwable; cause != null; cause = nextCause(cause)) {
            if (cause instanceof WorkerException worker) {
                return worker;
            }
        }
        for (Throwable cause = throwable; cause != null; cause = nextCause(cause)) {
            if (cause instanceof GSSException || cause instanceof LoginException) {
                return WorkerException.kerberosAuthFailed(
                        context + ": Kerberos authentication failed (" + shortMessage(cause) + ")", throwable);
            }
        }
        Throwable cause = throwable;
        while (cause != null) {
            if (cause instanceof KuduException kudu) {
                return fromKudu(kudu, context);
            }
            if (cause instanceof InterruptedException interrupted) {
                Thread.currentThread().interrupt();
                return new WorkerException("OPERATION_INTERRUPTED", context + ": operation interrupted", false,
                        interrupted);
            }
            if (cause instanceof TimeoutException timeout) {
                return WorkerException.timeout(context + ": operation timed out", timeout);
            }
            cause = nextCause(cause);
        }
        String message = shortMessage(throwable);
        if (message.toLowerCase(Locale.ROOT).contains("not found")) {
            return WorkerException.notFound(context + ": table not found (" + message + ")");
        }
        return WorkerException.internal(context + ": " + message, throwable);
    }

    private static Throwable nextCause(Throwable cause) {
        Throwable parent = cause.getCause();
        return parent == cause ? null : parent;
    }

    private static WorkerException fromKudu(KuduException exception, String context) {
        String message = context + ": " + shortMessage(exception);
        Status status = exception.getStatus();
        if (status == null) {
            return new WorkerException("KUDU_ERROR", message, true, exception);
        }
        if (status.isNotFound()) {
            return WorkerException.notFound(message);
        }
        if (status.isAlreadyPresent()) {
            return WorkerException.conflict("TABLE_EXISTS", message);
        }
        if (status.isTimedOut()) {
            return WorkerException.timeout(message, exception);
        }
        if (status.isInvalidArgument() || status.isIllegalState()) {
            return WorkerException.badRequest(message);
        }
        if (status.isNotSupported() || status.isImmutable() || status.isConfigurationError()) {
            return WorkerException.unsupported(message);
        }
        if (status.isNotAuthorized()) {
            return new WorkerException("KUDU_FORBIDDEN", message, false, exception);
        }
        if (status.isServiceUnavailable() || status.isNetworkError() || status.isUninitialized()
                || status.isAborted() || status.isIncomplete()) {
            return WorkerException.unavailable(message, exception);
        }
        return new WorkerException("KUDU_ERROR", message, true, exception);
    }

    private static String shortMessage(Throwable throwable) {
        String message = throwable.getMessage();
        if (message == null || message.isBlank()) {
            message = throwable.getClass().getSimpleName();
        }
        String normalized = message.replace('\r', ' ').replace('\n', ' ').trim();
        return normalized.length() > 1000 ? normalized.substring(0, 1000) : normalized;
    }
}
