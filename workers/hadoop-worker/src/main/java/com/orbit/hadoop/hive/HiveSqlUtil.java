package com.orbit.hadoop.hive;

import com.orbit.hadoop.model.WorkerException;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Hive 标识符/类型/字面量校验与只读 SQL 守卫，防止通过结构化表单注入任意 SQL。
 */
public final class HiveSqlUtil {

    private static final Pattern IDENTIFIER = Pattern.compile("^[A-Za-z_][A-Za-z0-9_]*$");
    private static final Pattern FORBIDDEN_KEYWORD = Pattern.compile(
            "(?i)\\b(INSERT|UPDATE|DELETE|DROP|ALTER|CREATE|TRUNCATE|GRANT|REVOKE|LOAD|SET|MSCK|ANALYZE|MERGE|REPLACE|CALL|USE|DFS|ADD|COMPUTE|EXPORT|IMPORT|OVERWRITE|INTO|DIRECTORY)\\b");
    private static final Set<String> READ_ONLY_LEADERS = Set.of(
            "SELECT", "WITH", "SHOW", "DESCRIBE", "DESC", "EXPLAIN");
    private static final Set<String> SIMPLE_TYPES = Set.of(
            "string", "int", "integer", "bigint", "smallint", "tinyint", "float", "double",
            "boolean", "date", "timestamp", "binary");
    private static final Set<String> PARAM_TYPES = Set.of("varchar", "char", "decimal");

    private HiveSqlUtil() {
    }

    public static String requireIdentifier(String raw, String field) {
        if (raw == null) {
            throw WorkerException.badRequest(field + " is required");
        }
        String value = raw.trim();
        if (!IDENTIFIER.matcher(value).matches() || value.length() > 128) {
            throw WorkerException.badRequest("invalid " + field + ": " + raw);
        }
        return value;
    }

    public static String quoteIdentifier(String raw, String field) {
        return "`" + requireIdentifier(raw, field) + "`";
    }

    public static String quoteLiteral(String value) {
        if (value == null) {
            return "NULL";
        }
        String escaped = value.replace("\\", "\\\\").replace("'", "\\'");
        return "'" + escaped + "'";
    }

    public static String normalizeType(String raw) {
        if (raw == null || raw.isBlank()) {
            throw WorkerException.badRequest("column type is required");
        }
        TypeParser parser = new TypeParser(raw.trim().toLowerCase(Locale.ROOT));
        String type = parser.parseType();
        parser.skipWhitespace();
        if (!parser.eof()) {
            throw WorkerException.badRequest("invalid column type: " + raw);
        }
        return type;
    }

    /**
     * 只允许单条只读语句：首关键字白名单，去掉字符串字面量和反引号标识符后再拦截写关键字与多语句。
     */
    public static String guardReadOnly(String raw) {
        if (raw == null || raw.isBlank()) {
            throw WorkerException.badRequest("sql is required");
        }
        if (raw.length() > 20000) {
            throw WorkerException.badRequest("sql exceeds 20000 characters");
        }
        for (int index = 0; index < raw.length(); index++) {
            char c = raw.charAt(index);
            if (c < 0x20 && c != '\t' && c != '\n' && c != '\r') {
                throw WorkerException.badRequest("sql contains control characters");
            }
        }
        String masked = maskLiteralsAndCheckComments(raw);
        String trimmed = masked.trim();
        while (trimmed.endsWith(";")) {
            trimmed = trimmed.substring(0, trimmed.length() - 1).trim();
        }
        if (trimmed.isEmpty()) {
            throw WorkerException.badRequest("sql is required");
        }
        if (trimmed.indexOf(';') >= 0) {
            throw WorkerException.badRequest("only one read-only SQL statement is allowed");
        }
        int firstEnd = 0;
        while (firstEnd < trimmed.length() && Character.isLetter(trimmed.charAt(firstEnd))) {
            firstEnd++;
        }
        if (firstEnd == 0) {
            throw WorkerException.badRequest("only read-only SQL statements are allowed");
        }
        String leader = trimmed.substring(0, firstEnd).toUpperCase(Locale.ROOT);
        if (!READ_ONLY_LEADERS.contains(leader)) {
            throw WorkerException.badRequest("only read-only SQL statements are allowed");
        }
        Matcher matcher = FORBIDDEN_KEYWORD.matcher(trimmed);
        if (matcher.find()) {
            throw WorkerException.badRequest("write or session-change SQL is not allowed: " + matcher.group(1));
        }
        String sql = raw.trim();
        while (sql.endsWith(";")) {
            sql = sql.substring(0, sql.length() - 1).trim();
        }
        return sql;
    }

