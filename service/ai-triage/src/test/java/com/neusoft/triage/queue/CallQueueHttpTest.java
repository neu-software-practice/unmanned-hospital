package com.neusoft.triage.queue;

import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.List;
import javax.sql.DataSource;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.AutoConfigureMockMvc;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.core.io.ClassPathResource;
import org.springframework.http.HttpHeaders;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;
import org.springframework.test.web.servlet.MockMvc;

@SpringBootTest(properties = {
        "spring.datasource.url=jdbc:h2:mem:call-queue-http;MODE=MySQL;DB_CLOSE_DELAY=-1",
        "spring.datasource.username=sa", "spring.datasource.password=",
        "spring.sql.init.mode=never", "triage.internal-token=call-queue-fixture"
})
@AutoConfigureMockMvc
class CallQueueHttpTest {
    private static final String BASE = "/v1/ai-triage";
    private static final LocalDate TODAY = LocalDate.now(ZoneId.of("Asia/Shanghai"));

    @Autowired private MockMvc http;
    @Autowired private DataSource dataSource;
    @Autowired private JdbcClient jdbc;

    @BeforeEach
    void prepareDatabase() throws IOException {
        for (String file : List.of("schema.sql", "navigation-schema.sql")) {
            String sql = new ClassPathResource(file).getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4", "")
                    .replace(" DEFAULT CHARACTER SET utf8mb4", "")
                    .replace("enabled IN (0,1)", "enabled IN (FALSE, TRUE)")
                    .replace(" STORED", "");
            new ResourceDatabasePopulator(new ByteArrayResource(sql.getBytes(StandardCharsets.UTF_8)))
                    .execute(dataSource);
        }
        for (String table : List.of("call_next_requests", "call_queue_entries", "call_queue_locks",
                "encounters", "appointment_visits", "booking_requests", "appointments", "slots",
                "navigation_edges", "navigation_costs", "navigation_locations", "navigation_nodes")) {
            jdbc.sql("DELETE FROM ai_triage_" + table).update();
        }
        jdbc.sql("""
                INSERT INTO ai_triage_navigation_nodes (node_id, floor, x, y, z, node_type)
                VALUES ('N10', 1, 1, 0, 1, 'ROOM_ENTRANCE'), ('N11', 1, 2, 0, 2, 'ROOM_ENTRANCE'),
                       ('N17', 1, 3, 0, 3, 'ROOM_ENTRANCE')
                """).update();
        jdbc.sql("""
                INSERT INTO ai_triage_navigation_locations
                    (location_id, name, zone_code, location_type, position_type, node_id)
                VALUES ('demo-1-10', '呼吸内科诊室', 'medicine', 'CLINIC', 'door_on_route', 'N10'),
                       ('demo-1-11', '消化内科诊室', 'medicine', 'CLINIC', 'door_on_route', 'N11'),
                       ('demo-1-17', '肾内科诊室', 'medicine', 'CLINIC', 'door_on_route', 'N17')
                """).update();
        insertSlot("SLOT_AM", "DOC_001", TODAY, "AM");
        insertSlot("SLOT_PM", "DOC_001", TODAY, "PM");
        insertSlot("SLOT_OTHER", "DOC_002", TODAY, "AM");
        insertSlot("SLOT_DOC4", "DOC_004", TODAY, "AM");
        insertSlot("SLOT_TOMORROW", "DOC_001", TODAY.plusDays(1), "AM");
        insertAppointment("APPT_A", "P1", "SLOT_AM", "BOOKED", 1_000L);
        insertAppointment("APPT_B", "P2", "SLOT_AM", "BOOKED", 2_000L);
        insertAppointment("APPT_C", "P3", "SLOT_AM", "BOOKED", 3_000L);
        insertAppointment("APPT_PM", "P4", "SLOT_PM", "BOOKED", 4_000L);
        insertAppointment("APPT_UNCHECKED", "P5", "SLOT_AM", "BOOKED", null);
        insertAppointment("APPT_DOC2", "P6", "SLOT_OTHER", "BOOKED", 1_500L);
        insertAppointment("APPT_DOC4", "P7", "SLOT_DOC4", "BOOKED", 1_500L);
        insertAppointment("APPT_TOMORROW", "P8", "SLOT_TOMORROW", "BOOKED", 1_500L);
        insertAppointment("APPT_CANCELLED", "P9", "SLOT_AM", "CANCELLED", null);
    }

