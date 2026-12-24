package com.neusoft.triage.booking;

import com.fasterxml.jackson.annotation.JsonUnwrapped;
import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import com.neusoft.triage.ApiException;
import com.neusoft.triage.care.VisitFollowUps;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.util.List;
import java.util.Objects;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Isolation;
import org.springframework.transaction.annotation.Transactional;

@Service
class EncounterService {
    private final JdbcClient jdbc;
    private final ObjectMapper json;

    private final PrescriptionLedger ledger;
    private final VisitFollowUps followUps;
    private final List<EncounterSignGuard> signGuards;

    EncounterService(JdbcClient jdbc, ObjectMapper json, PrescriptionLedger ledger,
                     List<EncounterSignGuard> signGuards, VisitFollowUps followUps) {
        this.followUps = followUps;
        this.ledger = ledger;
        this.signGuards = signGuards;
        this.jdbc = jdbc;
        this.json = json;
    }

    record Note(String chiefComplaint, String presentIllness, String pastHistory,
                String physicalExamination, String diagnosis, String treatment) {}

    record Encounter(String encounterId, String appointmentId, String patientId, String doctorId,
                     String doctorName, String department, String status, long version, long startedAtMs,
                     Long signedAtMs, String triageSummary, @JsonUnwrapped Note note,
                     Prescription prescription, List<Prescription.Item> rxItems,
                     List<PrescriptionLedger.Withdrawal> prescriptionHistory, Long followUpDueAtMs) {}

    static long versionOf(ObjectNode body) {
        var version = body.path("version");
        if (!version.isIntegralNumber() || !version.canConvertToLong() || version.longValue() < 0) {
            throw new ApiException(40001, "请提供有效的病历版本");
        }
        return version.longValue();
    }

    record Edit(long version, Note note, Prescription prescription, List<Prescription.Item> rxItems, boolean followUp) {
        static Edit parse(ObjectNode body, boolean draft) {
            if (body.has("follow_up") && (draft || !body.path("follow_up").isBoolean())) {
                throw new ApiException(40001, "随访安排仅在签署时选择，请使用布尔值");
            }
            if (draft && body.has("prescription")) {
                throw new ApiException(40001, "草稿仅接收待核对的药品明细");
            }
            if (!draft && body.has("rx_items")) {
                throw new ApiException(40001, "药品明细须经网关审核");
            }
            return new Edit(versionOf(body), new Note(field(body, "chief_complaint"),
                    field(body, "present_illness"), field(body, "past_history"),
                    field(body, "physical_examination"), field(body, "diagnosis"), field(body, "treatment")),
                    Prescription.parse(body.get("prescription")), Prescription.draftItems(body.get("rx_items")),
                    body.path("follow_up").asBoolean(false));
        }

        private static String field(ObjectNode body, String name) {
            var value = body.get(name);
            if (value == null) {
                return "";
            }
            String text = value.textValue();
            if (text == null || text.codePointCount(0, text.length()) > 2000) {
                throw new ApiException(40001, "每项病历内容须为不超过 2000 字的文本");
            }
            return text.strip();
        }
    }

    @Transactional(readOnly = true, isolation = Isolation.REPEATABLE_READ)
    public Encounter detail(String doctor, String id) {
        return jdbc.sql("""
                SELECT e.*, a.patient_id, v.status, s.triage_summary, p.prescription_id, p.total_amount_cents,
                       p.items, p.status AS rx_status, p.order_no, p.error_message, d.items AS draft_items,
                       f.due_at_ms AS follow_up_due_at_ms
                  FROM ai_triage_encounters e
                  JOIN ai_triage_appointments a ON a.appointment_id = e.appointment_id
                  JOIN ai_triage_appointment_visits v ON v.appointment_id = e.appointment_id
                  LEFT JOIN ai_triage_appointment_summaries s ON s.appointment_id = e.appointment_id
                  LEFT JOIN ai_triage_prescription_outbox p ON p.encounter_id = e.encounter_id
                  LEFT JOIN ai_triage_prescription_drafts d ON d.encounter_id = e.encounter_id
                  LEFT JOIN ai_triage_followup_tasks f ON f.patient_id = a.patient_id AND f.id = e.encounter_id
                 WHERE e.encounter_id = :id AND e.doctor_id = :doctor
                """).param("id", id).param("doctor", doctor)
                .query((rs, row) -> new Encounter(id, rs.getString("appointment_id"), rs.getString("patient_id"),
                        doctor, rs.getString("doctor_name"), rs.getString("department"), rs.getString("status"),
                        rs.getLong("version"), rs.getLong("started_at_ms"), rs.getObject("signed_at_ms", Long.class),
                        rs.getString("triage_summary"), new Note(rs.getString("chief_complaint"),
                        rs.getString("present_illness"), rs.getString("past_history"),
                        rs.getString("physical_examination"), rs.getString("diagnosis"), rs.getString("treatment")),
                        prescription(rs), rs.getString("draft_items") == null ? List.of()
                                : Prescription.readItems(json, rs.getString("draft_items")),
                        rs.getObject("signed_at_ms") == null ? List.of() : ledger.history(id),
                        rs.getObject("follow_up_due_at_ms", Long.class)))
                .optional().orElseThrow(() -> new ApiException(40401, "门诊就诊记录不存在"));
    }

