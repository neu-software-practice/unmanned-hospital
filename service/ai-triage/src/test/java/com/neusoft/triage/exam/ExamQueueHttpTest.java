package com.neusoft.triage.exam;

import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.Objects;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.AutoConfigureMockMvc;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.core.io.ClassPathResource;
import org.springframework.http.HttpHeaders;
import org.springframework.http.MediaType;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;
import org.springframework.test.web.servlet.MockMvc;
import javax.sql.DataSource;

@SpringBootTest(properties = {
        "spring.datasource.url=jdbc:h2:mem:exam-queue;MODE=MySQL;DB_CLOSE_DELAY=-1",
        "spring.datasource.username=sa", "spring.datasource.password=",
        "spring.sql.init.mode=never", "triage.internal-token=exam-queue-fixture"
})
@AutoConfigureMockMvc
class ExamQueueHttpTest {
    private static final String PATH = "/v1/ai-triage/exam-queue";
    private static final String JOIN = PATH + "/TASK_CT/join";

    @Autowired private MockMvc http;
    @Autowired private DataSource dataSource;
    @Autowired private JdbcClient jdbc;

    @BeforeEach
    void prepareDatabase() throws IOException {
        for (String file : new String[]{"navigation-schema.sql", "exam-scheduling-schema.sql"}) {
            String script = new ClassPathResource(file).getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4", "")
                    .replace("enabled IN (0,1)", "enabled IN (FALSE, TRUE)")
                    .replace(" STORED", "");
            new ResourceDatabasePopulator(new ByteArrayResource(script.getBytes(StandardCharsets.UTF_8)))
                    .execute(dataSource);
        }
        for (String table : new String[]{"exam_queue_entries", "exam_item_locations", "exam_room_configs",
                "exam_tasks", "navigation_locations", "navigation_nodes"}) {
            jdbc.sql("DELETE FROM ai_triage_" + table).update();
        }
        jdbc.sql("""
                INSERT INTO ai_triage_navigation_nodes (node_id, floor, x, y, z, node_type)
                VALUES ('CT_NODE', 2, 1, 6, 2, 'ROOM_ENTRANCE')
                """).update();
        jdbc.sql("""
                INSERT INTO ai_triage_navigation_locations
                    (location_id, name, zone_code, location_type, position_type, node_id)
                VALUES ('ct', 'CT室', 'WEST', 'EXAM', 'INDOOR', 'CT_NODE')
                """).update();
        jdbc.sql("""
                INSERT INTO ai_triage_exam_room_configs
                    (location_id, operating_status, active_service_count, updated_at_ms)
                VALUES ('ct', 'OPEN', 1, 100)
                """).update();
        jdbc.sql("""
                INSERT INTO ai_triage_exam_item_locations (source_system, exam_item_id, location_id, estimated_service_s)
                VALUES ('test', 'CT', 'ct', 600)
                """).update();
        jdbc.sql("""
                INSERT INTO ai_triage_exam_tasks
                    (task_id, patient_id, source_system, source_patient_id, source_order_item_id,
                     exam_item_id, ordered_at_ms, synced_at_ms)
                VALUES ('TASK_CT', 'P1', 'test', 'P1', 'ORDER1', 'CT', 100, 100)
                """).update();
    }

    @Test
    void joinsOnceAndReturnsTheNavigableRoom() throws Exception {
        http.perform(get(PATH).headers(gateway("P1")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.items[0].task_id").value("TASK_CT"))
                .andExpect(jsonPath("$.data.items[0].queue").doesNotExist());

        http.perform(post(JOIN).headers(gateway("P1")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.queue.location_id").value("ct"))
                .andExpect(jsonPath("$.data.queue.location_name").value("CT室"))
                .andExpect(jsonPath("$.data.queue.status").value("WAITING"));
        String entry = Objects.requireNonNull(jdbc.sql("SELECT queue_entry_id FROM ai_triage_exam_queue_entries")
                .query(String.class).single());

        http.perform(post(JOIN).headers(gateway("P1")).contentType(MediaType.APPLICATION_JSON)
                        .content("{\"location_id\":\"ct\"}"))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.queue.queue_entry_id").value(entry));
        http.perform(get(PATH).headers(gateway("P1")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.items[0].queue.queue_entry_id").value(entry));
    }

    @Test
    void protectsTaskOwnershipAndRejectsClosedOrMismatchedRooms() throws Exception {
        http.perform(get(PATH).header("X-Patient-ID", "P1"))
                .andExpect(status().isUnauthorized());
        http.perform(get(PATH).headers(gateway("P2")))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.items").isEmpty());
        http.perform(post(JOIN).headers(gateway("P2")))
                .andExpect(status().isNotFound());
        http.perform(post(JOIN).headers(gateway("P1")).contentType(MediaType.APPLICATION_JSON)
                        .content("{\"location_id\":\"not-mapped\"}"))
                .andExpect(status().isConflict());

        jdbc.sql("UPDATE ai_triage_exam_room_configs SET operating_status = 'CLOSED'").update();
        http.perform(post(JOIN).headers(gateway("P1")))
                .andExpect(status().isConflict());
    }

    @Test
    void adminSeesOnlyFormalWaitingCounts() throws Exception {
        String path = "/v1/admin/exam-rooms";
        http.perform(get(path).headers(gateway("P1"))).andExpect(status().is4xxClientError());
        var headers = gateway("P1");
        headers.remove("X-Patient-ID");
        headers.set("X-Schedule-Admin-ID", "scheduler");
        http.perform(post(JOIN).headers(gateway("P1"))).andExpect(status().isOk());
        http.perform(get(path).headers(headers)).andExpect(status().isOk())
                .andExpect(jsonPath("$.data[0].id").value("ct"))
                .andExpect(jsonPath("$.data[0].waiting_count").value(1))
                .andExpect(jsonPath("$.data[0].patient_id").doesNotExist());
        jdbc.sql("UPDATE ai_triage_exam_tasks SET source_system = 'demo'").update();
        http.perform(get(path).headers(headers)).andExpect(jsonPath("$.data[0].waiting_count").value(0));
    }

    private static HttpHeaders gateway(String patient) {
        var headers = new HttpHeaders();
        headers.set("X-Triage-Token", "exam-queue-fixture");
        headers.set("X-Request-ID", "exam-queue-test");
        headers.set("X-Patient-ID", patient);
        return headers;
    }
}
