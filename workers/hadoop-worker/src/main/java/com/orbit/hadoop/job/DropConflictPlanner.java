package com.orbit.hadoop.job;

import com.orbit.hadoop.kudu.TableNameUtil;
import com.orbit.hadoop.kudu.TablePrefixMatcher;
import com.orbit.hadoop.kudu.TableSuffixMatcher;

import java.util.HashSet;
import java.util.List;
import java.util.Set;

/**
 * 批量删除前的纯冲突规划；运行中的资源键由调用方按集群显式传入。
 */
public final class DropConflictPlanner {

    private DropConflictPlanner() {
    }

    public static String forPrefix(List<String> runningKeys, String prefix, List<String> tables) {
        Set<String> targets = new HashSet<>(tables == null ? List.of() : tables);
        for (String key : safeKeys(runningKeys)) {
            if (key.startsWith(JobResourceKeys.TABLE_KEY)) {
                String table = key.substring(JobResourceKeys.TABLE_KEY.length());
                if (targets.contains(table) || TablePrefixMatcher.matches(prefix, table)) {
                    return "table " + table + " has a running destructive job";
                }
            } else if (key.startsWith(JobResourceKeys.DB_KEY)) {
                String db = key.substring(JobResourceKeys.DB_KEY.length());
                if (TablePrefixMatcher.overlaps(prefix, db + ".")) {
                    return "database " + db + " has a running drop job";
                }
            } else if (key.startsWith(JobResourceKeys.PREFIX_KEY)) {
                String other = key.substring(JobResourceKeys.PREFIX_KEY.length());
                if (TablePrefixMatcher.overlaps(prefix, other)) {
                    return "overlapping prefix " + other + " has a running drop job";
                }
            } else if (key.startsWith(JobResourceKeys.SUFFIX_KEY)) {
                String suffix = key.substring(JobResourceKeys.SUFFIX_KEY.length());
                if (anyMatchesSuffix(tables, suffix)) {
                    return "suffix " + suffix + " has a running drop job";
                }
            }
        }
        return null;
    }

    public static String forSuffix(List<String> runningKeys, String suffix, List<String> tables) {
        Set<String> targets = new HashSet<>(tables == null ? List.of() : tables);
        for (String key : safeKeys(runningKeys)) {
            if (key.startsWith(JobResourceKeys.TABLE_KEY)) {
                String table = key.substring(JobResourceKeys.TABLE_KEY.length());
                if (targets.contains(table) || TableSuffixMatcher.matches(suffix, table)) {
                    return "table " + table + " has a running destructive job";
                }
            } else if (key.startsWith(JobResourceKeys.DB_KEY)) {
                String db = key.substring(JobResourceKeys.DB_KEY.length());
                if (anyInDb(tables, db)) {
                    return "database " + db + " has a running drop job";
                }
            } else if (key.startsWith(JobResourceKeys.PREFIX_KEY)) {
                String prefix = key.substring(JobResourceKeys.PREFIX_KEY.length());
                if (anyMatchesPrefix(tables, prefix)) {
                    return "prefix " + prefix + " has a running drop job";
                }
            } else if (key.startsWith(JobResourceKeys.SUFFIX_KEY)) {
                String other = key.substring(JobResourceKeys.SUFFIX_KEY.length());
                if (TableSuffixMatcher.overlaps(suffix, other)) {
                    return "overlapping suffix " + other + " has a running drop job";
                }
            }
        }
        return null;
    }

    public static String forDb(List<String> runningKeys, String db, List<String> tables) {
        for (String key : safeKeys(runningKeys)) {
            if (key.startsWith(JobResourceKeys.TABLE_KEY)) {
                String table = key.substring(JobResourceKeys.TABLE_KEY.length());
                if (db.equalsIgnoreCase(TableNameUtil.dbOf(table))) {
                    return "database " + db + " contains a table with a running destructive job";
                }
            } else if (key.startsWith(JobResourceKeys.DB_KEY)) {
                String other = key.substring(JobResourceKeys.DB_KEY.length());
                if (db.equalsIgnoreCase(other)) {
                    return "database " + db + " has a running drop job";
                }
            } else if (key.startsWith(JobResourceKeys.PREFIX_KEY)) {
                String prefix = key.substring(JobResourceKeys.PREFIX_KEY.length());
                if (TablePrefixMatcher.overlaps(prefix, db + ".")) {
                    return "prefix " + prefix + " overlaps database " + db;
                }
            } else if (key.startsWith(JobResourceKeys.SUFFIX_KEY)) {
                String suffix = key.substring(JobResourceKeys.SUFFIX_KEY.length());
                if (anyMatchesSuffix(tables, suffix)) {
                    return "suffix " + suffix + " overlaps database " + db;
                }
            }
        }
        return null;
    }

    private static List<String> safeKeys(List<String> keys) {
        return keys == null ? List.of() : keys;
    }

    private static boolean anyInDb(List<String> tables, String db) {
        if (tables == null) {
            return false;
        }
        for (String table : tables) {
            if (db.equalsIgnoreCase(TableNameUtil.dbOf(table))) {
                return true;
            }
        }
        return false;
    }

    private static boolean anyMatchesPrefix(List<String> tables, String prefix) {
        if (tables == null) {
            return false;
        }
        for (String table : tables) {
            if (TablePrefixMatcher.matches(prefix, table)) {
                return true;
            }
        }
        return false;
    }

    private static boolean anyMatchesSuffix(List<String> tables, String suffix) {
        if (tables == null) {
            return false;
        }
        for (String table : tables) {
            if (TableSuffixMatcher.matches(suffix, table)) {
                return true;
            }
        }
        return false;
    }
}
