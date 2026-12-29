package com.neusoft.triage.lab;

import static org.assertj.core.api.Assertions.assertThat;
import static org.springframework.test.web.client.match.MockRestRequestMatchers.content;
import static org.springframework.test.web.client.match.MockRestRequestMatchers.header;
import static org.springframework.test.web.client.match.MockRestRequestMatchers.method;
import static org.springframework.test.web.client.match.MockRestRequestMatchers.requestTo;
import static org.springframework.test.web.client.response.MockRestResponseCreators.withSuccess;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicBoolean;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.core.io.ClassPathResource;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.DriverManagerDataSource;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;
import org.springframework.http.HttpMethod;
import org.springframework.http.MediaType;
import org.springframework.test.web.client.MockRestServiceServer;
import org.springframework.web.client.RestClient;

class LabOutboxWorkerTest {
    private record Call(String type, String examId, String eventId, String payload) {}

    private JdbcClient jdbc;
    private ExaminationService exams;
    private String patient;
    private String doctor;
    private String operator;
    private String visit;

    @BeforeEach
    void setUp() throws IOException {
        patient = "P_" + UUID.randomUUID();
        doctor = "DOC_" + UUID.randomUUID();
        operator = "LAB_" + UUID.randomUUID();
        var database = new DriverManagerDataSource(
                "jdbc:h2:mem:lab-" + UUID.randomUUID()
                        + ";MODE=MySQL;DB_CLOSE_DELAY=-1;LOCK_TIMEOUT=5000", "sa", "");
        for (String file : List.of("schema.sql", "lab-schema.sql", "navigation-schema.sql", "exam-scheduling-schema.sql")) {
            String sql = new ClassPathResource(file).getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" DEFAULT CHARACTER SET utf8mb4", "")
                    .replace("enabled IN (0,1)", "enabled IN (FALSE, TRUE)")
                    .replace(" STORED", "");
            new ResourceDatabasePopulator(new ByteArrayResource(sql.getBytes(StandardCharsets.UTF_8)))
                    .execute(database);
        }
        jdbc = JdbcClient.create(database);
        var json = new ObjectMapper().setPropertyNamingStrategy(PropertyNamingStrategies.SNAKE_CASE);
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
    void failedDeliveryRetriesSameEventBeforeLaterStatesForTheSameOrder() {
        var order = exams.order(doctor, visit, UUID.randomUUID().toString(), "CBC", "");
        pay(order.examId());
        exams.accept(operator, order.examId());
        exams.perform(operator, order.examId());
        List<String> eventIds = jdbc.sql("""
                SELECT event_id FROM ai_triage_lab_outbox WHERE exam_id=:id ORDER BY event_seq
                """).param("id", order.examId()).query(String.class).list();
        assertThat(eventIds).hasSize(4);

        List<Call> calls = new ArrayList<>();
        AtomicBoolean failFirst = new AtomicBoolean(true);
        var worker = new LabOutboxWorker(jdbc, (type, examId, eventId, payload) -> {
            if (failFirst.getAndSet(false)) throw new IllegalStateException("scheduling unavailable");
            calls.add(new Call(type, examId, eventId, payload));
        });

        assertThat(worker.drain()).isEqualTo(1);
        assertThat(calls).isEmpty();
        assertThat(outboxStatus(order.examId(), 10)).isEqualTo("RETRY");
        assertThat(outboxStatus(order.examId(), 20)).isEqualTo("PENDING");
        assertThat(jdbc.sql("""
                SELECT attempts FROM ai_triage_lab_outbox WHERE exam_id=:id AND event_seq=10
                """).param("id", order.examId()).query(Integer.class).single()).isEqualTo(1);

        jdbc.sql("UPDATE ai_triage_lab_outbox SET available_at_ms=0 WHERE exam_id=:id")
                .param("id", order.examId()).update();
        assertThat(worker.drain()).isEqualTo(4);
        assertThat(calls).extracting(Call::eventId).containsExactlyElementsOf(eventIds);
        assertThat(calls).extracting(Call::type).containsExactly(
                "TASK_SYNC", "QUEUE_UPDATE", "TASK_SYNC", "QUEUE_UPDATE");
        assertThat(calls).allMatch(call -> call.examId().equals(order.examId()));
        assertThat(jdbc.sql("""
                SELECT status FROM ai_triage_lab_outbox WHERE exam_id=:id ORDER BY event_seq
                """).param("id", order.examId()).query(String.class).list())
                .containsOnly("SENT");
        assertThat(worker.drain()).isZero();
    }

    @Test
    void blankEndpointLeavesDurableEventsUntouched() {
        var order = exams.order(doctor, visit, UUID.randomUUID().toString(), "CBC", "");
        pay(order.examId());
        var worker = new LabOutboxWorker(jdbc, (LabOutboxWorker.Transport) null);
        assertThat(worker.drain()).isZero();
        assertThat(outboxStatus(order.examId(), 10)).isEqualTo("PENDING");
    }

    private void pay(String examId) {
        var task = exams.claim(examId, patient, null);
        exams.acknowledge(new ExaminationService.Ack(examId, task.leaseId(),
                "ORD_" + examId, "PAID", 2500L));
    }

    @Test
    void productionTransportUsesInternalPathsTokenAndSnakeCasePayloads() {
        RestClient.Builder builder = RestClient.builder();
        MockRestServiceServer server = MockRestServiceServer.bindTo(builder).build();
        var transport = LabOutboxWorker.httpTransport("http://scheduling.test/", "test-token", builder);
        String taskPayload = "{\"source_system\":\"outpatient\",\"tasks\":[]}";
        String queuePayload = "{\"queue_entry_id\":\"JQ_1\",\"status\":\"IN_SERVICE\"}";
        server.expect(requestTo("http://scheduling.test/internal/v1/ai-triage/exam-tasks/sync"))
                .andExpect(method(HttpMethod.POST))
                .andExpect(header("X-Internal-Token", "test-token"))
                .andExpect(header("X-Request-ID", "EVT_TASK"))
                .andExpect(content().json(taskPayload))
                .andRespond(withSuccess("{}", MediaType.APPLICATION_JSON));
        server.expect(requestTo("http://scheduling.test/internal/v1/ai-triage/exam-queues/EXAM_1"))
                .andExpect(method(HttpMethod.PUT))
                .andExpect(header("X-Internal-Token", "test-token"))
                .andExpect(header("X-Request-ID", "EVT_QUEUE"))
                .andExpect(content().json(queuePayload))
                .andRespond(withSuccess("{}", MediaType.APPLICATION_JSON));

        transport.deliver("TASK_SYNC", "EXAM_1", "EVT_TASK", taskPayload);
        transport.deliver("QUEUE_UPDATE", "EXAM_1", "EVT_QUEUE", queuePayload);
        server.verify();
    }

    private String outboxStatus(String examId, int sequence) {
        return jdbc.sql("""
                SELECT status FROM ai_triage_lab_outbox
                 WHERE exam_id=:id AND event_seq=:sequence
                """).param("id", examId).param("sequence", sequence)
                .query(String.class).single();
    }
}
