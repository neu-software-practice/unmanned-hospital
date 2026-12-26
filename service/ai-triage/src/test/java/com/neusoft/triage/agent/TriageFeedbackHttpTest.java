package com.neusoft.triage.agent;

import static org.assertj.core.api.Assertions.assertThat;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.put;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import com.neusoft.triage.booking.BookingService;
import com.neusoft.triage.booking.BookingTestClockConfiguration;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.time.LocalDate;
import java.time.ZoneId;
import javax.sql.DataSource;
import org.h2.jdbcx.JdbcDataSource;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.WebMvcTest;
import org.springframework.boot.test.context.TestConfiguration;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Import;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.core.io.ClassPathResource;
import org.springframework.core.io.Resource;
import org.springframework.http.HttpHeaders;
import org.springframework.http.MediaType;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;
import org.springframework.jdbc.support.JdbcTransactionManager;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.transaction.annotation.EnableTransactionManagement;

@WebMvcTest(controllers = TriageFeedbackController.class, properties = "triage.internal-token=feedback-fixture")
@Import({TriageFeedback.class, BookingService.class, TriageFeedbackHttpTest.Database.class,
        BookingTestClockConfiguration.class})
class TriageFeedbackHttpTest {
    private static final String ROOT = "/v1/ai-triage";
    private static final String PATIENT = "P10001";
    private static final String DOCTOR = "DOC_002";

    @Autowired private MockMvc http;
    @Autowired private JdbcClient jdbc;
    @Autowired private BookingService booking;
    @Autowired private TriageFeedback feedback;

    @Test
    void acceptsOnlyThePatientsFeedbackOnACompletedTriageAppointment() throws Exception {
        String recommendation = feedback.recordRecommendation(PATIENT, "皮肤科");
        String patientPath = ROOT + "/recommendations/" + recommendation + "/feedback";
        String candidatesPath = ROOT + "/recommendations/feedback-candidates";
        String suitable = """
                {"suitable":true}
                """;
        http.perform(put(patientPath).headers(patient("P10002")).contentType(MediaType.APPLICATION_JSON).content(suitable))
                .andExpect(status().isNotFound()).andExpect(jsonPath("$.code").value(40401));
        http.perform(put(patientPath).headers(patient(PATIENT)).contentType(MediaType.APPLICATION_JSON).content(suitable))
                .andExpect(status().isNotFound());

        LocalDate today = LocalDate.now(ZoneId.of("Asia/Shanghai"));
        jdbc.sql("""
                INSERT INTO ai_triage_slots
                    (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
                VALUES ('SLOT_FEEDBACK', :doctor, '演示医生', '皮肤科', :date, 'AM', 1, TRUE)
                """).param("doctor", DOCTOR).param("date", today).update();
        var reservation = booking.bookFromTriage(PATIENT, "SLOT_FEEDBACK", "SES_FEEDBACK",
                "手背发痒", recommendation);
        String appointmentId = reservation.appointmentId();
        booking.checkIn(PATIENT, appointmentId);
        booking.updateVisit(DOCTOR, appointmentId, "IN_PROGRESS");
        http.perform(get(candidatesPath).headers(patient(PATIENT)))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data").isEmpty());
        http.perform(put(patientPath).headers(patient(PATIENT)).contentType(MediaType.APPLICATION_JSON).content(suitable))
                .andExpect(status().isNotFound());
        String encounterId = booking.detail(PATIENT, appointmentId).encounterId();
        jdbc.sql("""
                UPDATE ai_triage_encounters
                   SET chief_complaint = '手背发痒', diagnosis = '接触性皮炎', treatment = '外用药物',
                       signed_at_ms = :now
                 WHERE encounter_id = :id
                """).param("id", encounterId).param("now", System.currentTimeMillis()).update();
        jdbc.sql("UPDATE ai_triage_appointment_visits SET status = 'COMPLETED' WHERE appointment_id = :id")
                .param("id", appointmentId).update();

        http.perform(put(patientPath).headers(patient("P10002")).contentType(MediaType.APPLICATION_JSON).content(suitable))
                .andExpect(status().isNotFound());
        http.perform(put(patientPath).headers(identity("X-Doctor-ID", DOCTOR))
                        .contentType(MediaType.APPLICATION_JSON).content(suitable))
                .andExpect(status().isUnauthorized());

        jdbc.sql("""
                INSERT INTO ai_triage_recommendation_feedback
                    (recommendation_id, actor_role, suitable, reason, updated_at_ms)
                VALUES (:id, 'DOCTOR', FALSE, 'historical', :now)
                """).param("id", recommendation).param("now", System.currentTimeMillis()).update();
        http.perform(get(candidatesPath).headers(patient("P10002")))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data").isEmpty());
        http.perform(get(candidatesPath).headers(patient(PATIENT)))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data[0].recommendation_id").value(recommendation))
                .andExpect(jsonPath("$.data[0].appointment_id").value(appointmentId))
                .andExpect(jsonPath("$.data[0].doctor_name").value("演示医生"));
        http.perform(put(patientPath).headers(patient(PATIENT)).contentType(MediaType.APPLICATION_JSON).content(suitable))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.suitable").value(true));
        http.perform(get(candidatesPath).headers(patient(PATIENT)))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data").isEmpty());

        String unsuitable = """
                {"suitable":false,"reason":"  需要进一步核对  "}
                """;
        http.perform(put(patientPath).headers(patient(PATIENT)).contentType(MediaType.APPLICATION_JSON).content(unsuitable))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.suitable").value(false))
                .andExpect(jsonPath("$.data.reason").value("需要进一步核对"));
        assertThat(jdbc.sql("""
                 SELECT reason FROM ai_triage_recommendation_feedback
                  WHERE recommendation_id = :id ORDER BY actor_role
                 """).param("id", recommendation).query(String.class).list())
                .containsExactly("historical", "需要进一步核对");
    }

    private static HttpHeaders patient(String id) {
        return identity("X-Patient-ID", id);
    }

    private static HttpHeaders identity(String header, String id) {
        var headers = new HttpHeaders();
        headers.set("X-Triage-Token", "feedback-fixture");
        headers.set("X-Request-ID", "feedback-test");
        headers.set(header, id);
        return headers;
    }

    @TestConfiguration
    @EnableTransactionManagement
    static class Database {
        @Bean
        DataSource feedbackDataSource() throws IOException {
            var source = new JdbcDataSource();
            source.setURL("jdbc:h2:mem:feedback-http;MODE=MySQL;DB_CLOSE_DELAY=-1");
            new ResourceDatabasePopulator(mysqlSchema("schema.sql"), mysqlSchema("triage-feedback-schema.sql"))
                    .execute(source);
            return source;
        }

        private static Resource mysqlSchema(String file) throws IOException {
            String schema = new ClassPathResource(file).getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" DEFAULT CHARACTER SET utf8mb4", "");
            return new ByteArrayResource(schema.getBytes(StandardCharsets.UTF_8));
        }

        @Bean
        JdbcClient feedbackJdbc(DataSource source) {
            return JdbcClient.create(source);
        }

        @Bean
        JdbcTransactionManager feedbackTransactionManager(DataSource source) {
            return new JdbcTransactionManager(source);
        }
    }
}