    private static String maskLiteralsAndCheckComments(String sql) {
        StringBuilder masked = new StringBuilder(sql.length());
        char quote = 0;
        for (int index = 0; index < sql.length(); index++) {
            char c = sql.charAt(index);
            if (quote != 0) {
                if (c == '\\' && quote != '`' && index + 1 < sql.length()) {
                    masked.append(' ').append(' ');
                    index++;
                    continue;
                }
                if (c == quote) {
                    if (index + 1 < sql.length() && sql.charAt(index + 1) == quote && quote != '`') {
                        masked.append(' ').append(' ');
                        index++;
                        continue;
                    }
                    quote = 0;
                }
                masked.append(' ');
                continue;
            }
            if (c == '\'' || c == '"' || c == '`') {
                quote = c;
                masked.append(' ');
                continue;
            }
            if (c == '-' && index + 1 < sql.length() && sql.charAt(index + 1) == '-') {
                throw WorkerException.badRequest("SQL comments are not allowed");
            }
            if (c == '/' && index + 1 < sql.length() && sql.charAt(index + 1) == '*') {
                throw WorkerException.badRequest("SQL comments are not allowed");
            }
            masked.append(c);
        }
        if (quote != 0) {
            throw WorkerException.badRequest("unterminated quoted literal in SQL");
        }
        return masked.toString();
    }

    /**
     * 修复 CDH6 SHOW CREATE TABLE 中 struct 字段名缺少反引号的问题，用于展示与结构解析。
     */
    public static String normalizeCdh6Structs(String sql) {
        if (sql == null || !sql.toLowerCase(Locale.ROOT).contains("struct<")) {
            return sql;
        }
        StringBuilder result = new StringBuilder();
        int cursor = 0;
        while (true) {
            int start = indexOfIgnoreCase(sql, "struct<", cursor);
            if (start < 0) {
                result.append(sql.substring(cursor));
                break;
            }
            result.append(sql, cursor, start);
            int openIndex = start + "struct".length();
            int closeIndex = findMatchingAngle(sql, openIndex);
            if (closeIndex < 0) {
                result.append(sql.substring(start));
                break;
            }
            String content = sql.substring(openIndex + 1, closeIndex);
            List<String> fields = splitTopLevel(content, ',');
            List<String> normalizedFields = new ArrayList<>();
            for (String field : fields) {
                String trimmed = field.trim();
                int colon = topLevelColon(trimmed);
                if (colon < 0) {
                    normalizedFields.add(trimmed);
                    continue;
                }
                String name = trimmed.substring(0, colon).trim();
                String type = trimmed.substring(colon + 1).trim();
                if (!name.startsWith("`")) {
                    name = "`" + name + "`";
                }
                normalizedFields.add(name + ":" + normalizeCdh6Structs(type));
            }
            result.append("struct<").append(String.join(",", normalizedFields)).append(">");
            cursor = closeIndex + 1;
        }
        return result.toString();
    }

    private static int indexOfIgnoreCase(String text, String needle, int from) {
        int limit = text.length() - needle.length();
        for (int index = Math.max(from, 0); index <= limit; index++) {
            if (text.regionMatches(true, index, needle, 0, needle.length())) {
                return index;
            }
        }
        return -1;
    }

    private static int findMatchingAngle(String text, int openIndex) {
        int depth = 0;
        char quote = 0;
        for (int index = openIndex; index < text.length(); index++) {
            char c = text.charAt(index);
            if (quote != 0) {
                if (c == '\\' && index + 1 < text.length()) {
                    index++;
                } else if (c == quote) {
                    quote = 0;
                }
                continue;
            }
            if (c == '\'' || c == '"' || c == '`') {
                quote = c;
            } else if (c == '<') {
                depth++;
            } else if (c == '>') {
                depth--;
                if (depth == 0) {
                    return index;
                }
            }
        }
        return -1;
    }

