package com.neusoft.triage.care;

import java.time.Duration;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Propagation;
import org.springframework.transaction.annotation.Transactional;

@Service
public class VisitFollowUps {
    private final JdbcClient jdbc;

    VisitFollowUps(JdbcClient jdbc) {
        this.jdbc = jdbc;
    }

    // One plan and one questionnaire per signed visit. Reusing the encounter
    // key within each patient-scoped table ties the plan to its source record.
    @Transactional(propagation = Propagation.MANDATORY)
    public void schedule(String encounterId, String diagnosis, long signedAt) {
        String title = diagnosis.substring(0, diagnosis.offsetByCodePoints(0,
                Math.min(150, diagnosis.codePointCount(0, diagnosis.length()))));
        String patient = jdbc.sql("""
                SELECT a.patient_id FROM ai_triage_encounters e
                  JOIN ai_triage_appointments a ON a.appointment_id = e.appointment_id
                 WHERE e.encounter_id = :id AND e.signed_at_ms = :signed
                """).param("id", encounterId).param("signed", signedAt).query(String.class).single();
        jdbc.sql("""
                INSERT INTO ai_triage_followup_plans (patient_id, id, disease, plan_type, created_at_ms, demo)
                VALUES (:patient, :id, :title, '门诊随访', :signed, FALSE)
                """).param("patient", patient).param("id", encounterId)
                .param("title", title).param("signed", signedAt).update();
        jdbc.sql("""
                INSERT INTO ai_triage_followup_tasks (patient_id, id, plan_id, due_at_ms, created_at_ms)
                VALUES (:patient, :id, :id, :due, :signed)
                """).param("patient", patient).param("id", encounterId)
                .param("due", signedAt + Duration.ofDays(7).toMillis()).param("signed", signedAt).update();
    }
}
