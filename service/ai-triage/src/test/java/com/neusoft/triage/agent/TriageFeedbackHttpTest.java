package com.neusoft.triage.agent;

import static org.assertj.core.api.Assertions.assertThat;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.put;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import com.neusoft.triage.booking.BookingService;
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
@Import({TriageFeedback.class, BookingService.class, TriageFeedbackHttpTest.Database.class})
class TriageFeedbackHttpTest {
    private static final String ROOT = "/v1/ai-triage";
    private static final String PATIENT = "P10001";
    private static final String DOCTOR = "DOC_002";

    @Autowired private MockMvc http;
    @Autowired private JdbcClient jdbc;
    @Autowired private BookingService booking;
    @Autowired private TriageFeedback feedback;

    @Test
    void linksPatientAndTreatingDoctorFeedbackToTheRecommendationBookedFromTriage() throws Exception {
        String recommendation = feedback.recordRecommendation(PATIENT, "皮肤科");
        String patientPath = ROOT + "/recommendations/" + recommendation + "/feedback";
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
        String doctorPath = ROOT + "/doctor/appointments/" + appointmentId + "/triage-feedback";
        http.perform(get(doctorPath).headers(doctor(DOCTOR))).andExpect(status().isNotFound());

        booking.checkIn(PATIENT, appointmentId);
        http.perform(get(doctorPath).headers(doctor(DOCTOR))).andExpect(status().isNotFound());
        booking.updateVisit(DOCTOR, appointmentId, "IN_PROGRESS");
        String encounterId = booking.detail(PATIENT, appointmentId).encounterId();
        jdbc.sql("""
                UPDATE ai_triage_encounters
                   SET chief_complaint = '手背发痒', diagnosis = '接触性皮炎', treatment = '外用药物',
                       signed_at_ms = :now
                 WHERE encounter_id = :id
                """).param("id", encounterId).param("now", System.currentTimeMillis()).update();
        jdbc.sql("UPDATE ai_triage_appointment_visits SET status = 'COMPLETED' WHERE appointment_id = :id")
                .param("id", appointmentId).update();

        http.perform(get(doctorPath).headers(patient(PATIENT))).andExpect(status().isUnauthorized());
        http.perform(get(doctorPath).headers(doctor("DOC_003"))).andExpect(status().isNotFound());
        http.perform(get(doctorPath).headers(doctor(DOCTOR)))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.recommendation_id").value(recommendation))
                .andExpect(jsonPath("$.data.department").value("皮肤科")).andExpect(jsonPath("$.data.feedback").isEmpty());

        String unsuitable = """
                {"suitable":false,"reason":"需要进一步核对"}
                """;
        http.perform(put(doctorPath).headers(doctor(DOCTOR)).contentType(MediaType.APPLICATION_JSON).content(unsuitable))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.recommendation_id").value(recommendation))
                .andExpect(jsonPath("$.data.feedback.suitable").value(false));
        http.perform(get(ROOT + "/recommendations/feedback-candidates").headers(patient(PATIENT)))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data[0].recommendation_id").value(recommendation))
                .andExpect(jsonPath("$.data[0].doctor_name").value("演示医生"));
        http.perform(put(patientPath).headers(patient(PATIENT)).contentType(MediaType.APPLICATION_JSON).content(suitable))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.suitable").value(true));
        http.perform(get(ROOT + "/recommendations/feedback-candidates").headers(patient(PATIENT)))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data").isEmpty());
        http.perform(put(doctorPath).headers(doctor(DOCTOR)).contentType(MediaType.APPLICATION_JSON).content(suitable))
                .andExpect(status().isOk());
        http.perform(get(doctorPath).headers(doctor(DOCTOR))).andExpect(status().isOk())
                .andExpect(jsonPath("$.data.feedback.suitable").value(true)).andExpect(jsonPath("$.data.feedback.reason").isEmpty());
        assertThat(jdbc.sql("""
                 SELECT actor_role FROM ai_triage_recommendation_feedback WHERE recommendation_id = :id
                 """).param("id", recommendation).query(String.class).list()).containsExactlyInAnyOrder("PATIENT", "DOCTOR");
    }

    private static HttpHeaders patient(String id) {
        return identity("X-Patient-ID", id);
    }

    private static HttpHeaders doctor(String id) {
        return identity("X-Doctor-ID", id);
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
