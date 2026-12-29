package com.neu.hospital.journey;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.neu.hospital.scheduling.ExamSchedulingApplication;
import com.neu.hospital.scheduling.repository.SchedulingRepository;
import com.neu.hospital.scheduling.service.ExamSchedulingService;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.AutoConfigureMockMvc;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.boot.test.context.TestConfiguration;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Import;
import org.springframework.context.annotation.Primary;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.core.io.ClassPathResource;
import org.springframework.http.HttpHeaders;
import org.springframework.http.MediaType;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.jdbc.core.RowMapper;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.MvcResult;
import org.springframework.test.web.servlet.request.MockHttpServletRequestBuilder;
import org.springframework.test.context.TestExecutionListeners;
import org.springframework.test.context.support.DependencyInjectionTestExecutionListener;
import org.springframework.transaction.PlatformTransactionManager;

import javax.sql.DataSource;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.UUID;
import java.util.regex.Pattern;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.put;

@SpringBootTest(classes = ExamSchedulingApplication.class, properties = {
        "spring.datasource.url=jdbc:h2:mem:outpatient-journey-${random.uuid};MODE=MySQL;DB_CLOSE_DELAY=-1",
        "spring.datasource.driver-class-name=org.h2.Driver",
        "spring.datasource.username=sa",
        "spring.datasource.password=",
        "spring.sql.init.mode=never",
        "app.demo-enabled=false",
        "app.internal-token=outpatient-journey-acceptance"
})
@AutoConfigureMockMvc
@TestExecutionListeners(listeners = DependencyInjectionTestExecutionListener.class,
        mergeMode = TestExecutionListeners.MergeMode.REPLACE_DEFAULTS)
@Import(OutpatientJourneyIntegrationTest.H2SqlCompatibility.class)
class OutpatientJourneyIntegrationTest {
    private static final String PATIENT = "P10001";
    private static final String CBC_TASK = "EXAM_CBC_001";
    private static final String CT_TASK = "EXAM_CT_001";
    private static final String OTHER_PATIENT_TASK = "EXAM_OTHER_001";
    private static final String INTERNAL_TOKEN = "outpatient-journey-acceptance";
    private static final long ORDERED_AT_MS = 1_790_000_000_000L;
    private static final long COMPLETED_AT_MS = ORDERED_AT_MS + 60_000L;
    private static final Pattern MYSQL_IF = Pattern.compile("(?i)\\bIF\\s*\\(");

    @Autowired private MockMvc http;
    @Autowired private ObjectMapper json;
    @Autowired private JdbcTemplate jdbc;
    @Autowired private DataSource dataSource;
    @Autowired private SchedulingRepository repository;
    @Autowired private PlatformTransactionManager transactionManager;
    @Autowired private ExamJourneyService defaultJourney;

    @BeforeEach
    void prepareDatabase() throws IOException {
        for (String file : List.of("db/handoff/navigation-schema.sql", "db/migration/V1__exam_scheduling.sql")) {
            String script = new ClassPathResource(file).getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4", "")
                    .replace("enabled IN (0,1)", "enabled IN (FALSE, TRUE)")
                    .replace(" STORED", "");
            new ResourceDatabasePopulator(new ByteArrayResource(script.getBytes(StandardCharsets.UTF_8)))
                    .execute(dataSource);
        }
        for (String table : List.of(
                "ai_triage_exam_plan_items", "ai_triage_exam_plans", "ai_triage_exam_queue_entries",
                "ai_triage_exam_item_locations", "ai_triage_exam_room_configs", "ai_triage_exam_tasks",
                "ai_triage_navigation_costs", "ai_triage_navigation_edges",
                "ai_triage_navigation_locations", "ai_triage_navigation_nodes")) {
            jdbc.update("DELETE FROM " + table);
        }
        seedNavigationAndExamMapping();
    }

