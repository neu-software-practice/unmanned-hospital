package com.neusoft.triage.care;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import com.neusoft.triage.ApiException;
import com.neusoft.triage.agent.EmergencySymptomGuard;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.util.List;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

@Service
class PatientCareService {
    enum Document { EXAM, INTERPRETATION, CRITICAL, PRESCRIPTION, GUIDE, RECORD }

    record Page<T>(List<T> items, long total) {}
    record FollowUpPlan(String id, String disease, String planType, int totalTimes, int completedTimes,
                        String status, long createdAtMs, boolean demo, String encounterId) {}
    record FollowUpTask(String id, String planId, long dueAtMs, long createdAtMs, Long submittedAtMs,
                        String status, Answers answers, String aiAnalysis, Integer abnormalFlag, boolean demo, String encounterId) {}
    record Answers(String recovery, String temperature, String symptoms, String medicine, String wound) {}
    private record Assessment(String message, int abnormalFlag) {}

    private static final String DOCUMENT_FILTER = """
             FROM ai_triage_care_documents
            WHERE patient_id = :patient AND kind = :kind AND (:excluded IS NULL OR status <> :excluded)
            """;
    private static final String TASKS = """
            SELECT t.id, t.plan_id, t.due_at_ms, t.created_at_ms, t.submitted_at_ms, t.answers, p.demo
              FROM ai_triage_followup_tasks t
              JOIN ai_triage_followup_plans p ON p.patient_id = t.patient_id AND p.id = t.plan_id
             WHERE t.patient_id = :patient
            """;

    private final JdbcClient jdbc;
    private final ObjectMapper json;

    PatientCareService(JdbcClient jdbc, ObjectMapper json) {
        this.jdbc = jdbc;
        this.json = json;
    }

    Page<ObjectNode> documents(String patient, Document kind, String excluded, int limit, int offset) {
        checkPage(limit, offset);
        var items = jdbc.sql("SELECT document_id, status, created_at_ms, demo, body " + DOCUMENT_FILTER
                        + " ORDER BY created_at_ms DESC, document_id DESC LIMIT :limit OFFSET :offset")
                .param("patient", patient).param("kind", kind.name()).param("excluded", excluded)
                .param("limit", limit).param("offset", offset).query(this::readDocument).list();
        long total = jdbc.sql("SELECT COUNT(*) " + DOCUMENT_FILTER)
                .param("patient", patient).param("kind", kind.name()).param("excluded", excluded).query(Long.class).single();
        return new Page<>(items, total);
    }

    ObjectNode document(String patient, Document kind, String id) {
        return jdbc.sql("""
                SELECT document_id, status, created_at_ms, demo, body FROM ai_triage_care_documents
                 WHERE patient_id = :patient AND kind = :kind AND document_id = :id
                """)
                .param("patient", patient).param("kind", kind.name()).param("id", id)
                .query(this::readDocument).optional()
                .orElseThrow(() -> new ApiException(40401, "记录不存在或尚未提供"));
    }

    ObjectNode interpretation(String patient, String id) {
        if (!"COMPLETED".equals(document(patient, Document.EXAM, id).path("status").asText())) {
            throw new ApiException(40401, "报告尚未完成");
        }
        return document(patient, Document.INTERPRETATION, id).put("examination_id", id);
    }

    ObjectNode medicationGuide(String patient, String id) {
        var prescription = document(patient, Document.PRESCRIPTION, id);
        if (!"DISPENSED".equals(prescription.path("status").asText())) {
            throw new ApiException(40901, "处方尚未发药");
        }
        var guide = document(patient, Document.GUIDE, id);
        int prints = jdbc.sql("""
                SELECT print_count FROM ai_triage_guide_prints WHERE patient_id = :patient AND prescription_id = :id
                """).param("patient", patient).param("id", id).query(Integer.class).optional().orElse(0);
        return guide.put("prescription_id", id).put("prescription_status", "DISPENSED")
                .put("print_count", prints).put("ai_generated", false);
    }

    @Transactional
    ObjectNode recordPrint(String patient, String id) {
        medicationGuide(patient, id);
        jdbc.sql("""
                INSERT INTO ai_triage_guide_prints (patient_id, prescription_id, print_count)
                VALUES (:patient, :id, 1)
                ON DUPLICATE KEY UPDATE print_count = print_count + 1
                """).param("patient", patient).param("id", id).update();
        return medicationGuide(patient, id);
    }

    Page<FollowUpPlan> plans(String patient, int limit, int offset) {
        checkPage(limit, offset);
        var items = jdbc.sql("""
                SELECT p.id, p.disease, p.plan_type, p.created_at_ms, p.demo,
                       COUNT(t.id) AS total_times, COUNT(t.submitted_at_ms) AS completed_times
                  FROM ai_triage_followup_plans p
                  LEFT JOIN ai_triage_followup_tasks t ON t.patient_id = p.patient_id AND t.plan_id = p.id
                 WHERE p.patient_id = :patient
                 GROUP BY p.id, p.disease, p.plan_type, p.created_at_ms, p.demo
                 ORDER BY p.created_at_ms DESC, p.id DESC LIMIT :limit OFFSET :offset
                """).param("patient", patient).param("limit", limit).param("offset", offset)
                .query((rs, row) -> {
                    int total = rs.getInt("total_times");
                    int completed = rs.getInt("completed_times");
                    return new FollowUpPlan(rs.getString("id"), rs.getString("disease"), rs.getString("plan_type"),
                            total, completed, total > 0 && completed == total ? "COMPLETED" : "ACTIVE",
                            rs.getLong("created_at_ms"), rs.getBoolean("demo"), sourceVisit(rs.getString("id")));
                }).list();
        long total = jdbc.sql("SELECT COUNT(*) FROM ai_triage_followup_plans WHERE patient_id = :patient")
                .param("patient", patient).query(Long.class).single();
        return new Page<>(items, total);
    }

