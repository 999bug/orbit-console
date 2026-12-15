package com.orbit.hadoop.kudu;

/**
 * 兼容旧 Kudu 调用方与测试的包装类，实现已泛化到 {@link com.orbit.hadoop.security.KerberosLogin}。
 */
public class KerberosLogin extends com.orbit.hadoop.security.KerberosLogin {

    public KerberosLogin(String principal, String keytabPath, String krb5ConfPath) {
        super(principal, keytabPath, krb5ConfPath);
    }
}