    @Test
    void laboratoryCompletionRemovesQueueAndNavigatesNext() throws Exception {
        data(internal("/internal/v1/ai-triage/exam-tasks/sync", "patient-seed")
                .contentType(MediaType.APPLICATION_JSON).content(syncBody("PENDING", null)), 200);
        JsonNode started = data(patient(post("/v1/ai-triage/journey/start"), "patient-start")
                .contentType(MediaType.APPLICATION_JSON).content("{\"current_location\":\"lobby\"}"), 200);
        String step = stepBody(started.path("plan").path("plan_id").asText(),
                started.path("plan").path("revision").asInt(), CBC_TASK);
        data(patient(post("/v1/ai-triage/journey/arrivals"), "patient-arrive")
                .contentType(MediaType.APPLICATION_JSON).content(step), 200);
        assertClientRejected(http.perform(patient(post("/v1/ai-triage/journey/completions"), "patient-complete")
                .contentType(MediaType.APPLICATION_JSON).content(step)).andReturn());
        assertEquals("PENDING", taskStatus(CBC_TASK));
        data(internal("/internal/v1/ai-triage/exam-tasks/sync", "lab-completed")
                .contentType(MediaType.APPLICATION_JSON).content(syncOneCompletedBody(CBC_TASK, "CBC", "ENC_001")), 200);
        long finishedAt = System.currentTimeMillis();
        repository.upsertQueue("ignored", CBC_TASK, "blood", "COMPLETED", 0, ORDERED_AT_MS,
                finishedAt, finishedAt);
        JsonNode next = data(patient(get("/v1/ai-triage/journey"), "after-lab-complete"), 200);
        assertEquals(CT_TASK, next.path("current_task").path("task_id").asText());
        assertEquals("COMPLETED", taskStatus(CBC_TASK));
        assertEquals("COMPLETED", jdbc.queryForObject(
                "SELECT status FROM ai_triage_exam_queue_entries WHERE task_id=?", String.class, CBC_TASK));
        assertEquals(0, data(patient(get("/v1/ai-triage/exam-rooms/blood/queue"), "patient-queue") ,200)
                .path("waiting_count").asInt());
        assertEquals(0, jdbc.queryForObject(
                "SELECT COUNT(*) FROM ai_triage_exam_queue_entries WHERE task_id=?", Integer.class, CT_TASK));
        assertClientRejected(http.perform(patient(post("/v1/ai-triage/journey/completions"), "patient-retry")
                .contentType(MediaType.APPLICATION_JSON).content(step)).andReturn());
        assertEquals("PENDING", taskStatus(CT_TASK));
    }

