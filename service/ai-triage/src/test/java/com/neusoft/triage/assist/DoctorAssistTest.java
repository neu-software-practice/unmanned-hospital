package com.neusoft.triage.assist;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.ArgumentMatchers.anyList;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.verifyNoInteractions;
import static org.mockito.Mockito.when;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import com.neusoft.triage.ApiException;
import com.neusoft.triage.agent.TriageChatModel;
import java.util.List;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.ai.chat.messages.Message;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.embedded.EmbeddedDatabaseBuilder;
import org.springframework.jdbc.datasource.embedded.EmbeddedDatabaseType;
import org.springframework.transaction.support.TransactionSynchronizationManager;

class DoctorAssistTest {
    private static final String RESPONSE = """
            {"draft":{"chief_complaint":"主诉示例","present_illness":"","past_history":"",
                "physical_examination":"模型虚构查体","diagnosis":"","treatment":"","sign":true},
             "questions":["症状持续时间？"],"differential":[],"exams":[],"medication_risks":[],
             "prescription":{"items":[1]},"signed_at_ms":123}
            """;
    private final ObjectMapper json = new ObjectMapper();
    private final TriageChatModel model = mock(TriageChatModel.class);
    private final ObjectNode input = json.createObjectNode().put("version", 1).put("chief_complaint", "主诉示例");
    private JdbcClient jdbc;
    private DoctorAssistService service;

    @BeforeEach
    void setup() {
        jdbc = JdbcClient.create(new EmbeddedDatabaseBuilder().generateUniqueName(true).setType(EmbeddedDatabaseType.H2).build());
        jdbc.sql("CREATE TABLE ai_triage_encounters AS SELECT 'ENC_1' encounter_id,'DOC_1' doctor_id,'A1' appointment_id,1 version").update();
        jdbc.sql("CREATE TABLE ai_triage_appointments AS SELECT 'A1' appointment_id,'P01' patient_id").update();
        jdbc.sql("CREATE TABLE ai_triage_appointment_visits AS SELECT 'A1' appointment_id,'IN_PROGRESS' status").update();
        jdbc.sql("CREATE TABLE ai_triage_patient_contact_profiles AS SELECT 'P01' patient_id,'姓名甲' display_name,'13800000000' phone").update();
        service = new DoctorAssistService(jdbc, json, model);
    }

    @Test
    void filtersIdentityAndUntrustedOutput() {
        input.put("present_illness", "姓名甲 P01 13800000000 13911112222");
        input.put("appointment_id", "APPT_FORGED");
        input.putArray("medicines").addObject().put("drug_name", "演示药品").put("notes", "UNTRUSTED");
        when(model.assistDoctor(anyList())).thenAnswer(invocation -> {
            assertThat(TransactionSynchronizationManager.isActualTransactionActive()).isFalse();
            List<Message> messages = invocation.getArgument(0);
            assertThat(messages.get(1).getText()).contains("主诉示例", "演示药品")
                    .doesNotContain("姓名甲", "P01", "13800000000", "13911112222", "DOC_1", "ENC_1", "APPT_FORGED", "UNTRUSTED");
            return "```json\n" + RESPONSE + "```";
        });
        var result = service.assist("DOC_1", "ENC_1", input);
        assertThat(result.path("questions").get(0).asText()).isEqualTo("症状持续时间？");
        assertThat(result.toString()).doesNotContain("sign", "prescription", "模型虚构查体");
        assertThat(jdbc.sql("SELECT version FROM ai_triage_encounters").query(Integer.class).single()).isEqualTo(1);
    }

    @Test
    void redactsOnlineContextEvenWhenThereIsNoContactProfile() {
        when(model.assistDoctor(anyList())).thenAnswer(invocation -> {
            List<Message> messages = invocation.getArgument(0);
            assertThat(messages.get(1).getText()).contains("虚构主诉").doesNotContain("P99", "13800001111");
            return RESPONSE;
        });
        var online = json.createObjectNode().put("chief_complaint", "P99 虚构主诉 13800001111");
        assertThat(service.online("P99", online).path("questions").size()).isEqualTo(1);
    }

    @Test
    void checksDoctorStatusAndVersionBeforeAnyModelCall() {
        assertThatThrownBy(() -> service.assist("DOC_OTHER", "ENC_1", input))
                .isInstanceOfSatisfying(ApiException.class, e -> assertThat(e.code()).isEqualTo(40401));
        assertThatThrownBy(() -> service.assist("DOC_1", "ENC_1", input.deepCopy().put("version", 2)))
                .isInstanceOfSatisfying(ApiException.class, e -> assertThat(e.code()).isEqualTo(40901));
        assertThatThrownBy(() -> service.assist("DOC_1", "ENC_1", input.deepCopy().put("chief_complaint", "")))
                .isInstanceOfSatisfying(ApiException.class, e -> assertThat(e.code()).isEqualTo(40001));
        jdbc.sql("UPDATE ai_triage_appointment_visits SET status='COMPLETED'").update();
        assertThatThrownBy(() -> service.assist("DOC_1", "ENC_1", input))
                .isInstanceOfSatisfying(ApiException.class, e -> assertThat(e.code()).isEqualTo(40901));
        verifyNoInteractions(model);
    }

    @Test
    void discardsStaleOutputAndMalformedContent() {
        when(model.assistDoctor(anyList())).thenReturn("not valid json").thenAnswer(invocation -> {
            jdbc.sql("UPDATE ai_triage_encounters SET version=2").update();
            return RESPONSE;
        });
        assertThatThrownBy(() -> service.assist("DOC_1", "ENC_1", input))
                .isInstanceOfSatisfying(ApiException.class, e -> assertThat(e.code()).isEqualTo(50301));
        assertThatThrownBy(() -> service.assist("DOC_1", "ENC_1", input))
                .isInstanceOfSatisfying(ApiException.class, e -> assertThat(e.code()).isEqualTo(40901));
    }
}
