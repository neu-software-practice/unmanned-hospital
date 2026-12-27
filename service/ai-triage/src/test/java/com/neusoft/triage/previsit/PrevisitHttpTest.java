package com.neusoft.triage.previsit;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.anyList;
import static org.mockito.Mockito.verifyNoInteractions;
import static org.mockito.Mockito.when;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.put;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import com.neusoft.triage.agent.TriageChatModel;
import com.neusoft.triage.booking.BookingService;
import com.neusoft.triage.booking.BookingTestClockConfiguration;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.List;
import java.util.UUID;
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
import org.springframework.test.context.bean.override.mockito.MockitoBean;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.request.MockHttpServletRequestBuilder;
import org.springframework.transaction.support.TransactionSynchronizationManager;

@SpringBootTest(properties = {
        "spring.datasource.url=jdbc:h2:mem:previsit;MODE=MySQL",
        "spring.datasource.username=sa", "spring.datasource.password=",
        "spring.sql.init.mode=never", "triage.internal-token=fixture"
})
@AutoConfigureMockMvc
@Import(BookingTestClockConfiguration.class)
class PrevisitHttpTest {
    @Autowired private MockMvc http;
    @Autowired private BookingService booking;
    @Autowired private JdbcClient jdbc;
    @MockitoBean private TriageChatModel model;

    private final String doctor = "DOC_" + UUID.randomUUID();
    private String id;
    private String path;

    @BeforeAll
    static void setup(@Autowired DataSource db) throws IOException {
        for (String file : List.of("schema.sql", "previsit-schema.sql")) {
            String sql = new ClassPathResource(file).getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" DEFAULT CHARACTER SET utf8mb4", "");
            new ResourceDatabasePopulator(new ByteArrayResource(sql.getBytes(StandardCharsets.UTF_8))).execute(db);
        }
    }

    @BeforeEach
    void book() {
        String slot = "SLOT_" + UUID.randomUUID();
        jdbc.sql("""
                INSERT INTO ai_triage_slots
                    (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
                VALUES (?, ?, '医生甲', '全科', ?, 'AM', 2, TRUE)
                """).params(slot, doctor, LocalDate.now(ZoneId.of("Asia/Shanghai"))).update();
        id = booking.bookFromTriage("P1", slot, UUID.randomUUID().toString(), "原始导诊").appointmentId();
        path = "/v1/ai-triage/appointments/" + id + "/previsit";
    }

    @Test
    void onlyConfirmedNotesAreSharedAndCheckInIsRequired() throws Exception {
        String draft = "{\"symptoms\":\"测试症状\"}";
        request(post(path + "/suggest"), "P1", draft, 40901);
        request(post(path + "/suggest"), "P2", draft, 40401);
        booking.checkIn("P1", id);
        request(post(path + "/suggest"), "P1", "{\"symptoms\":\"呼吸困难\"}", 40001);
        verifyNoInteractions(model);
        when(model.assistDoctor(anyList())).thenAnswer(invocation -> {
            assertThat(TransactionSynchronizationManager.isActualTransactionActive()).isFalse();
            return "{\"summary\":\"模型摘要\",\"questions\":[\"何时开始？\"]}";
        });
        request(post(path + "/suggest"), "P1", draft, 0).andExpect(jsonPath("$.data.ai_generated").value(true))
                .andExpect(jsonPath("$.data.questions[0]").value("何时开始？"));
        request(get(path), "P1", "", 0).andExpect(jsonPath("$.data.version").value(0));
        var content = "{\"summary\":\"患者修订\",\"version\":0}";
        request(put(path), "P2", content, 40401);
        request(put(path), "P1", content, 0).andExpect(jsonPath("$.data.version").value(1));
        request(put(path), "P1", content, 0).andExpect(jsonPath("$.data.version").value(1));
        request(put(path), "P1", "{\"summary\":\"冲突\",\"version\":0}", 40901);
        var encounter = booking.updateVisit(doctor, id, "IN_PROGRESS").encounterId();
        request(put(path), "P1", "{\"summary\":\"迟交\",\"version\":1}", 40901);
        String view = "/v1/ai-triage/doctor/encounters/" + encounter + "/previsit";
        request(get(view), "DOC_OTHER", "", 40401);
        request(get(view), doctor, "", 0).andExpect(jsonPath("$.data.summary").value("患者修订"));
        assertThat(jdbc.sql("SELECT triage_summary FROM ai_triage_appointment_summaries WHERE appointment_id = ?")
                .param(id).query(String.class).single()).isEqualTo("原始导诊");
        jdbc.sql("UPDATE ai_triage_encounters SET signed_at_ms=1 WHERE encounter_id=?").param(encounter).update();
        request(get(view), doctor, "", 40401);
    }

    @Test
    void invalidModelOutputLeavesPatientEditableSourceAndNoStoredDraft() throws Exception {
        booking.checkIn("P1", id);
        when(model.assistDoctor(anyList())).thenReturn("invalid");
        request(post(path + "/suggest"), "P1", "{\"symptoms\":\"自述\",\"duration\":\"两天\"}", 0)
                .andExpect(jsonPath("$.data.ai_generated").value(false))
                .andExpect(jsonPath("$.data.summary").value("主要症状：自述\n持续时间：两天"));
        request(get(path), "P1", "", 0).andExpect(jsonPath("$.data.summary").value(""));
    }

    private org.springframework.test.web.servlet.ResultActions request(MockHttpServletRequestBuilder builder,
            String actor, String body, int code) throws Exception {
        return http.perform(builder.header("X-Triage-Token", "fixture").header("X-Request-ID", "req")
                .header(actor.startsWith("DOC") ? "X-Doctor-ID" : "X-Patient-ID", actor)
                .contentType("application/json").content(body)).andExpect(status().is(code == 0 ? 200 : code / 100))
                .andExpect(jsonPath("$.code").value(code));
    }
}