    @Test
    void formalJourneyStartsFromSyncedTasksAndSupportsUpstreamCompletion() throws Exception {
        insertPriorEncounterHistory();
        insertLegacyDemoTaskAndQueue();
        JsonNode synced = data(internal("/internal/v1/ai-triage/exam-tasks/sync", "sync-pending")
                .contentType(MediaType.APPLICATION_JSON)
                .content(syncBody("PENDING", null)), 200);
        assertEquals(3, synced.path("synced").asInt());

        var stored = jdbc.queryForMap("""
                SELECT patient_id,source_system,source_patient_id,source_order_id,source_order_item_id,
                       source_registration_id,exam_item_id,status,completed_at_ms
                FROM ai_triage_exam_tasks WHERE task_id=?
                """, CBC_TASK);
        assertEquals(PATIENT, stored.get("patient_id"));
        assertEquals("outpatient", stored.get("source_system"));
        assertEquals(PATIENT, stored.get("source_patient_id"));
        assertEquals("ENC_001", stored.get("source_order_id"));
        assertEquals(CBC_TASK, stored.get("source_order_item_id"));
        assertEquals("APPT_001", stored.get("source_registration_id"));
        assertEquals("CBC", stored.get("exam_item_id"));
        assertEquals("PENDING", stored.get("status"));
        assertNull(stored.get("completed_at_ms"));

        JsonNode started = data(patient(post("/v1/ai-triage/journey/start"), "start")
                .contentType(MediaType.APPLICATION_JSON)
                .content("{\"current_location\":\"lobby\"}"), 200);
        assertEquals("ACTIVE", started.path("status").asText());
        assertEquals(PATIENT, started.path("plan").path("patient_id").asText());
        List<String> planned = new ArrayList<>();
        started.path("plan").path("exam_sequence").forEach(item -> planned.add(item.path("task_id").asText()));
        assertEquals(List.of(CBC_TASK, CT_TASK), planned);
        assertFalse(planned.contains(OTHER_PATIENT_TASK));
        String planId = started.path("plan").path("plan_id").asText();
        int firstRevision = started.path("plan").path("revision").asInt();
        assertEquals(CBC_TASK, started.path("current_task").path("task_id").asText());

        JsonNode arrived = data(patient(post("/v1/ai-triage/journey/arrivals"), "arrival-1")
                .contentType(MediaType.APPLICATION_JSON)
                .content(stepBody(planId, firstRevision, CBC_TASK)), 200);
        assertEquals("ACTIVE", arrived.path("status").asText());
        assertNotNull(arrived.path("current_task").get("arrived_at_ms"));
        assertFalse(arrived.path("current_task").path("arrived_at_ms").isNull());
        String expectedQueueId = "JQ_" + UUID.nameUUIDFromBytes(CBC_TASK.getBytes(StandardCharsets.UTF_8))
                .toString().replace("-", "");
        assertEquals(expectedQueueId, jdbc.queryForObject(
                "SELECT queue_entry_id FROM ai_triage_exam_queue_entries WHERE task_id=?", String.class, CBC_TASK));
        assertEquals("WAITING", jdbc.queryForObject(
                "SELECT status FROM ai_triage_exam_queue_entries WHERE task_id=?", String.class, CBC_TASK));
        JsonNode formalQueue = data(patient(get("/v1/ai-triage/exam-rooms/blood/queue"), "formal-queue"), 200);
        assertEquals(1, formalQueue.path("waiting_count").asInt());
        assertEquals(1, formalQueue.path("entries").size());
        assertEquals("WAITING", jdbc.queryForObject(
                "SELECT status FROM ai_triage_exam_queue_entries WHERE task_id=?", String.class, "EXAM_DEMO_CT"));
        assertEquals("PENDING", taskStatus(CBC_TASK));

        MvcResult patientCompletion = http.perform(patient(post("/v1/ai-triage/journey/completions"), "complete-1")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(stepBody(planId, firstRevision, CT_TASK)))
                .andReturn();
        assertClientRejected(patientCompletion);
        assertEquals("PENDING", taskStatus(CBC_TASK));
        assertNull(jdbc.queryForObject(
                "SELECT completed_at_ms FROM ai_triage_exam_tasks WHERE task_id=?", Long.class, CBC_TASK));
        assertEquals("WAITING", jdbc.queryForObject(
                "SELECT status FROM ai_triage_exam_queue_entries WHERE task_id=?", String.class, CBC_TASK));

        Long arrivedAt = jdbc.queryForObject(
                "SELECT arrived_at_ms FROM ai_triage_exam_plan_items WHERE task_id=?", Long.class, CBC_TASK);
        MvcResult patientRestart = http.perform(patient(post("/v1/ai-triage/journey/restart"), "restart-1"))
                .andReturn();
        assertClientRejected(patientRestart);
        assertEquals("PENDING", taskStatus(CBC_TASK));
        assertEquals(arrivedAt, jdbc.queryForObject(
                "SELECT arrived_at_ms FROM ai_triage_exam_plan_items WHERE task_id=?", Long.class, CBC_TASK));
        assertEquals(expectedQueueId, jdbc.queryForObject(
                "SELECT queue_entry_id FROM ai_triage_exam_queue_entries WHERE task_id=?", String.class, CBC_TASK));
        assertEquals("ACTIVE", jdbc.queryForObject(
                "SELECT status FROM ai_triage_exam_plans WHERE plan_id=? AND revision=?",
                String.class, planId, firstRevision));

        data(internal("/internal/v1/ai-triage/exam-tasks/sync", "sync-completed")
                .contentType(MediaType.APPLICATION_JSON)
                .content(syncCompletedBody()), 200);
        assertEquals("COMPLETED", taskStatus(CBC_TASK));
        assertEquals(COMPLETED_AT_MS, jdbc.queryForObject(
                "SELECT completed_at_ms FROM ai_triage_exam_tasks WHERE task_id=?", Long.class, CBC_TASK));

        JsonNode automaticallyContinued = data(patient(get("/v1/ai-triage/journey"), "journey-after-cbc"), 200);
        assertEquals("ACTIVE", automaticallyContinued.path("status").asText());
        assertEquals(CT_TASK, automaticallyContinued.path("current_task").path("task_id").asText());
        String continuedPlanId = automaticallyContinued.path("plan").path("plan_id").asText();
        int continuedRevision = automaticallyContinued.path("plan").path("revision").asInt();
        assertTrue(continuedRevision > firstRevision);

        data(internal("/internal/v1/ai-triage/exam-tasks/sync", "sync-stale-pending")
                .contentType(MediaType.APPLICATION_JSON)
                .content(syncBody("PENDING", null)), 200);
        assertEquals("COMPLETED", taskStatus(CBC_TASK));
        assertEquals(COMPLETED_AT_MS, jdbc.queryForObject(
                "SELECT completed_at_ms FROM ai_triage_exam_tasks WHERE task_id=?", Long.class, CBC_TASK));
        JsonNode afterRetry = data(patient(get("/v1/ai-triage/journey"), "journey-after-retry"), 200);
        assertEquals(continuedPlanId, afterRetry.path("plan").path("plan_id").asText());
        assertEquals(continuedRevision, afterRetry.path("plan").path("revision").asInt());

        data(internal(put("/internal/v1/ai-triage/exam-queues/" + CBC_TASK), "queue-completed")
                .contentType(MediaType.APPLICATION_JSON)
                .content(queueBody("COMPLETED", arrivedAt, arrivedAt + 1_000L, arrivedAt + 2_000L)), 200);
        data(internal(put("/internal/v1/ai-triage/exam-queues/" + CBC_TASK), "queue-stale-waiting")
                .contentType(MediaType.APPLICATION_JSON)
                .content(queueBody("WAITING", arrivedAt, null, null)), 200);
        assertEquals("COMPLETED", jdbc.queryForObject(
                "SELECT status FROM ai_triage_exam_queue_entries WHERE task_id=?", String.class, CBC_TASK));
        assertEquals(arrivedAt + 2_000L, jdbc.queryForObject(
                "SELECT service_ended_at_ms FROM ai_triage_exam_queue_entries WHERE task_id=?", Long.class, CBC_TASK));

        JsonNode continued = data(patient(post("/v1/ai-triage/journey/replan"), "continue-next")
                .contentType(MediaType.APPLICATION_JSON)
                .content("{}"), 200);
        assertEquals("ACTIVE", continued.path("status").asText());
        assertEquals("blood", continued.path("current_location").asText());
        assertEquals(CT_TASK, continued.path("current_task").path("task_id").asText());
        assertEquals("ct", continued.path("current_task").path("room_id").asText());
        assertTrue(continued.path("plan").path("revision").asInt() > firstRevision);
        List<String> remaining = new ArrayList<>();
        continued.path("plan").path("exam_sequence").forEach(item -> remaining.add(item.path("task_id").asText()));
        assertEquals(List.of(CT_TASK), remaining);
        assertEquals("PENDING", taskStatus(CT_TASK));

        MvcResult staleCompletion = http.perform(patient(post("/v1/ai-triage/journey/completions"), "stale-complete")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(stepBody(planId, firstRevision, CBC_TASK)))
                .andReturn();
        assertClientRejected(staleCompletion);
        assertEquals("PENDING", taskStatus(CT_TASK));

        data(internal("/internal/v1/ai-triage/exam-tasks/sync", "sync-ct-completed")
                .contentType(MediaType.APPLICATION_JSON)
                .content(syncOneCompletedBody(CT_TASK, "CT", "ENC_001")), 200);
        JsonNode completed = data(patient(get("/v1/ai-triage/journey"), "journey-completed"), 200);
        assertEquals("COMPLETED", completed.path("status").asText());
        assertEquals(0, jdbc.queryForObject(
                "SELECT COUNT(*) FROM ai_triage_exam_plans WHERE patient_id=? AND status='ACTIVE'",
                Integer.class, PATIENT));

        data(internal("/internal/v1/ai-triage/exam-tasks/sync", "sync-ct-retry")
                .contentType(MediaType.APPLICATION_JSON)
                .content(syncOneCompletedBody(CT_TASK, "CT", "ENC_001")), 200);
        assertEquals("COMPLETED", data(patient(get("/v1/ai-triage/journey"), "journey-after-complete-retry"), 200)
                .path("status").asText());
        assertEquals("PENDING", taskStatus("EXAM_DEMO_CT"));
        assertEquals("WAITING", jdbc.queryForObject(
                "SELECT status FROM ai_triage_exam_queue_entries WHERE task_id=?", String.class, "EXAM_DEMO_CT"));
    }

