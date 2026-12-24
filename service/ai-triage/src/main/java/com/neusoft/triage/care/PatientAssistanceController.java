package com.neusoft.triage.care;

import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.Clock;
import java.util.List;
import java.util.UUID;
import org.springframework.core.env.Environment;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/v1/ai-triage/assistance")
class PatientAssistanceController {
    private static final String PATIENT_ID = "X-Patient-ID";
    private final JdbcClient jdbc;
    private final boolean demo;

    record CreateRequest(String question, String conversationSummary) {}
    record AssistanceRequest(String id, String question, String conversationSummary, String status,
                             long createdAtMs, long updatedAtMs, boolean demo) {}
    record ListResponse(List<AssistanceRequest> items) {}

    PatientAssistanceController(JdbcClient jdbc, Environment environment) {
        this.jdbc = jdbc;
        this.demo = environment.matchesProfiles("demo");
    }

    @GetMapping
    ListResponse list(@RequestHeader(PATIENT_ID) String patient) {
        return new ListResponse(jdbc.sql("""
                SELECT request_id, question, conversation_summary, status, created_at_ms, updated_at_ms, demo
                  FROM ai_triage_patient_assistance_requests
                 WHERE patient_id = :patient
                 ORDER BY created_at_ms DESC, request_id DESC LIMIT 30
                """).param("patient", patient).query(this::read).list());
    }

    @PostMapping
    AssistanceRequest create(@RequestHeader(PATIENT_ID) String patient, @RequestBody CreateRequest request) {
        String question = clean(request == null ? null : request.question(), 2000);
        if (question == null) throw new com.neusoft.triage.ApiException(40001, "请填写需要人工协助的问题");
        String summary = clean(request.conversationSummary(), 6000);
        long now = Clock.systemUTC().millis();
        String id = "HELP_" + UUID.randomUUID().toString().replace("-", "").substring(0, 20);
        jdbc.sql("""
                INSERT INTO ai_triage_patient_assistance_requests
                  (patient_id, request_id, question, conversation_summary, status, created_at_ms, updated_at_ms, demo)
                VALUES (:patient, :id, :question, :summary, 'SUBMITTED', :now, :now, :demo)
                """).param("patient", patient).param("id", id).param("question", question)
                .param("summary", summary).param("now", now).param("demo", demo).update();
        return new AssistanceRequest(id, question, summary, "SUBMITTED", now, now, demo);
    }

    private AssistanceRequest read(ResultSet row, int index) throws SQLException {
        return new AssistanceRequest(row.getString("request_id"), row.getString("question"),
                row.getString("conversation_summary"), row.getString("status"), row.getLong("created_at_ms"),
                row.getLong("updated_at_ms"), row.getBoolean("demo"));
    }

    private static String clean(String value, int maxLength) {
        if (value == null || value.isBlank()) return null;
        String result = value.strip();
        if (result.length() > maxLength) throw new com.neusoft.triage.ApiException(40001, "人工协助内容过长");
        return result;
    }
}