    Page<FollowUpTask> pending(String patient, int limit, int offset) {
        checkPage(limit, offset);
        var items = jdbc.sql(TASKS + " AND t.submitted_at_ms IS NULL ORDER BY t.due_at_ms, t.id LIMIT :limit OFFSET :offset")
                .param("patient", patient).param("limit", limit).param("offset", offset).query(this::readTask).list();
        long total = jdbc.sql("""
                SELECT COUNT(*) FROM ai_triage_followup_tasks WHERE patient_id = :patient AND submitted_at_ms IS NULL
                """).param("patient", patient).query(Long.class).single();
        return new Page<>(items, total);
    }

    FollowUpTask followUp(String patient, String id) {
        return jdbc.sql(TASKS + " AND t.id = :id").param("patient", patient).param("id", id)
                .query(this::readTask).optional().orElseThrow(() -> new ApiException(40401, "随访任务不存在"));
    }

    @Transactional
    FollowUpTask submit(String patient, String id, Answers answers) {
        if (answers == null || answers.symptoms() == null || answers.symptoms().isBlank()) {
            throw new ApiException(40001, "请填写当前症状");
        }
        var normalized = new Answers(clean(answers.recovery(), 80), clean(answers.temperature(), 20),
                clean(answers.symptoms(), 1000), clean(answers.medicine(), 80), clean(answers.wound(), 400));
        jdbc.sql("""
                UPDATE ai_triage_followup_tasks SET answers = :answers, submitted_at_ms = :now
                 WHERE patient_id = :patient AND id = :id AND submitted_at_ms IS NULL
                """).param("answers", serialize(normalized)).param("now", System.currentTimeMillis())
                .param("patient", patient).param("id", id).update();
        var task = followUp(patient, id);
        if (!normalized.equals(task.answers())) {
            throw new ApiException(40901, "该随访已提交");
        }
        return task;
    }

    private ObjectNode readDocument(ResultSet row, int index) throws SQLException {
        var payload = deserialize(row.getString("body"), ObjectNode.class);
        return payload.put("id", row.getString("document_id")).put("status", row.getString("status"))
                .put("created_at_ms", row.getLong("created_at_ms")).put("demo", row.getBoolean("demo"));
    }

    private static String sourceVisit(String planId) {
        return planId.startsWith("ENC_") ? planId : null;
    }

    private FollowUpTask readTask(ResultSet row, int index) throws SQLException {
        Long submitted = row.getObject("submitted_at_ms", Long.class);
        var payload = row.getString("answers");
        Answers answers = payload == null ? null : deserialize(payload, Answers.class);
        Assessment assessment = answers == null ? null : assess(answers);
        return new FollowUpTask(row.getString("id"), row.getString("plan_id"), row.getLong("due_at_ms"),
                row.getLong("created_at_ms"), submitted, submitted == null ? "PENDING" : "SUBMITTED",
                answers, assessment == null ? null : assessment.message(),
                assessment == null ? null : assessment.abnormalFlag(), row.getBoolean("demo"),
                sourceVisit(row.getString("plan_id")));
    }

    private static Assessment assess(Answers answers) {
        if (EmergencySymptomGuard.shouldEscalate(answers.symptoms())) {
            return new Assessment("您填写的症状可能需要立即处理。若症状正在发生或情况严重，请立即拨打 120 或前往急诊。", 1);
        }
        if ("症状加重".equals(answers.recovery()) || "已自行停药".equals(answers.medicine())
                || reportedHighTemperature(answers.temperature())) {
            return new Assessment("您填写的内容需要医务人员确认，请联系接诊医生，按指导安排复诊。", 1);
        }
        return new Assessment("随访已提交，填写内容已保存。请继续按医嘱观察，出现新症状时及时就医。", 0);
    }

    private static boolean reportedHighTemperature(String value) {
        try {
            double temperature = Double.parseDouble(value);
            return temperature >= 39 && temperature <= 45;
        } catch (NumberFormatException ignored) {
            return false;
        }
    }

    private <T> T deserialize(String raw, Class<T> type) {
        try {
            return json.readValue(raw, type);
        } catch (JsonProcessingException error) {
            throw new ApiException(50001, "记录内容无法读取");
        }
    }

    private String serialize(Answers answers) {
        try {
            return json.writeValueAsString(answers);
        } catch (JsonProcessingException error) {
            throw new ApiException(50001, "随访内容无法保存");
        }
    }

    private static void checkPage(int limit, int offset) {
        if (limit < 1 || limit > 100 || offset < 0) {
            throw new ApiException(40001, "分页参数无效");
        }
    }

    private static String clean(String value, int maxLength) {
        if (value == null) {
            return "";
        }
        String text = value.trim();
        if (text.length() > maxLength) {
            throw new ApiException(40001, "随访内容过长");
        }
        return text;
    }
}