    @Test
    void formalCancellationRemovesAnArrivedQueueAndContinuesFromTheConfirmedRoom() throws Exception {
        data(internal("/internal/v1/ai-triage/exam-tasks/sync", "sync-before-cancel")
                .contentType(MediaType.APPLICATION_JSON)
                .content(syncBody("PENDING", null)), 200);
        JsonNode started = data(patient(post("/v1/ai-triage/journey/start"), "start-before-cancel")
                .contentType(MediaType.APPLICATION_JSON)
                .content("{\"current_location\":\"lobby\"}"), 200);
        String planId = started.path("plan").path("plan_id").asText();
        int revision = started.path("plan").path("revision").asInt();
        data(patient(post("/v1/ai-triage/journey/arrivals"), "arrive-before-cancel")
                .contentType(MediaType.APPLICATION_JSON)
                .content(stepBody(planId, revision, CBC_TASK)), 200);

        String otherQueue = "JQ_" + UUID.nameUUIDFromBytes(OTHER_PATIENT_TASK.getBytes(StandardCharsets.UTF_8))
                .toString().replace("-", "");
        jdbc.update("""
                INSERT INTO ai_triage_exam_queue_entries
                    (queue_entry_id,task_id,location_id,status,priority,joined_at_ms)
                VALUES (?,?,'blood','WAITING',0,?)
                """, otherQueue, OTHER_PATIENT_TASK, ORDERED_AT_MS + 3);

        data(internal("/internal/v1/ai-triage/exam-tasks/sync", "cancel-arrived")
                .contentType(MediaType.APPLICATION_JSON)
                .content(syncOneBody(CBC_TASK, "CBC", "ENC_001", "CANCELLED", null)), 200);
        assertEquals("CANCELLED", taskStatus(CBC_TASK));
        assertNull(jdbc.queryForObject(
                "SELECT completed_at_ms FROM ai_triage_exam_tasks WHERE task_id=?", Long.class, CBC_TASK));
        Long cancelledSyncedAt = jdbc.queryForObject(
                "SELECT synced_at_ms FROM ai_triage_exam_tasks WHERE task_id=?", Long.class, CBC_TASK);
        Long cancelledJoinedAt = jdbc.queryForObject(
                "SELECT joined_at_ms FROM ai_triage_exam_queue_entries WHERE task_id=?", Long.class, CBC_TASK);
        assertEquals("CANCELLED", jdbc.queryForObject(
                "SELECT status FROM ai_triage_exam_queue_entries WHERE task_id=?", String.class, CBC_TASK));
        assertEquals(Math.max(cancelledSyncedAt, cancelledJoinedAt), jdbc.queryForObject(
                "SELECT service_ended_at_ms FROM ai_triage_exam_queue_entries WHERE task_id=?",
                Long.class, CBC_TASK));
        assertEquals("PENDING", taskStatus(CT_TASK));
        assertEquals("WAITING", jdbc.queryForObject(
                "SELECT status FROM ai_triage_exam_queue_entries WHERE queue_entry_id=?",
                String.class, otherQueue));

        JsonNode continued = data(patient(get("/v1/ai-triage/journey"), "journey-after-cancel"), 200);
        assertEquals("ACTIVE", continued.path("status").asText());
        assertEquals("blood", continued.path("current_location").asText());
        assertEquals(CT_TASK, continued.path("current_task").path("task_id").asText());
        assertEquals(List.of(CT_TASK), continued.path("plan").path("exam_sequence").findValuesAsText("task_id"));

        Long endedAt = jdbc.queryForObject(
                "SELECT service_ended_at_ms FROM ai_triage_exam_queue_entries WHERE task_id=?",
                Long.class, CBC_TASK);
        data(internal(put("/internal/v1/ai-triage/exam-queues/" + CBC_TASK), "late-waiting")
                .contentType(MediaType.APPLICATION_JSON)
                .content(queueBody("WAITING", ORDERED_AT_MS + 4, null, null)), 200);
        data(internal("/internal/v1/ai-triage/exam-tasks/sync", "cancel-retry")
                .contentType(MediaType.APPLICATION_JSON)
                .content(syncOneBody(CBC_TASK, "CBC", "ENC_001", "CANCELLED", null)), 200);
        data(internal("/internal/v1/ai-triage/exam-tasks/sync", "stale-pending")
                .contentType(MediaType.APPLICATION_JSON)
                .content(syncOneBody(CBC_TASK, "CBC", "ENC_001", "PENDING", null)), 200);
        assertEquals("CANCELLED", taskStatus(CBC_TASK));
        assertEquals("CANCELLED", jdbc.queryForObject(
                "SELECT status FROM ai_triage_exam_queue_entries WHERE task_id=?", String.class, CBC_TASK));
        assertEquals(endedAt, jdbc.queryForObject(
                "SELECT service_ended_at_ms FROM ai_triage_exam_queue_entries WHERE task_id=?",
                Long.class, CBC_TASK));
        assertEquals("WAITING", jdbc.queryForObject(
                "SELECT status FROM ai_triage_exam_queue_entries WHERE queue_entry_id=?",
                String.class, otherQueue));

        data(internal("/internal/v1/ai-triage/exam-tasks/sync", "cancel-last")
                .contentType(MediaType.APPLICATION_JSON)
                .content(syncOneBody(CT_TASK, "CT", "ENC_001", "CANCELLED", null)), 200);
        assertEquals(0, jdbc.queryForObject(
                "SELECT COUNT(*) FROM ai_triage_exam_queue_entries WHERE task_id=?", Integer.class, CT_TASK));
        data(internal(put("/internal/v1/ai-triage/exam-queues/" + CT_TASK), "late-after-cancel")
                .contentType(MediaType.APPLICATION_JSON)
                .content(queueBody("WAITING", ORDERED_AT_MS + 5, null, null)), 200);
        assertEquals(0, jdbc.queryForObject(
                "SELECT COUNT(*) FROM ai_triage_exam_queue_entries WHERE task_id=?", Integer.class, CT_TASK));
        assertEquals("COMPLETED", data(patient(get("/v1/ai-triage/journey"), "journey-all-cancelled"), 200)
                .path("status").asText());
    }