    private static List<String> splitTopLevel(String text, char separator) {
        List<String> parts = new ArrayList<>();
        int depth = 0;
        char quote = 0;
        int start = 0;
        for (int index = 0; index < text.length(); index++) {
            char c = text.charAt(index);
            if (quote != 0) {
                if (c == '\\' && index + 1 < text.length()) {
                    index++;
                } else if (c == quote) {
                    quote = 0;
                }
                continue;
            }
            if (c == '\'' || c == '"' || c == '`') {
                quote = c;
            } else if (c == '<' || c == '(') {
                depth++;
            } else if (c == '>' || c == ')') {
                if (depth > 0) {
                    depth--;
                }
            } else if (c == separator && depth == 0) {
                parts.add(text.substring(start, index));
                start = index + 1;
            }
        }
        if (start < text.length()) {
            parts.add(text.substring(start));
        }
        return parts;
    }

    private static int topLevelColon(String field) {
        int depth = 0;
        char quote = 0;
        for (int index = 0; index < field.length(); index++) {
            char c = field.charAt(index);
            if (quote != 0) {
                if (c == '\\' && index + 1 < field.length()) {
                    index++;
                } else if (c == quote) {
                    quote = 0;
                }
                continue;
            }
            if (c == '\'' || c == '"' || c == '`') {
                quote = c;
            } else if (c == '<' || c == '(') {
                depth++;
            } else if (c == '>' || c == ')') {
                if (depth > 0) {
                    depth--;
                }
            } else if (c == ':' && depth == 0) {
                return index;
            }
        }
        return -1;
    }

    private static final class TypeParser {
        private final String text;
        private int position;

        private TypeParser(String text) {
            this.text = text;
        }

        private boolean eof() {
            return position >= text.length();
        }

        private void skipWhitespace() {
            while (!eof() && Character.isWhitespace(text.charAt(position))) {
                position++;
            }
        }

        private String parseType() {
            skipWhitespace();
            String token = readWord();
            if (token.isEmpty()) {
                throw WorkerException.badRequest("invalid column type: " + text);
            }
            if (SIMPLE_TYPES.contains(token)) {
                return token;
            }
            if (PARAM_TYPES.contains(token)) {
                skipWhitespace();
                if (!eof() && text.charAt(position) == '(') {
                    position++;
                    String params = readDigitsAndComma();
                    skipWhitespace();
                    if (eof() || text.charAt(position) != ')') {
                        throw WorkerException.badRequest("invalid column type: " + text);
                    }
                    position++;
                    return token + "(" + params + ")";
                }
                if ("varchar".equals(token) || "char".equals(token) || "decimal".equals(token)) {
                    return token;
                }
                throw WorkerException.badRequest("invalid column type: " + text);
            }
            if ("array".equals(token)) {
                expect('<');
                String element = parseType();
                expect('>');
                return "array<" + element + ">";
            }
            if ("map".equals(token)) {
                expect('<');
                String key = parseType();
                expect(',');
                String value = parseType();
                expect('>');
                return "map<" + key + "," + value + ">";
            }
            if ("struct".equals(token)) {
                expect('<');
                List<String> fields = new ArrayList<>();
                while (true) {
                    skipWhitespace();
                    String name = readWord();
                    if (name.isEmpty()) {
                        throw WorkerException.badRequest("invalid column type: " + text);
                    }
                    expect(':');
                    String type = parseType();
                    fields.add(name + ":" + type);
                    skipWhitespace();
                    if (!eof() && text.charAt(position) == ',') {
                        position++;
                        continue;
                    }
                    break;
                }
                expect('>');
                return "struct<" + String.join(",", fields) + ">";
            }
            throw WorkerException.badRequest("unsupported column type: " + text);
        }

        private String readWord() {
            skipWhitespace();
            if (eof()) {
                return "";
            }
            char first = text.charAt(position);
            if (!Character.isLetter(first) && first != '_') {
                return "";
            }
            int start = position;
            position++;
            while (!eof() && (Character.isLetterOrDigit(text.charAt(position)) || text.charAt(position) == '_')) {
                position++;
            }
            return text.substring(start, position);
        }

        private String readDigitsAndComma() {
            int start = position;
            while (!eof()) {
                char c = text.charAt(position);
                if (Character.isDigit(c) || c == ',' || Character.isWhitespace(c)) {
                    position++;
                } else {
                    break;
                }
            }
            String value = text.substring(start, position).replaceAll("\\s+", "");
            if (!value.matches("\\d+(,\\d+)?")) {
                throw WorkerException.badRequest("invalid column type parameters");
            }
            return value;
        }

        private void expect(char expected) {
            skipWhitespace();
            if (eof() || text.charAt(position) != expected) {
                throw WorkerException.badRequest("invalid column type: " + text);
            }
            position++;
        }
    }
}
