package com.neusoft.triage.booking;

import static org.assertj.core.api.Assertions.assertThat;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.put;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.Callable;
import java.util.concurrent.CyclicBarrier;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import javax.sql.DataSource;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.AutoConfigureMockMvc;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.context.annotation.Import;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.core.io.ClassPathResource;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.request.MockHttpServletRequestBuilder;

@SpringBootTest(properties = {
        "spring.datasource.url=jdbc:h2:mem:outpatient;MODE=MySQL;LOCK_TIMEOUT=5000",
        "spring.datasource.username=sa", "spring.datasource.password=",
        "spring.sql.init.mode=never", "triage.internal-token=unit-fixture"
})
@AutoConfigureMockMvc
@Import(BookingTestClockConfiguration.class)
class OutpatientEncounterHttpTest {
    private static final String ROOT = "/v1/ai-triage";
    private static final String QUEUE = ROOT + "/doctor/appointments";
    private static final String VISITS = ROOT + "/doctor/encounters/";
    private static final String RECORDS = ROOT + "/outpatient-records";
    private static final LocalDate TODAY = LocalDate.now(ZoneId.of("Asia/Shanghai"));

    @Autowired private MockMvc http;
    @Autowired private ObjectMapper json;
    @Autowired private JdbcClient jdbc;

    private final String id = UUID.randomUUID().toString();
    private final String patient = "P" + id;
    private final String doctor = "DOC_" + id;
    private final String slot = "SLOT_" + id;
    private String appointment;