    @Test
    void bothDemoSourcesParticipateOnlyInAnExplicitDemoWithoutFormalBusiness() {
        jdbc.update("""
                INSERT INTO ai_triage_exam_item_locations
                    (source_system,exam_item_id,location_id,estimated_service_s,enabled)
                VALUES ('demo','ITEM_BLOOD','blood',60,TRUE)
                """);
        jdbc.update("""
                INSERT INTO ai_triage_exam_item_locations
                    (source_system,exam_item_id,location_id,estimated_service_s,enabled)
                VALUES ('triage-demo','CT_DEMO','ct',120,TRUE)
                """);
        insertTask("DEMO_BLOOD", PATIENT, "demo", "ITEM_BLOOD", "DEMO_BLOOD", ORDERED_AT_MS);
        insertTask("TRIAGE_CT", PATIENT, "triage-demo", "CT_DEMO", "TRIAGE_CT", ORDERED_AT_MS + 1);

        assertEquals("EMPTY", defaultJourney.read(PATIENT).status());
        assertTrue(defaultJourney.read(PATIENT).tasks().isEmpty());

        var demoJourney = new ExamJourneyService(jdbc,
                new ExamSchedulingService(repository, jdbc, 8, 250_000, true),
                transactionManager, true);
        var started = demoJourney.start(PATIENT, "lobby");
        assertEquals("ACTIVE", started.status());
        assertEquals(List.of("DEMO_BLOOD", "TRIAGE_CT"),
                started.plan().exam_sequence().stream().map(item -> item.task_id()).toList());
        assertTrue(demoJourney.canRestart(PATIENT));

        insertTask("FORMAL_CBC", PATIENT, "outpatient", "CBC", "FORMAL_CBC", ORDERED_AT_MS + 2);
        var formalOnly = demoJourney.read(PATIENT);
        assertEquals("EMPTY", formalOnly.status());
        assertEquals(List.of("FORMAL_CBC"), formalOnly.tasks().stream().map(task -> task.get("task_id")).toList());
        assertFalse(demoJourney.canRestart(PATIENT));
    }

