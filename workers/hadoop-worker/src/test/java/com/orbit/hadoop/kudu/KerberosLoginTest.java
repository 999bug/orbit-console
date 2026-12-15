package com.orbit.hadoop.kudu;

import com.orbit.hadoop.model.WorkerException;
import org.ietf.jgss.GSSException;
import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class KerberosLoginTest {

    @Test
    void validatesRequiredFields() {
        WorkerException missingPrincipal = assertThrows(WorkerException.class,
                () -> new KerberosLogin(" ", "/etc/krb5.keytab", ""));
        assertEquals("VALIDATION_FAILED", missingPrincipal.getCode());

        WorkerException missingKeytab = assertThrows(WorkerException.class,
                () -> new KerberosLogin("orbit@EXAMPLE.COM", "", ""));
        assertEquals("VALIDATION_FAILED", missingKeytab.getCode());

        WorkerException relativeKeytab = assertThrows(WorkerException.class,
                () -> new KerberosLogin("orbit@EXAMPLE.COM", "relative.keytab", ""));
        assertEquals("VALIDATION_FAILED", relativeKeytab.getCode());

        WorkerException relativeKrb5Conf = assertThrows(WorkerException.class,
                () -> new KerberosLogin("orbit@EXAMPLE.COM", "/etc/krb5.keytab", "relative/krb5.conf"));
        assertEquals("VALIDATION_FAILED", relativeKrb5Conf.getCode());

        WorkerException whitespacePrincipal = assertThrows(WorkerException.class,
                () -> new KerberosLogin("orbit @EXAMPLE.COM", "/etc/krb5.keytab", ""));
        assertEquals("VALIDATION_FAILED", whitespacePrincipal.getCode());
    }

    @Test
    void reportsUnreadableKeytab() {
        KerberosLogin login = new KerberosLogin("orbit@EXAMPLE.COM", "/nonexistent-orbit-kerberos-test.keytab", "");
        try {
            WorkerException failure = assertThrows(WorkerException.class, login::login);
            assertEquals("KERBEROS_AUTH_FAILED", failure.getCode());
            assertTrue(failure.getMessage().contains("keytab"));
        } finally {
            login.close();
        }
    }

    @Test
    void translatesGssFailureToKerberosAuthFailed() {
        GSSException gss = new GSSException(GSSException.FAILURE, -1, "message stream modified");
        WorkerException translated = KuduErrors.translate(new RuntimeException("connect", gss), "connect to Kudu");
        assertEquals("KERBEROS_AUTH_FAILED", translated.getCode());
        assertTrue(translated.getMessage().contains("Kerberos authentication failed"));
    }

    @Test
    void rejectsEnabledKerberosWithoutKeytabInConnectionManager() {
        WorkerException failure = assertThrows(WorkerException.class,
                () -> new KuduConnectionManager("master:7051", 1000, 1000, 1000, true,
                        "orbit@EXAMPLE.COM", "", ""));
        assertEquals("VALIDATION_FAILED", failure.getCode());
    }
}
