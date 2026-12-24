package com.neusoft.triage.booking;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import com.neusoft.triage.ApiException;
import java.util.List;
import org.springframework.dao.DuplicateKeyException;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Component;

/** All writes run in the caller's transaction after it has locked the encounter. */
@Component
class PrescriptionLedger {
    record Withdrawal(Prescription prescription, String reason, long withdrawnAtMs) {}

    private final JdbcClient jdbc;
    private final ObjectMapper json;

    PrescriptionLedger(JdbcClient jdbc, ObjectMapper json) {
        this.jdbc = jdbc;
        this.json = json;
    }

    void saveDraft(String id, List<Prescription.Item> items) {
        jdbc.sql("DELETE FROM ai_triage_prescription_drafts WHERE encounter_id = :id").param("id", id).update();
        if (!items.isEmpty()) {
            jdbc.sql("INSERT INTO ai_triage_prescription_drafts (encounter_id, items) VALUES (:id, :items)")
                    .param("id", id).param("items", encode(items)).update();
        }
    }

    void enqueue(String id, Prescription rx) {
        if (jdbc.sql("SELECT COUNT(*) FROM ai_triage_prescription_history WHERE prescription_id = :rx")
                .param("rx", rx.prescriptionId()).query(Long.class).single() > 0) {
            throw new ApiException(40901, "处方编号已使用");
        }
        try {
            jdbc.sql("""
                    INSERT INTO ai_triage_prescription_outbox
                        (prescription_id, encounter_id, total_amount_cents, items, available_at_ms)
                    VALUES (:rx, :id, :amount, :items, :now)
                    """).param("rx", rx.prescriptionId()).param("id", id).param("amount", rx.totalAmountCents())
                    .param("items", encode(rx.items())).param("now", System.currentTimeMillis()).update();
        } catch (DuplicateKeyException e) {
            throw new ApiException(40901, "处方编号已使用");
        }
    }

    List<Withdrawal> history(String id) {
        return jdbc.sql("""
                SELECT snapshot, reason, withdrawn_at_ms FROM ai_triage_prescription_history
                 WHERE encounter_id = :id ORDER BY version DESC
                """).param("id", id).query((rs, n) -> {
                    try {
                        var rx = json.readValue(rs.getString("snapshot"), Prescription.class);
                        return new Withdrawal(rx, rs.getString("reason"), rs.getLong("withdrawn_at_ms"));
                    } catch (JsonProcessingException error) {
                        throw new IllegalStateException("撤方记录无法读取", error);
                    }
                }).list();
    }

    void withdraw(EncounterService.Encounter visit, String reason, String orderStatus) {
        var rx = visit.prescription();
        jdbc.sql("""
                INSERT INTO ai_triage_prescription_history
                    (prescription_id, encounter_id, version, withdrawn_at_ms, reason, order_status, snapshot)
                VALUES (:rx, :id, :version, :now, :reason, :orderStatus, :snapshot)
                """).param("rx", rx.prescriptionId()).param("id", visit.encounterId())
                .param("version", visit.version()).param("now", System.currentTimeMillis())
                .param("reason", reason).param("orderStatus", orderStatus).param("snapshot", encode(rx)).update();
        int removed = jdbc.sql("""
                DELETE FROM ai_triage_prescription_outbox
                 WHERE encounter_id = :id AND prescription_id = :rx AND status IN ('ORDERED', 'FAILED')
                """).param("id", visit.encounterId()).param("rx", rx.prescriptionId()).update();
        if (removed != 1) {
            throw new ApiException(40901, "处方状态已改变，请刷新后核对");
        }
    }

    // Leave the clinical note, original signature and unrelated document fields untouched.
    void updatePatientRecord(EncounterService.Encounter visit) {
        String raw = jdbc.sql("""
                SELECT body FROM ai_triage_care_documents
                 WHERE patient_id = :patient AND kind = 'RECORD' AND document_id = :id AND demo = FALSE FOR UPDATE
                """).param("patient", visit.patientId()).param("id", visit.encounterId()).query(String.class).single();
        try {
            ObjectNode doc = json.readValue(raw, ObjectNode.class);
            doc.set("prescription", json.valueToTree(visit.prescription()));
            doc.set("prescription_history", json.valueToTree(visit.prescriptionHistory()));
            jdbc.sql("""
                    UPDATE ai_triage_care_documents SET body = :body
                     WHERE patient_id = :patient AND kind = 'RECORD' AND document_id = :id AND demo = FALSE
                    """).param("body", encode(doc)).param("patient", visit.patientId())
                    .param("id", visit.encounterId()).update();
        } catch (JsonProcessingException e) {
            throw new IllegalStateException("处方变更无法写入门诊记录", e);
        }
    }

    private String encode(Object value) {
        try {
            return json.writeValueAsString(value);
        } catch (JsonProcessingException error) {
            throw new IllegalStateException("处方内容无法保存", error);
        }
    }
}