    @Test
    void journeyTasksAreScopedToTheRequestedAppointmentInsteadOfPatientHistory() {
        insertPriorEncounterHistory();
        insertLinkedTask("EXAM_GLUCOSE_NEW", "APPT_NEW", "ENC_NEW", "GLUCOSE", ORDERED_AT_MS + 1);
        insertLinkedTask("EXAM_URINE_NEW", "APPT_NEW", "ENC_NEW", "URINE", ORDERED_AT_MS + 2);

        var journey = defaultJourney.readForAppointment(PATIENT, "APPT_NEW");

        assertEquals(List.of("EXAM_GLUCOSE_NEW", "EXAM_URINE_NEW"),
                journey.tasks().stream().map(task -> task.get("task_id")).toList());
        assertTrue(journey.tasks().stream().allMatch(task -> "APPT_NEW".equals(task.get("source_registration_id"))));
        assertTrue(journey.tasks().stream().noneMatch(task -> "EXAM_OLD_ENCOUNTER".equals(task.get("task_id"))));
    }

    @Test
    void newAppointmentWithoutExamTasksDoesNotShowPreviousAppointmentTasks() throws Exception {
        insertPriorEncounterHistory();

        var journey = defaultJourney.readForAppointment(PATIENT, "APPT_NEW");

        assertEquals("EMPTY", journey.status());
        assertTrue(journey.tasks().isEmpty());
        assertNull(journey.plan());
        assertNull(journey.current_task());
        assertNull(journey.queue());
        var view = data(patient(get("/v1/ai-triage/journey/view")
                .param("appointment_id", "APPT_NEW"), "empty-new-appointment"), 200);
        assertEquals("EMPTY", view.path("status").asText());
        assertTrue(view.path("tasks").isEmpty());
        assertTrue(view.path("current_task").isNull());
        var withoutContext = data(patient(get("/v1/ai-triage/journey/view"), "no-appointment-context"), 200);
        assertTrue(withoutContext.path("tasks").isEmpty());
    }

    @Test
    void requestedAppointmentExcludesCancelledTasksAndOtherPatientTasks() {
        insertPriorEncounterHistory();
        insertLinkedTask("EXAM_VALID", "APPT_NEW", "ENC_NEW", "CBC", ORDERED_AT_MS);
        insertLinkedTask("EXAM_CANCELLED", "APPT_NEW", "ENC_NEW", "URINE", ORDERED_AT_MS + 1);
        jdbc.update("UPDATE ai_triage_exam_tasks SET status='CANCELLED' WHERE task_id='EXAM_CANCELLED'");
        assertEquals(List.of("EXAM_VALID"), defaultJourney.readForAppointment(PATIENT, "APPT_NEW")
                .tasks().stream().map(task -> task.get("task_id")).toList());
        assertTrue(defaultJourney.readForAppointment("OTHER_PATIENT", "APPT_NEW").tasks().isEmpty());
        assertTrue(defaultJourney.readForAppointment(PATIENT, null).tasks().isEmpty());
    }

    private void insertPriorEncounterHistory() {
        jdbc.update("""
                INSERT INTO ai_triage_exam_tasks
                    (task_id,patient_id,source_system,source_patient_id,source_order_id,
                     source_order_item_id,source_registration_id,exam_item_id,status,
                     ordered_at_ms,completed_at_ms,synced_at_ms)
                VALUES ('EXAM_OLD_ENCOUNTER',?,'outpatient',?,'ENC_OLD','EXAM_OLD_ENCOUNTER',
                        'APPT_OLD','CBC','COMPLETED',?,?,?)
                """, PATIENT, PATIENT, ORDERED_AT_MS - 86_400_000L,
                ORDERED_AT_MS - 86_340_000L, ORDERED_AT_MS - 86_340_000L);
    }

    private void insertLegacyDemoTaskAndQueue() {
        jdbc.update("""
                INSERT INTO ai_triage_exam_tasks
                    (task_id,patient_id,source_system,source_patient_id,source_order_item_id,
                     exam_item_id,status,ordered_at_ms,synced_at_ms)
                VALUES ('EXAM_DEMO_CT',?,'triage-demo',?,'ORDER_ITEM_DEMO_CT','CT_DEMO',
                        'PENDING',?,?)
                """, PATIENT, PATIENT, ORDERED_AT_MS - 86_400_000L, ORDERED_AT_MS - 86_400_000L);
        jdbc.update("""
                INSERT INTO ai_triage_exam_queue_entries
                    (queue_entry_id,task_id,location_id,status,priority,joined_at_ms)
                VALUES ('DEMO_QUEUE_ENTRY','EXAM_DEMO_CT','blood','WAITING',0,?)
                """, ORDERED_AT_MS - 86_300_000L);
    }

    private void insertTask(String taskId, String patientId, String sourceSystem,
                            String examItemId, String orderItemId, long orderedAt) {
        jdbc.update("""
                INSERT INTO ai_triage_exam_tasks
                    (task_id,patient_id,source_system,source_patient_id,source_order_item_id,
                     exam_item_id,status,ordered_at_ms,synced_at_ms)
                VALUES (?,?,?,?,?,?,'PENDING',?,?)
                """, taskId, patientId, sourceSystem, patientId, orderItemId,
                examItemId, orderedAt, orderedAt);
    }