    @BeforeAll
    static void schema(@Autowired DataSource db) throws IOException {
        for (String file : List.of("schema.sql", "care-schema.sql", "lab-schema.sql", "navigation-schema.sql", "exam-scheduling-schema.sql")) {
            // MySQL parses strings bound to JSON columns. H2 would double-encode them.
            String sql = new ClassPathResource(file).getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" DEFAULT CHARACTER SET utf8mb4", "")
                    .replace("enabled IN (0,1)", "enabled IN (FALSE, TRUE)")
                    .replace(" STORED", "")
                    .replace("body JSON", "body TEXT")
                    .replace("answers JSON", "answers TEXT");
            new ResourceDatabasePopulator(new ByteArrayResource(sql.getBytes(StandardCharsets.UTF_8))).execute(db);
        }
    }

    @BeforeEach
    void book() throws Exception {
        jdbc.sql("""
                INSERT INTO ai_triage_slots
                    (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
                VALUES (?, ?, '医生甲', '全科', ?, 'AM', 2, TRUE)
                """).params(slot, doctor, TODAY).update();
        appointment = ok(patient, post(ROOT + "/appointments").contentType("application/json")
                .content(json.writeValueAsBytes(Map.of("slot_id", slot)))).required("appointment_id").asText();
    }

    @Test
    void queueAndEncounterAreLimitedToCheckedInAppointmentsOfTheAssignedDoctor() throws Exception {
        String start = QUEUE + "/" + appointment + "/start";
        assertThat(ok(doctor, get(QUEUE)).at("/appointments/0/appointment_id").asText()).isEqualTo(appointment);
        assertThat(ok("DOC_OTHER", get(QUEUE)).required("total").asInt()).isZero();
        rejected(doctor, post(start), 40901);
        rejected(patient, post(start), 40101);
        checkIn();
        rejected("DOC_OTHER", post(start), 40401);
        var current = ok(doctor, post(start));
        String path = VISITS + current.required("encounter_id").asText();
        byte[] note = note(current.required("version").asInt(), "越权");
        rejected("DOC_OTHER", get(path), 40401);
        rejected("DOC_OTHER", put(path + "/draft").contentType("application/json").content(note), 40401);
        rejected("DOC_OTHER", post(path + "/sign").contentType("application/json").content(note), 40401);
        rejected(doctor, put(QUEUE + "/" + appointment + "/visit-status")
                .contentType("application/json").content("{\"status\":\"COMPLETED\"}"), 40901);
        assertThat(ok(doctor, get(path)).required("status").asText()).isEqualTo("IN_PROGRESS");
    }

    @Test
    void cancelledAppointmentIsHiddenAndCannotBeStarted() throws Exception {
        ok(patient, post(ROOT + "/appointments/" + appointment + "/cancel"));
        assertThat(ok(doctor, get(QUEUE)).required("total").asInt()).isZero();
        rejected(doctor, post(QUEUE + "/" + appointment + "/start"), 40901);
    }

    @Test
    void startingAPreloadedEncounterRepairsVisitStatusWithoutCreatingAnotherEncounter() throws Exception {
        checkIn();
        String start = QUEUE + "/" + appointment + "/start";
        var original = ok(doctor, post(start));
        String encounter = original.required("encounter_id").asText();
        jdbc.sql("UPDATE ai_triage_appointment_visits SET status = NULL WHERE appointment_id = ?")
                .param(appointment).update();
        var resumed = ok(doctor, post(start));
        assertThat(resumed.required("encounter_id").asText()).isEqualTo(encounter);
        assertThat(resumed.required("status").asText()).isEqualTo("IN_PROGRESS");
        assertThat(ok(doctor, get(QUEUE + "?scope=active")).at("/appointments/0/encounter_id").asText())
                .isEqualTo(encounter);
        assertThat(jdbc.sql("SELECT COUNT(*) FROM ai_triage_encounters WHERE appointment_id = ?")
                .param(appointment).query(Long.class).single()).isEqualTo(1L);
        assertThat(ok(doctor, post(start))).isEqualTo(resumed);
    }

    @Test
    void simultaneousStartsResumeOneVisitAndConflictingDraftsNeverOverwriteEachOther() throws Exception {
        checkIn();
        String start = QUEUE + "/" + appointment + "/start";
        var starts = race(() -> ok(doctor, post(start)), () -> ok(doctor, post(start)));
        assertThat(starts.get(0)).isEqualTo(starts.get(1));
        var visit = starts.get(0);
        String encounter = visit.required("encounter_id").asText();
        assertThat(encounter).startsWith("ENC_");
        int version = visit.required("version").asInt();
        String path = VISITS + encounter;
        var edits = race(() -> draft(path, note(version, "甲")), () -> draft(path, note(version, "乙")));
        assertThat(edits).containsExactlyInAnyOrder(200, 409);
        var saved = ok(doctor, get(path));
        assertThat(saved.required("version").asInt()).isEqualTo(version + 1);
        assertThat(saved.required("treatment").asText()).isEqualTo(edits.get(0) == 200 ? "甲" : "乙");
        rejected(doctor, post(path + "/sign").contentType("application/json").content(note(version, "旧稿")), 40901);

        jdbc.sql("UPDATE ai_triage_slots SET visit_date = ? WHERE slot_id = ?").params(TODAY.minusDays(1), slot).update();
        assertThat(ok(doctor, get(QUEUE)).required("total").asInt()).isZero();
        assertThat(ok(doctor, get(QUEUE + "?scope=active")).at("/appointments/0/encounter_id").asText())
                .isEqualTo(encounter);
        assertThat(ok(doctor, post(start))).isEqualTo(saved);
    }

    @Test
    void signingPublishesOneImmutableNonDemoRecordAccessibleFromThePatientAppointment() throws Exception {
        checkIn();
        var visit = ok(doctor, post(QUEUE + "/" + appointment + "/start"));
        String encounter = visit.required("encounter_id").asText();
        String path = VISITS + encounter;
        var saved = ok(doctor, put(path + "/draft").contentType("application/json")
                .content(json.writeValueAsBytes(Map.of("version", visit.required("version").asInt(), "chief_complaint", "草稿"))));
        assertThat(saved.required("chief_complaint").asText()).isEqualTo("草稿");
        rejected(patient, get(RECORDS + "/" + encounter), 40401);
        assertThat(ok(patient, get(RECORDS)).required("total").asInt()).isZero();
        int version = saved.required("version").asInt();
        rejected(doctor, post(path + "/sign").contentType("application/json").content(note(version, "  ")), 40001);
        rejected(doctor, put(path + "/draft").contentType("application/json").content(note(version, "长".repeat(2001))), 40001);
        byte[] payload = note(version, "签署时修改的医嘱");
        var signed = ok(doctor, post(path + "/sign").contentType("application/json").content(payload));
        assertThat(signed.required("status").asText()).isEqualTo("COMPLETED");
        assertThat(ok(doctor, post(path + "/sign").contentType("application/json").content(payload))).isEqualTo(signed);
        rejected(doctor, post(path + "/sign").contentType("application/json").content(note(version, "修改签署内容")), 40901);
        rejected(doctor, put(path + "/draft").contentType("application/json")
                .content(note(signed.required("version").asInt(), "覆盖")), 40901);

        assertThat(ok(doctor, get(QUEUE + "?scope=active")).required("total").asInt()).isZero();
        assertThat(ok(doctor, get(QUEUE + "?scope=history")).at("/appointments/0/encounter_id").asText()).isEqualTo(encounter);
        var booking = ok(patient, get(ROOT + "/appointments/" + appointment));
        assertThat(booking.required("status").asText()).isEqualTo("COMPLETED");
        assertThat(booking.required("encounter_id").asText()).isEqualTo(encounter);
        var record = ok(patient, get(RECORDS + "/" + booking.get("encounter_id").asText()));
        assertThat(record.required("appointment_id").asText()).isEqualTo(appointment);
        assertThat(record.required("demo").isBoolean()).isTrue();
        assertThat(record.get("demo").booleanValue()).isFalse();
        assertThat(signed.required("signed_at_ms").asLong()).isPositive();
        assertThat(record.required("created_at_ms")).isEqualTo(signed.required("signed_at_ms"));
        assertThat(record.required("treatment").asText()).isEqualTo("签署时修改的医嘱");
        assertThat(record.required("chief_complaint").asText()).isEqualTo("测试主诉");
        assertThat(ok(patient, get(RECORDS)).required("items")).containsExactly(record);
        rejected("P_OTHER", get(RECORDS + "/" + encounter), 40401);
    }

    @Test
    void checkedInAppointmentsCannotStartAfterTheVisitDay() throws Exception {
        checkIn();
        jdbc.sql("UPDATE ai_triage_slots SET visit_date = ? WHERE slot_id = ?").params(TODAY.minusDays(1), slot).update();
        rejected(doctor, post(QUEUE + "/" + appointment + "/start"), 40901);
        assertThat(ok(doctor, get(QUEUE + "?scope=active")).required("total").asInt()).isZero();
    }

    @Test
    void legacyActiveAppointmentResumesThroughEitherEntryPointWithoutASecondEncounter() throws Exception {
        checkIn();
        jdbc.sql("UPDATE ai_triage_appointment_visits SET status = 'IN_PROGRESS' WHERE appointment_id = ?")
                .param(appointment).update();
        jdbc.sql("UPDATE ai_triage_slots SET visit_date = ? WHERE slot_id = ?").params(TODAY.minusDays(1), slot).update();

        String root = QUEUE + "/" + appointment;
        var legacy = ok(doctor, put(root + "/visit-status").contentType("application/json")
                .content("{\"status\":\"IN_PROGRESS\"}"));
        assertThat(legacy.required("encounter_id").asText()).startsWith("ENC_");
        var resumed = ok(doctor, post(root + "/start"));
        assertThat(resumed.required("encounter_id")).isEqualTo(legacy.get("encounter_id"));
        assertThat(resumed.required("status").asText()).isEqualTo("IN_PROGRESS");
        assertThat(ok(patient, get(RECORDS)).required("total").asInt()).isZero();
    }

    @Test
    void failedPatientPublicationRollsBackSignatureAndAppointmentCompletion() throws Exception {
        checkIn();
        var before = ok(doctor, post(QUEUE + "/" + appointment + "/start"));
        String path = VISITS + before.required("encounter_id").asText();
        byte[] body = json.writeValueAsBytes(Map.of("version", before.required("version").asInt(),
                "chief_complaint", "演示主诉", "diagnosis", "演示诊断", "treatment", "故障测试", "follow_up", true));
        // Fail the document write in the database, after the transaction has started.
        jdbc.sql("ALTER TABLE ai_triage_care_documents ADD CONSTRAINT fail_publication CHECK (body NOT LIKE '%故障测试%')")
                .update();
        try {
            rejected(doctor, post(path + "/sign").contentType("application/json").content(body), 50001);
            assertThat(ok(doctor, get(path))).isEqualTo(before);
            assertThat(ok(patient, get(ROOT + "/follow-ups/plans")).required("total").asInt()).isZero();
            assertThat(ok(patient, get(ROOT + "/appointments/" + appointment)).required("status").asText())
                    .isEqualTo("IN_PROGRESS");
            assertThat(ok(patient, get(RECORDS)).required("total").asInt()).isZero();
        } finally {
            jdbc.sql("ALTER TABLE ai_triage_care_documents DROP CONSTRAINT fail_publication").update();
        }
        ok(doctor, post(path + "/sign").contentType("application/json").content(body));
        assertThat(ok(patient, get(RECORDS)).required("total").asInt()).isOne();
    }

    @Test
    void followUpRequiresExplicitSigningAndIsLinkedToExactlyOnePatientAndVisit() throws Exception {
        checkIn();
        var visit = ok(doctor, post(QUEUE + "/" + appointment + "/start"));
        String id = visit.required("encounter_id").asText();
        String path = VISITS + id;
        String followUps = ROOT + "/follow-ups";
        var body = json.createObjectNode().put("version", 0).put("chief_complaint", "演示主诉")
                .put("diagnosis", "门诊诊断").put("treatment", "演示医嘱").put("follow_up", true);
        byte[] content = json.writeValueAsBytes(body);
        rejected(doctor, put(path + "/draft").contentType("application/json").content(content), 40001);
        rejected(doctor, post(path + "/sign").contentType("application/json")
                .content(json.writeValueAsBytes(body.put("follow_up", "true"))), 40001);
        var signed = ok(doctor, post(path + "/sign").contentType("application/json").content(content));
        assertThat(ok(doctor, post(path + "/sign").contentType("application/json").content(content)))
                .isEqualTo(signed);
        rejected(doctor, post(path + "/sign").contentType("application/json")
                .content(json.writeValueAsBytes(body.put("follow_up", false))), 40901);
        long due = signed.required("signed_at_ms").asLong() + TimeUnit.DAYS.toMillis(7);
        assertThat(signed.required("follow_up_due_at_ms").asLong()).isEqualTo(due);
        assertThat(ok(patient, get(RECORDS + "/" + id)).required("follow_up_due_at_ms").asLong()).isEqualTo(due);
        var plans = ok(patient, get(followUps + "/plans"));
        assertThat(plans.required("total").asInt()).isOne();
        assertThat(plans.at("/items/0/disease").asText()).isEqualTo("门诊诊断");
        assertThat(plans.at("/items/0/encounter_id").asText()).isEqualTo(id);
        assertThat(plans.at("/items/0/demo").booleanValue()).isFalse();
        var tasks = ok(patient, get(followUps + "/pending"));
        assertThat(tasks.required("total").asInt()).isOne();
        assertThat(tasks.at("/items/0/due_at_ms").asLong()).isEqualTo(due);
        assertThat(tasks.at("/items/0/encounter_id").asText()).isEqualTo(id);
        String task = followUps + "/" + tasks.at("/items/0/id").asText();
        rejected("P_OTHER", get(task), 40401);
        String answers = "{\"answers\":{\"symptoms\":\"演示反馈\"}}";
        rejected("P_OTHER", post(task + "/submit").contentType("application/json").content(answers), 40401);
        ok(patient, post(task + "/submit").contentType("application/json").content(answers));
        assertThat(ok(patient, get(followUps + "/pending")).required("total").asInt()).isZero();
        var updated = ok(patient, get(followUps + "/plans"));
        assertThat(updated.at("/items/0/completed_times").asInt()).isOne();
        assertThat(updated.at("/items/0/status").asText()).isEqualTo("COMPLETED");
    }

    private void checkIn() throws Exception {
        ok(patient, post(ROOT + "/appointments/" + appointment + "/check-in"));
    }

    private byte[] note(int version, String treatment) throws IOException {
        return json.writeValueAsBytes(Map.of("version", version, "chief_complaint", "测试主诉",
                "diagnosis", "测试诊断", "treatment", treatment));
    }

    private int draft(String path, byte[] body) throws Exception {
        return http.perform(as(doctor, put(path + "/draft").contentType("application/json").content(body)))
                .andReturn().getResponse().getStatus();
    }

    private static <T> List<T> race(Callable<T> first, Callable<T> second) throws Exception {
        var barrier = new CyclicBarrier(2);
        var pool = Executors.newFixedThreadPool(2);
        try {
            var a = pool.submit(() -> { barrier.await(5, TimeUnit.SECONDS); return first.call(); });
            var b = pool.submit(() -> { barrier.await(5, TimeUnit.SECONDS); return second.call(); });
            return List.of(a.get(10, TimeUnit.SECONDS), b.get(10, TimeUnit.SECONDS));
        } finally {
            pool.shutdownNow();
        }
    }

    private MockHttpServletRequestBuilder as(String caller, MockHttpServletRequestBuilder request) {
        return request.header("X-Triage-Token", "unit-fixture").header("X-Request-ID", UUID.randomUUID().toString())
                .header(caller.startsWith("DOC_") ? "X-Doctor-ID" : "X-Patient-ID", caller);
    }

    private JsonNode ok(String caller, MockHttpServletRequestBuilder request) throws Exception {
        byte[] response = http.perform(as(caller, request)).andExpect(status().isOk())
                .andExpect(jsonPath("$.code").value(0)).andReturn().getResponse().getContentAsByteArray();
        return json.readTree(response).required("data");
    }

    private void rejected(String caller, MockHttpServletRequestBuilder request, int code) throws Exception {
        http.perform(as(caller, request)).andExpect(status().is(code / 100)).andExpect(jsonPath("$.code").value(code));
    }
}
