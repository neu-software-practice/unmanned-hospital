package com.neusoft.triage.quality;

import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import java.sql.Connection;
import java.sql.Statement;
import javax.sql.DataSource;
import org.h2.jdbcx.JdbcDataSource;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.WebMvcTest;
import org.springframework.boot.test.context.TestConfiguration;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Import;
import org.springframework.http.HttpHeaders;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.support.JdbcTransactionManager;
import org.springframework.test.web.servlet.MockMvc;

@WebMvcTest(controllers = QaQualityController.class, properties = "triage.internal-token=qa-fixture")
@Import({QaQualityService.class, QaQualityHttpTest.Database.class})
class QaQualityHttpTest {
    private static final String PATH = "/v1/admin/qa-quality/overview";
    private static final String FROM = "2026-12-14";
    private static final String TO = "2026-12-21";

    @Autowired private MockMvc http;

    @Test
    void aggregatesQuestionsAssistanceAndPatientOnlyDepartmentFeedbackForHalfOpenRange() throws Exception {
        http.perform(get(PATH).headers(admin()).queryParam("from", FROM).queryParam("to", TO))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.period.from").value(FROM))
                .andExpect(jsonPath("$.data.period.to").value(TO))
                .andExpect(jsonPath("$.data.summary.total_questions").value(3))
                .andExpect(jsonPath("$.data.summary.unresolved_questions").value(1))
                .andExpect(jsonPath("$.data.summary.unresolved_rate").value(1.0 / 3.0))
                .andExpect(jsonPath("$.data.summary.assistance_requests").value(1))
                .andExpect(jsonPath("$.data.summary.triage_recommendations").value(1))
                .andExpect(jsonPath("$.data.common_questions[0].question").value("门诊时间？"))
                .andExpect(jsonPath("$.data.unresolved_questions[0].question").value("报告去哪里领取？"))
                .andExpect(jsonPath("$.data.assistance_trend.length()").value(7))
                .andExpect(jsonPath("$.data.department_recommendations[0].department").value("妇科"))
                .andExpect(jsonPath("$.data.department_recommendations[0].recommendation_count").value(1))
                .andExpect(jsonPath("$.data.department_recommendations[0].booking_count").value(1))
                .andExpect(jsonPath("$.data.department_recommendations[0].completed_visit_count").value(1))
                .andExpect(jsonPath("$.data.department_recommendations[0].patient_feedback_count").value(1))
                .andExpect(jsonPath("$.data.department_recommendations[0].patient_suitable_rate").value(1.0))
                .andExpect(jsonPath("$.data.department_recommendations[0].doctor_feedback_count").doesNotExist())
                .andExpect(jsonPath("$.data.department_recommendations[0].doctor_suitable_rate").doesNotExist());
    }

    @Test
    void rejectsInvalidRangeAndRequestsWithoutAdminIdentity() throws Exception {
        http.perform(get(PATH).headers(admin()).queryParam("from", TO).queryParam("to", FROM))
                .andExpect(status().isBadRequest());
        http.perform(get(PATH).headers(patient()).queryParam("from", FROM).queryParam("to", TO))
                .andExpect(status().isUnauthorized());
    }

    private static HttpHeaders patient() {
        return identity("X-Patient-ID", "P_TEST");
    }

    private static HttpHeaders admin() {
        return identity("X-Schedule-Admin-ID", "qa.admin");
    }

    private static HttpHeaders identity(String header, String value) {
        var headers = new HttpHeaders();
        headers.set("X-Triage-Token", "qa-fixture");
        headers.set("X-Request-ID", "qa-quality-test");
        headers.set(header, value);
        return headers;
    }