    private void insertLinkedTask(String taskId, String appointmentId, String encounterId,
                                  String examItemId, long orderedAt) {
        jdbc.update("""
                INSERT INTO ai_triage_exam_tasks
                    (task_id,patient_id,source_system,source_patient_id,source_order_id,
                     source_order_item_id,source_registration_id,exam_item_id,status,
                     ordered_at_ms,synced_at_ms)
                VALUES (?,?,'outpatient',?,?,?,?,?,'PENDING',?,?)
                """, taskId, PATIENT, PATIENT, encounterId, taskId, appointmentId,
                examItemId, orderedAt, orderedAt);
    }

    private void seedNavigationAndExamMapping() {
        jdbc.update("INSERT INTO ai_triage_navigation_nodes(node_id,floor,x,y,z,node_type) VALUES (?,?,?,?,?,?)",
                "LOBBY_NODE", 1, 0.0, 0.0, 0.0, "LOBBY");
        jdbc.update("INSERT INTO ai_triage_navigation_nodes(node_id,floor,x,y,z,node_type) VALUES (?,?,?,?,?,?)",
                "BLOOD_NODE", 1, 5.0, 0.0, 0.0, "ROOM_ENTRANCE");
        jdbc.update("INSERT INTO ai_triage_navigation_nodes(node_id,floor,x,y,z,node_type) VALUES (?,?,?,?,?,?)",
                "CT_NODE", 2, 10.0, 0.0, 0.0, "ROOM_ENTRANCE");
        insertLocation("lobby", "门诊大厅", "LOBBY_NODE");
        insertLocation("blood", "采血处", "BLOOD_NODE");
        insertLocation("ct", "CT检查室", "CT_NODE");

        insertCost("lobby", "blood", 10);
        insertCost("lobby", "ct", 100);
        insertCost("blood", "ct", 10);
        insertCost("ct", "blood", 100);

        insertRoom("blood");
        insertRoom("ct");
        jdbc.update("""
                INSERT INTO ai_triage_exam_item_locations
                    (source_system,exam_item_id,location_id,estimated_service_s,enabled)
                VALUES ('outpatient','CBC','blood',60,TRUE)
                """);
        jdbc.update("""
                INSERT INTO ai_triage_exam_item_locations
                    (source_system,exam_item_id,location_id,estimated_service_s,enabled)
                VALUES ('outpatient','CT','ct',120,TRUE)
                """);
    }

    private void insertLocation(String id, String name, String node) {
        jdbc.update("""
                INSERT INTO ai_triage_navigation_locations
                    (location_id,name,department,zone_code,location_type,position_type,node_id)
                VALUES (?,?,'检验科','CENTER','EXAM','INDOOR',?)
                """, id, name, node);
    }

    private void insertCost(String from, String to, double seconds) {
        jdbc.update("""
                INSERT INTO ai_triage_navigation_costs
                    (from_location_id,to_location_id,distance_m,estimated_time_s,calculation_version,updated_at_ms)
                VALUES (?,?,?,?, 'acceptance-v1', ?)
                """, from, to, seconds, seconds, ORDERED_AT_MS);
    }

    private void insertRoom(String location) {
        jdbc.update("""
                INSERT INTO ai_triage_exam_room_configs
                    (location_id,operating_status,active_service_count,updated_at_ms)
                VALUES (?,'OPEN',1,?)
                """, location, ORDERED_AT_MS);
    }

    private String syncBody(String status, Long completedAt) {
        String completed = completedAt == null ? "null" : Long.toString(completedAt);
        return """
                {"source_system":"outpatient","tasks":[
                  {"task_id":"%s","patient_id":"%s","source_patient_id":"%s",
                   "source_order_id":"ENC_001","source_order_item_id":"%s",
                   "source_registration_id":"APPT_001","exam_item_id":"CBC",
                   "status":"%s","ordered_at_ms":%d,"completed_at_ms":%s},
                  {"task_id":"%s","patient_id":"%s","source_patient_id":"%s",
                   "source_order_id":"ENC_001","source_order_item_id":"%s",
                   "source_registration_id":"APPT_001","exam_item_id":"CT",
                   "status":"%s","ordered_at_ms":%d,"completed_at_ms":%s},
                  {"task_id":"%s","patient_id":"P20002","source_patient_id":"P20002",
                   "source_order_id":"ENC_002","source_order_item_id":"%s",
                   "source_registration_id":"APPT_002","exam_item_id":"CBC",
                   "status":"%s","ordered_at_ms":%d,"completed_at_ms":%s}
                ]}
                """.formatted(
                CBC_TASK, PATIENT, PATIENT, CBC_TASK, status, ORDERED_AT_MS, completed,
                CT_TASK, PATIENT, PATIENT, CT_TASK, status, ORDERED_AT_MS + 1, completed,
                OTHER_PATIENT_TASK, OTHER_PATIENT_TASK, status, ORDERED_AT_MS + 2, completed);
    }

