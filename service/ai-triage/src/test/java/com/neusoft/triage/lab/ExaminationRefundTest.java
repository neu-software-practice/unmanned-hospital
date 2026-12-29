package com.neusoft.triage.lab;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.neusoft.triage.ApiException;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.List;
import java.util.UUID;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.core.io.ClassPathResource;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.DriverManagerDataSource;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;

class ExaminationRefundTest {
    private final String patient = "P_" + UUID.randomUUID();
    private final String doctor = "DOC_" + UUID.randomUUID();
    private final String operator = "LAB_" + UUID.randomUUID();
    private DriverManagerDataSource database;
    private JdbcClient jdbc;
    private ObjectMapper json;
    private ExaminationService exams;
    private String visit;

    @BeforeEach
    void setUp() throws IOException {
        database = new DriverManagerDataSource(
                "jdbc:h2:mem:exam-refund-" + UUID.randomUUID()
                        + ";MODE=MySQL;DB_CLOSE_DELAY=-1;LOCK_TIMEOUT=5000", "sa", "");
        runSql("schema.sql");
        runSql("lab-schema.sql");
        runSql("navigation-schema.sql");
        runSql("exam-scheduling-schema.sql");
        jdbc = JdbcClient.create(database);
        json = new ObjectMapper().setPropertyNamingStrategy(PropertyNamingStrategies.SNAKE_CASE);
        exams = new ExaminationService(jdbc, new LabOutbox(jdbc, json));

        String slot = "SLOT_" + UUID.randomUUID();
        String appointment = "APPT_" + UUID.randomUUID();
        visit = "VISIT_" + UUID.randomUUID();
        jdbc.sql("""
                INSERT INTO ai_triage_slots
                    (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
                VALUES (:slot, :doctor, '医生甲', '全科', :day, 'AM', 10, TRUE)
                """).param("slot", slot).param("doctor", doctor)
                .param("day", LocalDate.now(ZoneId.of("Asia/Shanghai"))).update();
        jdbc.sql("""
                INSERT INTO ai_triage_appointments
                    (appointment_id, patient_id, slot_id, status, created_at_ms)
                VALUES (:appointment, :patient, :slot, 'BOOKED', 1000)
                """).param("appointment", appointment).param("patient", patient)
                .param("slot", slot).update();
        jdbc.sql("""
                INSERT INTO ai_triage_encounters
                    (encounter_id, appointment_id, doctor_id, doctor_name, department, started_at_ms,
                     version, chief_complaint, present_illness, past_history, physical_examination,
                     diagnosis, treatment)
                VALUES (:visit, :appointment, :doctor, '医生甲', '全科', 2000, 0,
                        '', '', '', '', '', '')
                """).param("visit", visit).param("appointment", appointment)
                .param("doctor", doctor).update();
    }

    @Test
    void calledButUnacceptedOrderRefundsThroughActiveClaimAndRetriesIdempotently() throws Exception {
        String orderNo = "ORD_ACTIVE";
        String examId = insertOrder("PAID", orderNo, "PAID", false, true);
        exams.call(operator, examId);

        exams.refund(examId, patient, orderNo);
        exams.refund(examId, patient, orderNo);

        assertThat(exams.patientExam(patient, examId).calledAtMs()).isNotNull();
        assertThatThrownBy(() -> exams.accept(operator, examId))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("正在退款");

        var first = exams.claim(examId, patient, null);
        assertThat(first.action()).isEqualTo("REFUND");
        assertThat(first.orderNo()).isEqualTo(orderNo);
        exams.acknowledge(new ExaminationService.Ack(
                examId, first.leaseId(), orderNo, "RETRY", null));

        exams.refund(examId, patient, orderNo);
        var retried = exams.claim(examId, patient, null);
        assertThat(retried.action()).isEqualTo("REFUND");
        assertThat(retried.orderNo()).isEqualTo(orderNo);
        exams.acknowledge(new ExaminationService.Ack(
                examId, retried.leaseId(), orderNo, "REFUNDED", null));
        exams.refund(examId, patient, orderNo);
        exams.acknowledge(new ExaminationService.Ack(
                examId, retried.leaseId(), orderNo, "REFUNDED", null));

        var refunded = exams.patientExam(patient, examId);
        assertThat(refunded.status()).isEqualTo("CANCELLED");
        assertThat(refunded.billingStatus()).isEqualTo("REFUNDED");
        JsonNode cancellation = json.readTree(jdbc.sql("""
                SELECT payload FROM ai_triage_lab_outbox
                 WHERE exam_id=:id AND event_seq=50
                """).param("id", examId).query(String.class).single());
        assertThat(cancellation.path("tasks").get(0).path("status").asText())
                .isEqualTo("CANCELLED");
        assertThat(jdbc.sql("""
                SELECT COUNT(*) FROM ai_triage_lab_outbox
                 WHERE exam_id=:id AND event_seq=50
                """).param("id", examId).query(Long.class).single()).isEqualTo(1);
    }