    @TestConfiguration
    static class Database {
        @Bean DataSource qaQualityDataSource() throws Exception {
            var source = new JdbcDataSource();
            source.setURL("jdbc:h2:mem:qa-quality-http;MODE=MySQL;DB_CLOSE_DELAY=-1");
            try (Connection connection = source.getConnection(); Statement statement = connection.createStatement()) {
                statement.execute("CREATE TABLE ai_triage_knowledge_queries (query_id VARCHAR(64), query_text VARCHAR(120), category VARCHAR(32), result_count INT, matched BOOLEAN, created_at_ms BIGINT, demo BOOLEAN)");
                statement.execute("CREATE TABLE ai_triage_health_chat (id VARCHAR(64), patient_id VARCHAR(64), session_id VARCHAR(64), question VARCHAR(1200), answer VARCHAR(2000), feedback VARCHAR(8), created_at_ms BIGINT)");
                statement.execute("CREATE TABLE ai_triage_patient_assistance_requests (patient_id VARCHAR(64), request_id VARCHAR(64), question VARCHAR(2000), conversation_summary VARCHAR(2000), status VARCHAR(24), created_at_ms BIGINT, updated_at_ms BIGINT, demo BOOLEAN)");
                statement.execute("CREATE TABLE ai_triage_recommendations (recommendation_id VARCHAR(64), patient_id VARCHAR(64), department VARCHAR(100), created_at_ms BIGINT, appointment_id VARCHAR(64))");
                statement.execute("CREATE TABLE ai_triage_appointments (appointment_id VARCHAR(64), patient_id VARCHAR(64), slot_id VARCHAR(64), status VARCHAR(10), created_at_ms BIGINT)");
                statement.execute("CREATE TABLE ai_triage_appointment_visits (appointment_id VARCHAR(64), status VARCHAR(16), checked_in_at_ms BIGINT)");
                statement.execute("CREATE TABLE ai_triage_recommendation_feedback (recommendation_id VARCHAR(64), actor_role VARCHAR(10), suitable BOOLEAN, reason VARCHAR(300), updated_at_ms BIGINT, PRIMARY KEY (recommendation_id, actor_role))");

                long inside = java.time.LocalDate.parse(FROM).atTime(8, 0).atZone(java.time.ZoneId.of("Asia/Shanghai")).toInstant().toEpochMilli();
                long outside = java.time.LocalDate.parse(TO).atStartOfDay(java.time.ZoneId.of("Asia/Shanghai")).toInstant().toEpochMilli();
                statement.execute("INSERT INTO ai_triage_knowledge_queries VALUES ('KQ1','门诊时间？',NULL,1,TRUE," + inside + ",FALSE)");
                statement.execute("INSERT INTO ai_triage_knowledge_queries VALUES ('KQ2','报告去哪里领取？',NULL,0,FALSE," + inside + ",FALSE)");
                statement.execute("INSERT INTO ai_triage_knowledge_queries VALUES ('KQ3','边界问题',NULL,0,FALSE," + outside + ",FALSE)");
                statement.execute("INSERT INTO ai_triage_health_chat VALUES ('HC1','P1','S1','门诊时间？','按门诊公告办理',NULL," + inside + ")");
                statement.execute("INSERT INTO ai_triage_patient_assistance_requests VALUES ('P1','HELP1','请帮忙','', 'SUBMITTED'," + inside + "," + inside + ",FALSE)");
                statement.execute("INSERT INTO ai_triage_recommendations VALUES ('REC1','P1','妇科'," + inside + ",'APPT1')");
                statement.execute("INSERT INTO ai_triage_appointments VALUES ('APPT1','P1','SLOT1','BOOKED'," + inside + ")");
                statement.execute("INSERT INTO ai_triage_appointment_visits VALUES ('APPT1','COMPLETED'," + inside + ")");
                statement.execute("INSERT INTO ai_triage_recommendation_feedback VALUES ('REC1','PATIENT',TRUE,NULL," + inside + ")");
                statement.execute("INSERT INTO ai_triage_recommendation_feedback VALUES ('REC1','DOCTOR',FALSE,NULL," + inside + ")");
            }
            return source;
        }

        @Bean JdbcClient qaQualityJdbc(DataSource source) { return JdbcClient.create(source); }
        @Bean JdbcTransactionManager qaQualityTransactionManager(DataSource source) { return new JdbcTransactionManager(source); }
    }
}