    private String syncCompletedBody() {
        return """
                {"source_system":"outpatient","tasks":[
                  {"task_id":"%s","patient_id":"%s","source_patient_id":"%s",
                   "source_order_id":"ENC_001","source_order_item_id":"%s",
                   "source_registration_id":"APPT_001","exam_item_id":"CBC",
                   "status":"COMPLETED","ordered_at_ms":%d,"completed_at_ms":%d}
                ]}
                """.formatted(CBC_TASK, PATIENT, PATIENT, CBC_TASK, ORDERED_AT_MS, COMPLETED_AT_MS);
    }

    private String syncOneCompletedBody(String taskId, String examItemId, String encounterId) {
        return syncOneBody(taskId, examItemId, encounterId, "COMPLETED", COMPLETED_AT_MS + 1_000L);
    }

    private String syncOneBody(String taskId, String examItemId, String encounterId,
                               String status, Long completedAt) {
        return """
                {"source_system":"outpatient","tasks":[
                  {"task_id":"%s","patient_id":"%s","source_patient_id":"%s",
                   "source_order_id":"%s","source_order_item_id":"%s",
                   "source_registration_id":"APPT_001","exam_item_id":"%s",
                   "status":"%s","ordered_at_ms":%d,"completed_at_ms":%s}
                ]}
                """.formatted(taskId, PATIENT, PATIENT, encounterId, taskId, examItemId, status,
                ORDERED_AT_MS + 1, completedAt == null ? "null" : completedAt);
    }

    private static String stepBody(String planId, int revision, String taskId) {
        return "{\"plan_id\":\"%s\",\"revision\":%d,\"task_id\":\"%s\"}"
                .formatted(planId, revision, taskId);
    }

    private static String queueBody(String status, Long joinedAt, Long startedAt, Long endedAt) {
        return """
                {"queue_entry_id":"%s","location_id":"blood","status":"%s","priority":0,
                 "joined_at_ms":%d,"service_started_at_ms":%s,"service_ended_at_ms":%s}
                """.formatted(
                "JQ_" + UUID.nameUUIDFromBytes(CBC_TASK.getBytes(StandardCharsets.UTF_8)).toString().replace("-", ""),
                status, joinedAt, startedAt == null ? "null" : startedAt,
                endedAt == null ? "null" : endedAt);
    }

    private MockHttpServletRequestBuilder patient(MockHttpServletRequestBuilder request, String requestId) {
        return request.headers(headers(PATIENT, requestId));
    }

    private MockHttpServletRequestBuilder internal(String path, String requestId) {
        return post(path).header("X-Internal-Token", INTERNAL_TOKEN).header("X-Request-ID", requestId);
    }

    private MockHttpServletRequestBuilder internal(MockHttpServletRequestBuilder request, String requestId) {
        return request.header("X-Internal-Token", INTERNAL_TOKEN).header("X-Request-ID", requestId);
    }

    private static HttpHeaders headers(String patientId, String requestId) {
        HttpHeaders headers = new HttpHeaders();
        headers.set("X-Patient-Id", patientId);
        headers.set("X-Internal-Token", INTERNAL_TOKEN);
        headers.set("X-Request-ID", requestId);
        return headers;
    }

    private JsonNode data(MockHttpServletRequestBuilder request, int expectedStatus) throws Exception {
        MvcResult result = http.perform(request).andReturn();
        assertEquals(expectedStatus, result.getResponse().getStatus(), result.getResponse().getContentAsString());
        JsonNode envelope = json.readTree(result.getResponse().getContentAsString(StandardCharsets.UTF_8));
        assertEquals(0, envelope.path("code").asInt(), envelope.toString());
        return envelope.path("data");
    }

    private static void assertClientRejected(MvcResult result) throws Exception {
        int status = result.getResponse().getStatus();
        assertTrue(status >= 400 && status < 500,
                "expected client rejection, got " + status + ": "
                        + result.getResponse().getContentAsString(StandardCharsets.UTF_8));
    }

    private String taskStatus(String taskId) {
        return jdbc.queryForObject("SELECT status FROM ai_triage_exam_tasks WHERE task_id=?", String.class, taskId);
    }

    @TestConfiguration(proxyBeanMethods = false)
    static class H2SqlCompatibility {
        @Bean(name = "jdbcTemplate")
        @Primary
        JdbcTemplate h2JdbcTemplate(DataSource dataSource) {
            return new H2CompatibleJdbcTemplate(dataSource);
        }
    }

    /** H2 implements MySQL ON DUPLICATE KEY UPDATE but not MySQL's IF() function. */
    static final class H2CompatibleJdbcTemplate extends JdbcTemplate {
        H2CompatibleJdbcTemplate(DataSource dataSource) {
            super(dataSource);
        }

        @Override
        public int update(String sql, Object... args) {
            return super.update(translate(sql), args);
        }

        @Override
        public <T> List<T> query(String sql, RowMapper<T> rowMapper, Object... args) {
            return super.query(translate(sql), rowMapper, args);
        }

        private static String translate(String sql) {
            return MYSQL_IF.matcher(sql).replaceAll("CASEWHEN(");
        }
    }
}
