package com.neusoft.triage.agent;

import com.neusoft.triage.ApiException;
import java.util.UUID;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;

@Service
class TriageFeedback {
    private final JdbcClient jdbc;

    record Input(Boolean suitable, String reason) {}
    record Feedback(boolean suitable, String reason) {}
    record DoctorReview(String recommendationId, String department, Feedback feedback) {}
    record PatientCandidate(String recommendationId, String appointmentId, String department,
                            String doctorName, java.time.LocalDate date, String timeSlot) {}

    TriageFeedback(JdbcClient jdbc) {
        this.jdbc = jdbc;
    }

    String recordRecommendation(String patient, String department) {
        String id = "REC_" + UUID.randomUUID();
        jdbc.sql("""
                INSERT INTO ai_triage_recommendations (recommendation_id, patient_id, department, created_at_ms)
                VALUES (:id, :patient, :department, :now)
                """)
                .param("id", id).param("patient", patient).param("department", department)
                .param("now", System.currentTimeMillis()).update();
        return id;
    }

    Feedback patientFeedback(String patient, String id, Input input) {
        boolean owns = jdbc.sql("""
                SELECT EXISTS (
                    SELECT 1
                      FROM ai_triage_recommendations r
                      JOIN ai_triage_appointments a ON a.appointment_id = r.appointment_id
                                                     AND a.patient_id = r.patient_id
                      JOIN ai_triage_appointment_visits v ON v.appointment_id = a.appointment_id
                     WHERE r.recommendation_id = :id AND r.patient_id = :patient
                       AND a.status = 'BOOKED' AND v.status = 'COMPLETED'
                )
                """).param("id", id).param("patient", patient).query(Boolean.class).single();
        if (!owns) {
            throw new ApiException(40401, "该次就诊尚未完成，暂不能提交导诊反馈");
        }
        return save(id, "PATIENT", input);
    }

    java.util.List<PatientCandidate> patientCandidates(String patient) {
        return jdbc.sql("""
                SELECT r.recommendation_id, a.appointment_id, s.department, s.doctor_name,
                       s.visit_date, s.time_slot
                  FROM ai_triage_recommendations r
                  JOIN ai_triage_appointments a ON a.appointment_id = r.appointment_id
                                                 AND a.patient_id = r.patient_id
                  JOIN ai_triage_slots s ON s.slot_id = a.slot_id
                  JOIN ai_triage_appointment_visits v ON v.appointment_id = a.appointment_id
                  LEFT JOIN ai_triage_recommendation_feedback f
                    ON f.recommendation_id = r.recommendation_id AND f.actor_role = 'PATIENT'
                 WHERE r.patient_id = :patient AND a.status = 'BOOKED'
                   AND v.status = 'COMPLETED' AND f.recommendation_id IS NULL
                 ORDER BY s.visit_date DESC, a.created_at_ms DESC, a.appointment_id DESC
                """).param("patient", patient)
                .query((rs, row) -> new PatientCandidate(
                        rs.getString("recommendation_id"), rs.getString("appointment_id"),
                        rs.getString("department"), rs.getString("doctor_name"),
                        rs.getObject("visit_date", java.time.LocalDate.class), rs.getString("time_slot")))
                .list();
    }

    DoctorReview doctorReview(String doctor, String appointment) {
        return jdbc.sql("""
                SELECT r.recommendation_id, r.department, f.suitable, f.reason
                  FROM ai_triage_recommendations r
                  JOIN ai_triage_appointments a ON a.appointment_id = r.appointment_id AND a.patient_id = r.patient_id
                  JOIN ai_triage_slots s ON s.slot_id = a.slot_id
                  JOIN ai_triage_appointment_visits v ON v.appointment_id = a.appointment_id
                  LEFT JOIN ai_triage_recommendation_feedback f
                    ON f.recommendation_id = r.recommendation_id AND f.actor_role = 'DOCTOR'
                 WHERE a.appointment_id = :appointment AND s.doctor_id = :doctor
                   AND a.status = 'BOOKED' AND v.status IN ('IN_PROGRESS', 'COMPLETED')
                """).param("appointment", appointment).param("doctor", doctor)
                .query((rs, row) -> {
                    boolean suitable = rs.getBoolean("suitable");
                    Feedback feedback = rs.wasNull() ? null : new Feedback(suitable, rs.getString("reason"));
                    return new DoctorReview(rs.getString("recommendation_id"), rs.getString("department"), feedback);
                }).optional().orElseThrow(() -> new ApiException(40401, "没有可反馈的接诊导诊推荐"));
    }

    DoctorReview doctorFeedback(String doctor, String appointment, Input input) {
        DoctorReview review = doctorReview(doctor, appointment);
        return new DoctorReview(review.recommendationId(), review.department(),
                save(review.recommendationId(), "DOCTOR", input));
    }

    private Feedback save(String id, String role, Input input) {
        String reason = input.reason() == null || input.reason().isBlank() ? null : input.reason().strip();
        if (input.suitable() == null || (reason != null && reason.length() > 300)) {
            throw new ApiException(40001, "请选择推荐是否合适，原因最多 300 字");
        }
        jdbc.sql("""
                INSERT INTO ai_triage_recommendation_feedback
                    (recommendation_id, actor_role, suitable, reason, updated_at_ms)
                VALUES (:id, :role, :suitable, :reason, :now)
                ON DUPLICATE KEY UPDATE suitable = :suitable, reason = :reason, updated_at_ms = :now
                """).param("id", id).param("role", role).param("suitable", input.suitable())
                .param("reason", reason).param("now", System.currentTimeMillis()).update();
        return new Feedback(input.suitable(), reason);
    }
}
