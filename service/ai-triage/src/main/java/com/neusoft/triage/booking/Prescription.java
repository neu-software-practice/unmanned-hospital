package com.neusoft.triage.booking;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.core.type.TypeReference;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.neusoft.triage.ApiException;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;

record Prescription(String prescriptionId, long totalAmountCents, List<Item> items,
                    String status, String orderNo, String errorMessage) {
    record Item(long drugId, int boxes, String drugName, String spec, long unitPriceCents,
                String dosage, String frequency, String duration) {}

    // Only the gateway may supply priced items. Do not deserialize client settlement fields.
    static Prescription parse(JsonNode input) {
        if (input == null || input.isNull()) {
            return null;
        }
        var rows = input.path("items");
        if (!input.isObject() || input.size() != 3 || !rows.isArray() || rows.isEmpty() || rows.size() > 20) {
            throw new ApiException(40001, "每张处方应包含 1 到 20 种药品");
        }
        String id = text(input, "prescription_id", 64);
        if (!id.matches("RX_[A-Za-z0-9_-]{1,61}")) {
            throw new ApiException(40001, "无效的处方编号");
        }
        var items = parseItems(rows, false);
        long total = 0;
        try {
            for (Item item : items) {
                total = Math.addExact(total, Math.multiplyExact(item.boxes(), item.unitPriceCents()));
            }
        } catch (ArithmeticException error) {
            throw new ApiException(40001, "处方金额超出范围");
        }
        if (positive(input, "total_amount_cents") != total) {
            throw new ApiException(40001, "处方金额与明细不符");
        }
        return new Prescription(id, total, items, "PENDING", null, null);
    }

    static List<Item> draftItems(JsonNode rows) {
        if (rows == null) {
            return List.of();
        }
        if (!rows.isArray() || rows.size() > 20) {
            throw new ApiException(40001, "处方草稿最多包含 20 种药品");
        }
        return parseItems(rows, true);
    }

    private static List<Item> parseItems(JsonNode rows, boolean draft) {
        var items = new ArrayList<Item>();
        var seen = new HashSet<Long>();
        for (JsonNode row : rows) {
            long drug = positive(row, "drug_id");
            long boxes = positive(row, "boxes");
            long price = positive(row, "unit_price_cents");
            if (row.size() != 8 || !seen.add(drug) || boxes > 999) {
                throw new ApiException(40001, "处方药品不能重复，每种药品最多 999 盒");
            }
            items.add(new Item(drug, (int) boxes, text(row, "drug_name", 255), text(row, "spec", 255), price,
                    directions(row, "dosage", draft), directions(row, "frequency", draft),
                    directions(row, "duration", draft)));
        }
        return List.copyOf(items);
    }

    private static String directions(JsonNode row, String key, boolean draft) {
        String value = row.path(key).textValue();
        if (draft && value != null && value.length() <= 100 && value.isBlank()) {
            return "";
        }
        return text(row, key, 100);
    }

    private static long positive(JsonNode node, String key) {
        var n = node.path(key);
        if (!n.isIntegralNumber() || !n.canConvertToLong() || n.longValue() <= 0) {
            throw new ApiException(40001, "无效的处方数字字段 " + key);
        }
        return n.longValue();
    }

    private static String text(JsonNode node, String key, int limit) {
        String s = node.path(key).textValue();
        if (s == null || s.isBlank() || s.codePointCount(0, s.length()) > limit) {
            throw new ApiException(40001, "无效的处方文本字段 " + key);
        }
        return s.strip();
    }

    static List<Item> readItems(ObjectMapper json, String items) {
        try {
            return json.readValue(items, new TypeReference<List<Item>>() {});
        } catch (JsonProcessingException error) {
            throw new IllegalStateException("处方明细无法读取", error);
        }
    }
}
