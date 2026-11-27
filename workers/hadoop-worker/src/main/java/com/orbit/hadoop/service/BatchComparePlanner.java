package com.orbit.hadoop.service;

import com.orbit.hadoop.kudu.TableNameUtil;

import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;
import java.util.TreeSet;

/** 两个库的表按短名配对，取两侧并集以报告缺表/多表。 */
public final class BatchComparePlanner {

    private BatchComparePlanner() {
    }

    public record Pair(String shortName, String leftTable, String rightTable) {
    }

    public static List<String> tablesOfDb(List<String> tables, String db) {
        List<String> result = new ArrayList<>();
        if (tables == null) {
            return result;
        }
        for (String table : tables) {
            if (table != null && !TableNameUtil.isSystemTable(table)
                    && TableNameUtil.dbOf(table).equalsIgnoreCase(db)) {
                result.add(table);
            }
        }
        result.sort(String.CASE_INSENSITIVE_ORDER);
        return result;
    }

    public static List<Pair> plan(List<String> leftTables, List<String> rightTables) {
        Map<String, String> leftByShort = byShortName(leftTables);
        Map<String, String> rightByShort = byShortName(rightTables);
        TreeSet<String> names = new TreeSet<>(String.CASE_INSENSITIVE_ORDER);
        names.addAll(leftByShort.keySet());
        names.addAll(rightByShort.keySet());
        List<Pair> pairs = new ArrayList<>();
        for (String name : names) {
            pairs.add(new Pair(name, leftByShort.get(name), rightByShort.get(name)));
        }
        return pairs;
    }

    private static Map<String, String> byShortName(List<String> tables) {
        Map<String, String> map = new TreeMap<>(String.CASE_INSENSITIVE_ORDER);
        if (tables != null) {
            for (String table : tables) {
                if (table != null && !TableNameUtil.isSystemTable(table)) {
                    map.putIfAbsent(TableNameUtil.shortNameOf(table), table);
                }
            }
        }
        return map;
    }
}
