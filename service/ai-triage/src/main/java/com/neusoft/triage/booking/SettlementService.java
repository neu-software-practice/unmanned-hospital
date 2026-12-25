package com.neusoft.triage.booking;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import com.neusoft.triage.ApiException;
import java.util.List;
import java.util.Objects;
import java.util.UUID;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Isolation;
import org.springframework.transaction.annotation.Transactional;

@Service
class SettlementService {
    private static final long LEASE_MS = 30_000;
    private final JdbcClient jdbc;
    private final ObjectMapper json;

    SettlementService(JdbcClient jdbc, ObjectMapper json) {
        this.jdbc = jdbc;
        this.json = json;
    }

    record Task(String encounterId, String patientId, String prescriptionId, String leaseId,
                long totalAmountCents, List<Prescription.Item> items) {}

    record Ack(String prescriptionId, String leaseId, String status, String orderNo, String errorMessage) {
        Ack {
            if (orderNo != null && orderNo.isBlank()) orderNo = null;
            if (errorMessage != null && errorMessage.isBlank()) errorMessage = null;
        }

        void validate() {
            if (prescriptionId == null || !prescriptionId.matches("RX_[A-Za-z0-9_-]{1,61}")
                    || leaseId == null || leaseId.isBlank() || leaseId.length() > 64
                    || (errorMessage != null && errorMessage.codePointCount(0, errorMessage.length()) > 500)) {
                throw new ApiException(40001, "无效的处方结算回执");
            }
            if ("ORDERED".equals(status)) {
                if (orderNo == null || !orderNo.matches("ORD_[A-Za-z0-9_-]{1,60}") || errorMessage != null) {
                    throw new ApiException(40001, "无效的结算订单");
                }
            } else if (orderNo != null || !("RETRY".equals(status) || ("FAILED".equals(status) && errorMessage != null))) {
                throw new ApiException(40001, "无效的结算状态或失败原因");
            }
        }
    }

    private record Delivery(String encounterId, String patientId, String leaseId, long availableAt,
                            int attempts, String status, String orderNo, String errorMessage) {}

    // available_at_ms is the lease deadline while a worker owns the row and the next retry time otherwise.
    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Task claim() {
        long now = System.currentTimeMillis();
        String lease = UUID.randomUUID().toString();
        var task = jdbc.sql("""
                SELECT p.encounter_id, p.prescription_id, p.total_amount_cents, p.items, a.patient_id
                  FROM ai_triage_prescription_outbox p
                  JOIN ai_triage_encounters e ON e.encounter_id = p.encounter_id
                  JOIN ai_triage_appointments a ON a.appointment_id = e.appointment_id
                 WHERE p.status = 'PENDING' AND p.available_at_ms <= :now
                 ORDER BY p.available_at_ms, p.prescription_id LIMIT 1 FOR UPDATE SKIP LOCKED
                """).param("now", now)
                .query((rs, n) -> new Task(rs.getString("encounter_id"), rs.getString("patient_id"),
                        rs.getString("prescription_id"), lease, rs.getLong("total_amount_cents"),
                        Prescription.readItems(json, rs.getString("items"))))
                .optional();
        if (task.isEmpty()) {
            return null;
        }
        jdbc.sql("""
                UPDATE ai_triage_prescription_outbox
                   SET lease_id = :lease, available_at_ms = :expires, attempts = attempts + 1
                 WHERE prescription_id = :rx
                """).param("lease", lease).param("expires", now + LEASE_MS)
                .param("rx", task.get().prescriptionId()).update();
        return task.get();
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public void acknowledge(Ack ack) {
        ack.validate();
        var row = jdbc.sql("""
                SELECT p.*, a.patient_id
                  FROM ai_triage_prescription_outbox p
                  JOIN ai_triage_encounters e ON e.encounter_id = p.encounter_id
                  JOIN ai_triage_appointments a ON a.appointment_id = e.appointment_id
                 WHERE p.prescription_id = :rx FOR UPDATE
                """).param("rx", ack.prescriptionId())
                .query((rs, n) -> new Delivery(rs.getString("encounter_id"), rs.getString("patient_id"),
                        rs.getString("lease_id"), rs.getLong("available_at_ms"), rs.getInt("attempts"),
                        rs.getString("status"), rs.getString("order_no"), rs.getString("error_message")))
                .optional().orElseThrow(() -> new ApiException(40401, "结算任务不存在"));
        if (!ack.leaseId().equals(row.leaseId())) {
            throw new ApiException(40901, "结算任务租约不匹配");
        }
        if (!"PENDING".equals(row.status())) {
            if (ack.status().equals(row.status()) && Objects.equals(ack.orderNo(), row.orderNo())
                    && Objects.equals(ack.errorMessage(), row.errorMessage())) {
                return;
            }
            throw new ApiException(40901, "结算任务已结束");
        }
        long now = System.currentTimeMillis();
        if (row.availableAt() <= now) {
            throw new ApiException(40901, "结算任务租约已过期");
        }
        if ("RETRY".equals(ack.status())) {
            long delay = Math.min(60_000L, 3_000L << Math.min(row.attempts() - 1, 5));
            jdbc.sql("""
                    UPDATE ai_triage_prescription_outbox SET lease_id = NULL, available_at_ms = :next
                     WHERE prescription_id = :rx
                    """).param("next", now + delay).param("rx", ack.prescriptionId()).update();
            return;
        }
        jdbc.sql("""
                UPDATE ai_triage_prescription_outbox
                   SET status = :status, order_no = :order, error_message = :error
                 WHERE prescription_id = :rx
                """).param("status", ack.status()).param("order", ack.orderNo())
                .param("error", ack.errorMessage()).param("rx", ack.prescriptionId()).update();
        updatePatientRecord(row, ack);
    }

    private void updatePatientRecord(Delivery row, Ack ack) {
        String raw = jdbc.sql("""
                SELECT body FROM ai_triage_care_documents
                 WHERE patient_id = :patient AND kind = 'RECORD' AND document_id = :id AND demo = FALSE FOR UPDATE
                """).param("patient", row.patientId()).param("id", row.encounterId()).query(String.class).single();
        try {
            ObjectNode doc = json.readValue(raw, ObjectNode.class);
            if (!(doc.get("prescription") instanceof ObjectNode rx)
                    || !ack.prescriptionId().equals(rx.path("prescription_id").textValue())) {
                throw new IllegalStateException("门诊记录与处方不匹配");
            }
            rx.put("status", ack.status()).put("order_no", ack.orderNo()).put("error_message", ack.errorMessage());
            jdbc.sql("""
                    UPDATE ai_triage_care_documents SET body = :body
                     WHERE patient_id = :patient AND kind = 'RECORD' AND document_id = :id AND demo = FALSE
                    """).param("body", json.writeValueAsString(doc))
                    .param("patient", row.patientId()).param("id", row.encounterId()).update();
        } catch (JsonProcessingException e) {
            throw new IllegalStateException("结算结果无法写入门诊记录", e);
        }
    }
}