    @Test
    void patientSeesStableQueueOnlyForOwnCheckedInAppointment() throws Exception {
        http.perform(get(BASE + "/appointments/APPT_B/queue").headers(patient("P2")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.code").value(0))
                .andExpect(jsonPath("$.request_id").value("call-queue-test"))
                .andExpect(jsonPath("$.data.appointment_id").value("APPT_B"))
                .andExpect(jsonPath("$.data.queue_no").value("A002"))
                .andExpect(jsonPath("$.data.current_no").doesNotExist())
                .andExpect(jsonPath("$.data.ahead_count").value(1))
                .andExpect(jsonPath("$.data.estimated_minutes").value(5))
                .andExpect(jsonPath("$.data.queue_status").value("WAITING"))
                .andExpect(jsonPath("$.data.called_at_ms").doesNotExist())
                .andExpect(jsonPath("$.data.location_id").value("demo-1-10"))
                .andExpect(jsonPath("$.data.location_name").value("呼吸内科诊室"));

        // The earlier check-in keeps its number even though it was generated lazily after APPT_B.
        http.perform(get(BASE + "/appointments/APPT_A/queue").headers(patient("P1")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.queue_no").value("A001"))
                .andExpect(jsonPath("$.data.ahead_count").value(0));

        http.perform(get(BASE + "/appointments/APPT_B/queue").headers(patient("P1")))
                .andExpect(status().isNotFound());
        http.perform(get(BASE + "/appointments/APPT_UNCHECKED/queue").headers(patient("P5")))
                .andExpect(status().isConflict());
        http.perform(get(BASE + "/appointments/APPT_CANCELLED/queue").headers(patient("P9")))
                .andExpect(status().isConflict());
        http.perform(get(BASE + "/appointments/APPT_A/queue").header("X-Patient-ID", "P1"))
                .andExpect(status().isUnauthorized())
                .andExpect(jsonPath("$.code").value(40101));
    }

    @Test
    void kidneyClinicDemoAppointmentIncludesNavigationDestination() throws Exception {
        insertSlot("SLOT_KIDNEY", "DOC_DEMO_021", TODAY, "AM");
        insertAppointment("APPT_KIDNEY", "P10", "SLOT_KIDNEY", "BOOKED", 1_000L);

        http.perform(get(BASE + "/appointments/APPT_KIDNEY/queue").headers(patient("P10")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.location_id").value("demo-1-17"))
                .andExpect(jsonPath("$.data.location_name").value("肾内科诊室"));
    }

    @Test
    void doctorQueueListsOwnTodayCheckedInPatientsInSlotOrder() throws Exception {
        http.perform(get(BASE + "/doctor/call-queue").headers(doctor("DOC_001")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.items.length()").value(4))
                .andExpect(jsonPath("$.data.items[0].appointment_id").value("APPT_A"))
                .andExpect(jsonPath("$.data.items[0].queue_no").value("A001"))
                .andExpect(jsonPath("$.data.items[1].appointment_id").value("APPT_B"))
                .andExpect(jsonPath("$.data.items[2].appointment_id").value("APPT_C"))
                .andExpect(jsonPath("$.data.items[3].appointment_id").value("APPT_PM"))
                .andExpect(jsonPath("$.data.items[3].queue_no").value("P001"))
                .andExpect(jsonPath("$.data.items[3].location_name").value("呼吸内科诊室"));

        http.perform(get(BASE + "/doctor/call-queue").headers(doctor("DOC_002")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.items.length()").value(1))
                .andExpect(jsonPath("$.data.items[0].appointment_id").value("APPT_DOC2"))
                .andExpect(jsonPath("$.data.items[0].location_id").doesNotExist())
                .andExpect(jsonPath("$.data.items[0].location_name").doesNotExist());

        http.perform(get(BASE + "/doctor/call-queue").headers(doctor("DOC_004")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.items[0].location_id").value("demo-1-11"))
                .andExpect(jsonPath("$.data.items[0].location_name").value("消化内科诊室"));
    }

    @Test
    void callSkipRequeueKeepSingleCalledPatientAndRequeueAtTail() throws Exception {
        http.perform(post(BASE + "/doctor/appointments/APPT_A/call").headers(doctor("DOC_001")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.queue_status").value("CALLED"))
                .andExpect(jsonPath("$.data.current_no").value("A001"))
                .andExpect(jsonPath("$.data.ahead_count").value(0))
                .andExpect(jsonPath("$.data.estimated_minutes").value(0))
                .andExpect(jsonPath("$.data.called_at_ms").isNumber());

        // Recall is allowed and keeps the patient CALLED.
        http.perform(post(BASE + "/doctor/appointments/APPT_A/call").headers(doctor("DOC_001")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.queue_status").value("CALLED"))
                .andExpect(jsonPath("$.data.called_at_ms").isNumber());

        http.perform(post(BASE + "/doctor/appointments/APPT_B/call").headers(doctor("DOC_001")))
                .andExpect(status().isConflict());

        // Patient sees the current called number while waiting.
        http.perform(get(BASE + "/appointments/APPT_B/queue").headers(patient("P2")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.current_no").value("A001"))
                .andExpect(jsonPath("$.data.ahead_count").value(1));

        http.perform(post(BASE + "/doctor/appointments/APPT_A/skip").headers(doctor("DOC_001")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.queue_status").value("SKIPPED"))
                .andExpect(jsonPath("$.data.current_no").doesNotExist())
                .andExpect(jsonPath("$.data.ahead_count").value(0));
        // Skipping twice is idempotent.
        http.perform(post(BASE + "/doctor/appointments/APPT_A/skip").headers(doctor("DOC_001")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.queue_status").value("SKIPPED"));

        // Skipped patient moved to the end of the AM queue.
        http.perform(get(BASE + "/doctor/call-queue").headers(doctor("DOC_001")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.items[0].appointment_id").value("APPT_B"))
                .andExpect(jsonPath("$.data.items[1].appointment_id").value("APPT_C"))
                .andExpect(jsonPath("$.data.items[2].appointment_id").value("APPT_A"))
                .andExpect(jsonPath("$.data.items[2].queue_status").value("SKIPPED"))
                .andExpect(jsonPath("$.data.items[3].appointment_id").value("APPT_PM"));

        http.perform(post(BASE + "/doctor/appointments/APPT_A/requeue").headers(doctor("DOC_001")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.queue_status").value("WAITING"))
                .andExpect(jsonPath("$.data.called_at_ms").doesNotExist())
                .andExpect(jsonPath("$.data.ahead_count").value(2));
        // Requeueing a waiting patient is idempotent.
        http.perform(post(BASE + "/doctor/appointments/APPT_A/requeue").headers(doctor("DOC_001")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.queue_status").value("WAITING"))
                .andExpect(jsonPath("$.data.ahead_count").value(2));
        http.perform(post(BASE + "/doctor/appointments/APPT_A/skip").headers(doctor("DOC_001")))
                .andExpect(status().isConflict());
    }

    @Test
    void callNextIsIdempotentAndOnlyOnePatientIsCalledAtATime() throws Exception {
        http.perform(post(BASE + "/doctor/call-next").headers(doctor("DOC_001")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.appointment_id").value("APPT_A"))
                .andExpect(jsonPath("$.data.queue_status").value("CALLED"));

        // Retrying with the same X-Request-ID replays the first called patient.
        http.perform(post(BASE + "/doctor/call-next").headers(doctor("DOC_001")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.appointment_id").value("APPT_A"))
                .andExpect(jsonPath("$.data.queue_status").value("CALLED"));

        http.perform(post(BASE + "/doctor/call-next").headers(doctor("DOC_001", "next-2")))
                .andExpect(status().isConflict());

        http.perform(post(BASE + "/doctor/appointments/APPT_A/skip").headers(doctor("DOC_001")))
                .andExpect(status().isOk());
        http.perform(post(BASE + "/doctor/call-next").headers(doctor("DOC_001", "next-2")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.appointment_id").value("APPT_B"))
                .andExpect(jsonPath("$.data.queue_status").value("CALLED"));

        // Missing X-Request-ID is rejected by the gateway identity filter.
        http.perform(post(BASE + "/doctor/call-next").header("X-Triage-Token", "call-queue-fixture")
                        .header("X-Doctor-ID", "DOC_001"))
                .andExpect(status().isBadRequest());
    }

    @Test
    void queueStatusFollowsRealAppointmentAndRejectsInvalidActions() throws Exception {
        http.perform(post(BASE + "/doctor/appointments/APPT_A/call").headers(doctor("DOC_001")))
                .andExpect(status().isOk());

        // Starting the visit without a separate call is still supported and drives queue status.
        jdbc.sql("UPDATE ai_triage_appointment_visits SET status = 'IN_PROGRESS' WHERE appointment_id = 'APPT_A'")
                .update();
        http.perform(get(BASE + "/appointments/APPT_A/queue").headers(patient("P1")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.queue_status").value("IN_PROGRESS"))
                .andExpect(jsonPath("$.data.ahead_count").value(0));
        // Once the called patient is in progress another patient can be called.
        http.perform(post(BASE + "/doctor/appointments/APPT_B/call").headers(doctor("DOC_001")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.queue_status").value("CALLED"));
        http.perform(post(BASE + "/doctor/appointments/APPT_A/call").headers(doctor("DOC_001")))
                .andExpect(status().isConflict());
        http.perform(post(BASE + "/doctor/appointments/APPT_A/skip").headers(doctor("DOC_001")))
                .andExpect(status().isConflict());
        http.perform(post(BASE + "/doctor/appointments/APPT_A/requeue").headers(doctor("DOC_001")))
                .andExpect(status().isConflict());

        jdbc.sql("UPDATE ai_triage_appointment_visits SET status = 'COMPLETED' WHERE appointment_id = 'APPT_A'")
                .update();
        http.perform(get(BASE + "/appointments/APPT_A/queue").headers(patient("P1")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.queue_status").value("COMPLETED"));

        // Another doctor's appointment is invisible, and only today's checked-in patients are callable.
        http.perform(post(BASE + "/doctor/appointments/APPT_A/call").headers(doctor("DOC_002")))
                .andExpect(status().isNotFound());
        http.perform(post(BASE + "/doctor/appointments/APPT_DOC2/call").headers(doctor("DOC_001")))
                .andExpect(status().isNotFound());
        http.perform(post(BASE + "/doctor/appointments/APPT_UNCHECKED/call").headers(doctor("DOC_001")))
                .andExpect(status().isConflict());
        http.perform(post(BASE + "/doctor/appointments/APPT_TOMORROW/call").headers(doctor("DOC_001")))
                .andExpect(status().isConflict());
        http.perform(post(BASE + "/doctor/appointments/bad%20id/call").headers(doctor("DOC_001")))
                .andExpect(status().isBadRequest());
    }

    @Test
    void callNextReportsEmptyQueue() throws Exception {
        jdbc.sql("UPDATE ai_triage_appointments SET status = 'CANCELLED' WHERE appointment_id IN ('APPT_A', 'APPT_B', 'APPT_C', 'APPT_PM')")
                .update();
        http.perform(post(BASE + "/doctor/call-next").headers(doctor("DOC_001", "empty-1")))
                .andExpect(status().isNotFound());
    }

    private void insertSlot(String id, String doctorId, LocalDate date, String timeSlot) {
        jdbc.sql("""
                INSERT INTO ai_triage_slots (slot_id, doctor_id, doctor_name, department,
                                             visit_date, time_slot, capacity, published)
                VALUES (:id, :doctor, '医生', '科室', :date, :slot, 10, TRUE)
                """).param("id", id).param("doctor", doctorId).param("date", date)
                .param("slot", timeSlot).update();
    }

    private void insertAppointment(String id, String patient, String slot, String status, Long checkedInAtMs) {
        jdbc.sql("""
                INSERT INTO ai_triage_appointments (appointment_id, patient_id, slot_id, status, created_at_ms)
                VALUES (:id, :patient, :slot, :status, 100)
                """).param("id", id).param("patient", patient).param("slot", slot).param("status", status)
                .update();
        if (checkedInAtMs != null) {
            jdbc.sql("""
                    INSERT INTO ai_triage_appointment_visits (appointment_id, checked_in_at_ms)
                    VALUES (:id, :checkedIn)
                    """).param("id", id).param("checkedIn", checkedInAtMs).update();
        }
    }

    private static HttpHeaders patient(String patientId) {
        return gateway("X-Patient-ID", patientId, "call-queue-test");
    }

    private static HttpHeaders doctor(String doctorId) {
        return doctor(doctorId, "call-queue-test");
    }

    private static HttpHeaders doctor(String doctorId, String requestId) {
        return gateway("X-Doctor-ID", doctorId, requestId);
    }

    private static HttpHeaders gateway(String header, String identity, String requestId) {
        HttpHeaders headers = new HttpHeaders();
        headers.set("X-Triage-Token", "call-queue-fixture");
        headers.set("X-Request-ID", requestId);
        headers.set(header, identity);
        return headers;
    }
}