    @Test
    void backgroundClaimRecoversDurableRefundIntent() {
        String orderNo = "ORD_BACKGROUND";
        String examId = insertOrder("PAID", orderNo, "PAID", false, true);
        exams.refund(examId, patient, orderNo);

        var task = exams.claim();

        assertThat(task).isNotNull();
        assertThat(task.examId()).isEqualTo(examId);
        assertThat(task.action()).isEqualTo("REFUND");
        assertThat(task.orderNo()).isEqualTo(orderNo);
    }

    @Test
    void acceptedOrderCannotRefund() {
        String orderNo = "ORD_ACCEPTED";
        String examId = insertOrder("PAID", orderNo, "PAID", false, true);
        exams.accept(operator, examId);

        assertThatThrownBy(() -> exams.refund(examId, patient, orderNo))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("仅未受理");
        assertThat(exams.patientExam(patient, examId).status()).isEqualTo("ACCEPTED");
    }

    @Test
    void claimOnlyResumesPaidOrdersWithRealDurableRefundIntent() {
        String sim = insertOrder("PAID", "SIM_LEGACY", "PAID", true, false);
        String withoutIntent = insertOrder("PAID", "ORD_NO_INTENT", "PAID", false, false);
        String refundingWithoutIntent =
                insertOrder("PAID", "ORD_REFUNDING", "REFUNDING", false, false);
        List<String> terminal = List.of("CANCELLED", "ACCEPTED", "PUBLISHED", "REVIEWED").stream()
                .map(status -> insertOrder(status, "ORD_" + status, "PAID", true, false))
                .toList();

        assertThatThrownBy(() -> exams.refund(sim, patient, "SIM_LEGACY"))
                .isInstanceOf(ApiException.class);
        for (String examId : java.util.stream.Stream.concat(
                java.util.stream.Stream.of(sim, withoutIntent, refundingWithoutIntent),
                terminal.stream()).toList()) {
            assertThat(exams.claim(examId, patient, null)).isNull();
        }
        assertThat(exams.claim()).isNull();
    }

    private String insertOrder(String status, String orderNo, String billingStatus,
                               boolean refundRequested, boolean terminal) {
        String examId = "EXAM_" + UUID.randomUUID();
        jdbc.sql("""
                INSERT INTO ai_triage_exam_orders
                    (exam_id, encounter_id, request_id, code, name, price_cents, note,
                     status, created_at_ms, paid_at_ms)
                VALUES (:exam, :visit, :request, 'CBC', '血常规', 2000, '', :status, 3000, 3500)
                """).param("exam", examId).param("visit", visit)
                .param("request", UUID.randomUUID().toString()).param("status", status).update();
        jdbc.sql("""
                INSERT INTO ai_triage_exam_settlements
                    (exam_id, order_no, billing_status, action, refund_requested, terminal,
                     available_at_ms, paid_at_ms, created_at_ms, updated_at_ms)
                VALUES (:exam, :orderNo, :billingStatus, :action, :refundRequested, :terminal,
                        0, 3500, 3000, 3000)
                """).param("exam", examId).param("orderNo", orderNo)
                .param("billingStatus", billingStatus)
                .param("action", refundRequested ? "REFUND" : null)
                .param("refundRequested", refundRequested).param("terminal", terminal).update();
        return examId;
    }

    private void runSql(String file) throws IOException {
        String sql = new ClassPathResource(file).getContentAsString(StandardCharsets.UTF_8)
                .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                .replace(" DEFAULT CHARACTER SET utf8mb4", "")
                .replace("enabled IN (0,1)", "enabled IN (FALSE, TRUE)")
                .replace(" STORED", "");
        new ResourceDatabasePopulator(new ByteArrayResource(sql.getBytes(StandardCharsets.UTF_8)))
                .execute(database);
    }
}