    private Prescription prescription(ResultSet row) throws SQLException {
        String id = row.getString("prescription_id");
        if (id == null) {
            return null;
        }
        return new Prescription(id, row.getLong("total_amount_cents"),
                Prescription.readItems(json, row.getString("items")), row.getString("rx_status"),
                row.getString("order_no"), row.getString("error_message"));
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Encounter draft(String doctor, String id, Edit edit) {
        if (!write(doctor, id, edit, null)) {
            return replay(doctor, id, edit, "IN_PROGRESS");
        }
        ledger.saveDraft(id, edit.rxItems());
        return detail(doctor, id);
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Encounter sign(String doctor, String id, Edit edit) {
        Note note = edit.note();
        if (note.chiefComplaint().isBlank() || note.diagnosis().isBlank() || note.treatment().isBlank()) {
            throw new ApiException(40001, "签署前请填写主诉、诊断和处理意见");
        }
        long signedAt = System.currentTimeMillis();
        if (!write(doctor, id, edit, signedAt)) {
            return replay(doctor, id, edit, "COMPLETED");
        }
        for (var guard : signGuards) {
            guard.check(id);
        }
        ledger.saveDraft(id, List.of());
        int updated = jdbc.sql("""
                UPDATE ai_triage_appointment_visits SET status = 'COMPLETED'
                 WHERE status = 'IN_PROGRESS' AND appointment_id =
                     (SELECT appointment_id FROM ai_triage_encounters WHERE encounter_id = :id)
                """).param("id", id).update();
        if (updated != 1) {
            throw new ApiException(40901, "当前预约不在接诊中");
        }
        if (edit.prescription() != null) {
            ledger.enqueue(id, edit.prescription());
        }
        if (edit.followUp()) {
            followUps.schedule(id, note.diagnosis(), signedAt);
        }
        var signed = detail(doctor, id);
        publishPatientRecord(signed);
        return signed;
    }

    record Withdraw(long version, String prescriptionId, String reason, String orderNo, String orderStatus) {
        static Withdraw parse(ObjectNode body) {
            String rx = body.path("prescription_id").textValue();
            String reason = body.path("reason").textValue();
            if (rx == null || !rx.matches("RX_[A-Za-z0-9_-]{1,61}") || reason == null || reason.isBlank()
                    || reason.codePointCount(0, reason.length()) > 200) {
                throw new ApiException(40001, "请提供处方编号和 1 至 200 字的撤销原因");
            }
            return new Withdraw(versionOf(body), rx, reason.strip(),
                    body.path("order_no").textValue(), body.path("order_status").textValue());
        }

        // The gateway verifies billing before calling us. Recheck its receipt
        // against the still-effective prescription inside the local transaction.
        boolean permits(Prescription rx) {
            if (!rx.prescriptionId().equals(prescriptionId)) {
                return false;
            }
            return switch (rx.status()) {
                case "ORDERED" -> rx.orderNo() != null && rx.orderNo().equals(orderNo)
                        && ("REFUNDED".equals(orderStatus) || "CANCELLED".equals(orderStatus));
                case "FAILED" -> "FAILED".equals(orderStatus) && rx.orderNo() == null
                        && (orderNo == null || orderNo.isEmpty());
                default -> false;
            };
        }
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Encounter withdraw(String doctor, String id, Withdraw request) {
        var visit = lockedSignedVisit(doctor, id);
        var current = visit.prescription();
        if (current == null && !visit.prescriptionHistory().isEmpty() && visit.version() == request.version() + 1) {
            var last = visit.prescriptionHistory().get(0);
            if (last.prescription().prescriptionId().equals(request.prescriptionId()) && last.reason().equals(request.reason())) {
                return visit;
            }
        }
        if (visit.version() != request.version() || current == null || !request.permits(current)) {
            throw new ApiException(40901, "撤方前请核对当前版本、处方和订单状态");
        }
        ledger.withdraw(visit, request.reason(), request.orderStatus());
        return publishPrescriptionChange(doctor, id);
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Encounter reissue(String doctor, String id, long version, Prescription rx) {
        var visit = lockedSignedVisit(doctor, id);
        if (visit.prescriptionHistory().isEmpty()) {
            throw new ApiException(40901, "仅可为已撤销的处方重新开方");
        }
        if (visit.version() == version + 1 && visit.prescription() != null
                && visit.prescription().items().equals(rx.items())) {
            return visit;
        }
        if (visit.version() != version || visit.prescription() != null) {
            throw new ApiException(40901, "病历版本或处方已变更，请刷新后核对");
        }
        ledger.enqueue(id, rx);
        return publishPrescriptionChange(doctor, id);
    }

    private Encounter lockedSignedVisit(String doctor, String id) {
        jdbc.sql("""
                SELECT encounter_id FROM ai_triage_encounters
                 WHERE encounter_id = :id AND doctor_id = :doctor FOR UPDATE
                """).param("id", id).param("doctor", doctor).query(String.class)
                .optional().orElseThrow(() -> new ApiException(40401, "门诊就诊记录不存在"));
        var current = detail(doctor, id);
        if (current.signedAtMs() == null || !"COMPLETED".equals(current.status())) {
            throw new ApiException(40901, "请先完成门诊病历签署");
        }
        return current;
    }

    private Encounter publishPrescriptionChange(String doctor, String id) {
        jdbc.sql("UPDATE ai_triage_encounters SET version = version + 1 WHERE encounter_id = :id")
                .param("id", id).update();
        var updated = detail(doctor, id);
        ledger.updatePatientRecord(updated);
        return updated;
    }

    // Version and signature are checked in the same update that acquires the encounter row lock.
    private boolean write(String doctor, String id, Edit edit, Long signedAt) {
        Note note = edit.note();
        return jdbc.sql("""
                UPDATE ai_triage_encounters
                   SET chief_complaint = :chief, present_illness = :illness, past_history = :history,
                       physical_examination = :exam, diagnosis = :diagnosis, treatment = :treatment,
                       version = version + 1, signed_at_ms = :signed
                 WHERE encounter_id = :id AND doctor_id = :doctor AND version = :version AND signed_at_ms IS NULL
                """).param("id", id).param("doctor", doctor).param("version", edit.version())
                .param("chief", note.chiefComplaint()).param("illness", note.presentIllness())
                .param("history", note.pastHistory()).param("exam", note.physicalExamination())
                .param("diagnosis", note.diagnosis()).param("treatment", note.treatment())
                .param("signed", signedAt).update() == 1;
    }

    private Encounter replay(String doctor, String id, Edit edit, String expectedStatus) {
        var latest = detail(doctor, id);
        if (latest.version() == edit.version() + 1 && latest.status().equals(expectedStatus)
                && latest.note().equals(edit.note()) && latest.rxItems().equals(edit.rxItems())
                && latest.prescriptionHistory().isEmpty()
                && (latest.followUpDueAtMs() != null) == edit.followUp()
                && Objects.equals(latest.prescription() == null ? null : latest.prescription().items(),
                                  edit.prescription() == null ? null : edit.prescription().items())) {
            return latest;
        }
        throw new ApiException(40901, "病历已更新或签署，请刷新后核对");
    }

    private void publishPatientRecord(Encounter signed) {
        ObjectNode body = json.valueToTree(signed.note());
        body.put("appointment_id", signed.appointmentId()).put("doctor_name", signed.doctorName());
        body.put("follow_up_due_at_ms", signed.followUpDueAtMs());
        body.set("prescription", json.valueToTree(signed.prescription()));
        body.set("prescription_history", json.valueToTree(signed.prescriptionHistory()));
        try {
            jdbc.sql("""
                    INSERT INTO ai_triage_care_documents
                        (patient_id, kind, document_id, status, created_at_ms, demo, body)
                    VALUES (:patient, 'RECORD', :id, 'COMPLETED', :created, FALSE, :body)
                    """).param("patient", signed.patientId()).param("id", signed.encounterId())
                    .param("created", signed.signedAtMs()).param("body", json.writeValueAsString(body)).update();
        } catch (JsonProcessingException e) {
            throw new IllegalStateException("无法生成门诊病历", e);
        }
    }
}
