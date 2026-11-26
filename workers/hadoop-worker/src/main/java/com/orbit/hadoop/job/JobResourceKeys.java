package com.orbit.hadoop.job;

public final class JobResourceKeys {

    public static final String TABLE_KEY = "t:";
    public static final String DB_KEY = "d:";
    public static final String PREFIX_KEY = "p:";
    public static final String SUFFIX_KEY = "s:";

    private JobResourceKeys() {
    }

    public static String table(String table) {
        return TABLE_KEY + table;
    }

    public static String db(String db) {
        return DB_KEY + db;
    }

    public static String prefix(String prefix) {
        return PREFIX_KEY + prefix;
    }

    public static String suffix(String suffix) {
        return SUFFIX_KEY + suffix;
    }
}
