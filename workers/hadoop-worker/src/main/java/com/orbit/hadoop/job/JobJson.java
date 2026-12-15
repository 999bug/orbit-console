package com.orbit.hadoop.job;

import com.fasterxml.jackson.databind.JsonNode;
import com.orbit.hadoop.model.WorkerException;

import java.util.ArrayList;
import java.util.List;

/**
 * 新数据源作业请求的 JSON 字段读取与校验工具，统一抛出 WorkerException.badRequest。
 */
public final class JobJson {

    private JobJson() {
    }

    public static JsonNode requireObject(JsonNode request) {
        if (request == null || request.isNull()) {
            throw WorkerException.badRequest("job request must not be null");
        }
        if (!request.isObject()) {
            throw WorkerException.badRequest("job request must be a JSON object");
        }
        return request;
    }

    public static String requiredText(JsonNode node, String field) {
        String value = optionalText(node, field);
        if (value == null || value.isEmpty()) {
            throw WorkerException.badRequest(field + " is required");
        }
        return value;
    }

    public static String optionalText(JsonNode node, String field) {
        if (node == null) {
            return null;
        }
        JsonNode value = node.get(field);
        if (value == null || value.isNull()) {
            return null;
        }
        if (!value.isTextual()) {
            throw WorkerException.badRequest(field + " must be a string");
        }
        return value.asText().trim();
    }

    public static boolean optionalBool(JsonNode node, String field, boolean defaultValue) {
        if (node == null) {
            return defaultValue;
        }
        JsonNode value = node.get(field);
        if (value == null || value.isNull()) {
            return defaultValue;
        }
        if (!value.isBoolean()) {
            throw WorkerException.badRequest(field + " must be a boolean");
        }
        return value.asBoolean();
    }

    public static int optionalInt(JsonNode node, String field, int defaultValue) {
        if (node == null) {
            return defaultValue;
        }
        JsonNode value = node.get(field);
        if (value == null || value.isNull()) {
            return defaultValue;
        }
        if (!value.isIntegralNumber()) {
            throw WorkerException.badRequest(field + " must be an integer");
        }
        return value.asInt();
    }

    public static int intInRange(JsonNode node, String field, int defaultValue, int min, int max) {
        int value = optionalInt(node, field, defaultValue);
        if (value < min || value > max) {
            throw WorkerException.badRequest(field + " must be between " + min + " and " + max);
        }
        return value;
    }

    public static long optionalLong(JsonNode node, String field, long defaultValue) {
        if (node == null) {
            return defaultValue;
        }
        JsonNode value = node.get(field);
        if (value == null || value.isNull()) {
            return defaultValue;
        }
        if (!value.isIntegralNumber()) {
            throw WorkerException.badRequest(field + " must be an integer");
        }
        return value.asLong();
    }

    public static List<String> optionalTextList(JsonNode node, String field) {
        if (node == null) {
            return List.of();
        }
        JsonNode value = node.get(field);
        if (value == null || value.isNull()) {
            return List.of();
        }
        if (!value.isArray()) {
            throw WorkerException.badRequest(field + " must be an array of strings");
        }
        List<String> result = new ArrayList<>();
        for (JsonNode item : value) {
            if (!item.isTextual()) {
                throw WorkerException.badRequest(field + " must be an array of strings");
            }
            result.add(item.asText());
        }
        return result;
    }

    public static JsonNode optionalNode(JsonNode node, String field) {
        if (node == null) {
            return null;
        }
        JsonNode value = node.get(field);
        return value == null || value.isNull() ? null : value;
    }

    public static void requireConfirm(JsonNode node, String expected) {
        String confirm = optionalText(node, "confirm");
        if (confirm == null || !confirm.equals(expected)) {
            throw WorkerException.confirmationRequired(expected);
        }
    }
}
