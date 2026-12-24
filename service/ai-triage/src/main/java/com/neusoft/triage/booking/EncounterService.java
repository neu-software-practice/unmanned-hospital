package com.neusoft.triage.booking;

import com.fasterxml.jackson.annotation.JsonUnwrapped;
import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import com.neusoft.triage.ApiException;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.util.Objects;
import org.springframework.dao.DuplicateKeyException;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Isolation;
import org.springframework.transaction.annotation.Transactional;

@Service
class EncounterService {
    private final JdbcClient jdbc;
    private final ObjectMapper json;

    EncounterService(JdbcClient jdbc, ObjectMapper json) {
        this.jdbc = jdbc;
        this.json = json;
    }

    record Note(String chiefComplaint, String presentIllness, String pastHistory,
                String physicalExamination, String diagnosis, String treatment) {}

    record Encounter(String encounterId, String appointmentId, String patientId, String doctorId,
                     String doctorName, String department, String status, long version, long startedAtMs,
                     Long signedAtMs, String triageSummary, @JsonUnwrapped Note note,
                     Prescription prescription) {}

    record Edit(long version, Note note, Prescription prescription) {
        static Edit parse(ObjectNode body) {
            if (body.has("rx_items")) {
                throw new ApiException(40001, "药品明细须经网关审核");
            }
            var version = body.path("version");
            if (!version.isIntegralNumber() || !version.canConvertToLong() || version.longValue() < 0) {
                throw new ApiException(40001, "请提供有效的病历版本");
            }
            return new Edit(version.longValue(), new Note(field(body, "chief_complaint"),
                    field(body, "present_illness"), field(body, "past_history"),
                    field(body, "physical_examination"), field(body, "diagnosis"), field(body, "treatment")),
                    Prescription.parse(body.get("prescription")));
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

    Encounter detail(String doctor, String id) {
        return jdbc.sql("""
                SELECT e.*, a.patient_id, v.status, s.triage_summary, p.prescription_id, p.total_amount_cents,
                       p.items, p.status AS rx_status, p.order_no, p.error_message
                  FROM ai_triage_encounters e
                  JOIN ai_triage_appointments a ON a.appointment_id = e.appointment_id
                  JOIN ai_triage_appointment_visits v ON v.appointment_id = e.appointment_id
                  LEFT JOIN ai_triage_appointment_summaries s ON s.appointment_id = e.appointment_id
                  LEFT JOIN ai_triage_prescription_outbox p ON p.encounter_id = e.encounter_id
                 WHERE e.encounter_id = :id AND e.doctor_id = :doctor
                """).param("id", id).param("doctor", doctor)
                .query((rs, row) -> new Encounter(id, rs.getString("appointment_id"), rs.getString("patient_id"),
                        doctor, rs.getString("doctor_name"), rs.getString("department"), rs.getString("status"),
                        rs.getLong("version"), rs.getLong("started_at_ms"), rs.getObject("signed_at_ms", Long.class),
                        rs.getString("triage_summary"), new Note(rs.getString("chief_complaint"),
                        rs.getString("present_illness"), rs.getString("past_history"),
                        rs.getString("physical_examination"), rs.getString("diagnosis"), rs.getString("treatment")),
                        prescription(rs)))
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
        if (edit.prescription() != null) {
            throw new ApiException(40001, "病历草稿不保存处方");
        }
        if (!write(doctor, id, edit, null)) {
            return replay(doctor, id, edit, "IN_PROGRESS");
        }
        return detail(doctor, id);
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Encounter sign(String doctor, String id, Edit edit) {
        Note note = edit.note();
        if (note.chiefComplaint().isBlank() || note.diagnosis().isBlank() || note.treatment().isBlank()) {
            throw new ApiException(40001, "签署前请填写主诉、诊断和处理意见");
        }
        if (!write(doctor, id, edit, System.currentTimeMillis())) {
            return replay(doctor, id, edit, "COMPLETED");
        }
        int updated = jdbc.sql("""
                UPDATE ai_triage_appointment_visits SET status = 'COMPLETED'
                 WHERE status = 'IN_PROGRESS' AND appointment_id =
                     (SELECT appointment_id FROM ai_triage_encounters WHERE encounter_id = :id)
                """).param("id", id).update();
        if (updated != 1) {
            throw new ApiException(40901, "当前预约不在接诊中");
        }
        if (edit.prescription() != null) {
            enqueue(id, edit.prescription());
        }
        var signed = detail(doctor, id);
        publishPatientRecord(signed);
        return signed;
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
                && latest.note().equals(edit.note())
                && Objects.equals(latest.prescription() == null ? null : latest.prescription().items(),
                                  edit.prescription() == null ? null : edit.prescription().items())) {
            return latest;
        }
        throw new ApiException(40901, "病历已更新或签署，请刷新后核对");
    }

    private void enqueue(String id, Prescription rx) {
        try {
            jdbc.sql("""
                    INSERT INTO ai_triage_prescription_outbox
                        (prescription_id, encounter_id, total_amount_cents, items, available_at_ms)
                    VALUES (:rx, :id, :amount, :items, :now)
                    """).param("rx", rx.prescriptionId()).param("id", id).param("amount", rx.totalAmountCents())
                    .param("items", json.writeValueAsString(rx.items())).param("now", System.currentTimeMillis()).update();
        } catch (DuplicateKeyException e) {
            throw new ApiException(40901, "处方编号已使用");
        } catch (JsonProcessingException e) {
            throw new IllegalStateException("处方明细无法保存", e);
        }
    }

    private void publishPatientRecord(Encounter signed) {
        ObjectNode body = json.valueToTree(signed.note());
        body.put("appointment_id", signed.appointmentId()).put("doctor_name", signed.doctorName());
        body.set("prescription", json.valueToTree(signed.prescription()));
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
