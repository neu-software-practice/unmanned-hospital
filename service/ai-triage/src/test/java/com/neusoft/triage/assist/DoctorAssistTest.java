package com.neusoft.triage.assist;

import static org.assertj.core.api.Assertions.assertThat;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.asyncDispatch;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.request;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.content;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.ArgumentMatchers.anyList;
import static org.mockito.ArgumentMatchers.anyInt;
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

    private NoteCompletionController completionController() {
        jdbc.sql("CREATE TABLE ai_triage_appointment_summaries AS SELECT 'A1' appointment_id,'姓名甲 干咳3天' triage_summary").update();
        jdbc.sql("""
                CREATE TABLE ai_triage_exam_orders AS
                SELECT 'ENC_1' encounter_id,'E1' exam_id,'检查' name,'本次结果' summary,'REVIEWED' status,1 reviewed_at_ms
                UNION ALL SELECT 'ENC_1','E2','检查','未核对','PUBLISHED',2
                UNION ALL SELECT 'ENC_2','E3','检查','其他患者','REVIEWED',3
                """).update();
        return new NoteCompletionController(service, jdbc, json, model);
    }

    @Test
    void blankNoteStreamsOnlyGroundedFieldsFromThisEncounter() throws Exception {
        var controller = completionController();
        input.putObject("fields").put("unknown", "不发送");
        input.putArray("allergies").add("示例过敏原");
        when(model.streamNote(anyList(), anyInt())).thenAnswer(call -> {
            List<Message> messages = call.getArgument(0);
            assertThat(messages.get(1).getText()).contains("干咳3天", "本次结果")
                    .doesNotContain("姓名甲", "未核对", "其他患者", "不发送");
            return java.util.stream.Stream.of("""
                    {"field":"diagnosis","source":"triage","quote":"干咳","text":"虚构诊断"}
                    {"field":"chief_complaint","source":"triage","quote":"干咳","text":"干咳30天"}
                    {"field":"present_illness","source":"report_0","quote":"伪造","text":"无依据"}
                    """, "{\"field\":\"chief_complaint\",", """
                    "source":"triage","quote":"干咳3天","text":"干咳3天"}
                    {"field":"present_illness","source":"report_0","quote":"本次结果","text":"检查：本次结果"}
                    """);
        });
        var http = org.springframework.test.web.servlet.setup.MockMvcBuilders.standaloneSetup(controller).build();
        var pending = http.perform(post("/v1/ai-triage/doctor/encounters/ENC_1/completions")
                        .header("X-Doctor-ID", "DOC_1").contentType("application/json").content(input.toString()))
                .andExpect(request().asyncStarted()).andReturn();
        var response = http.perform(asyncDispatch(pending)).andExpect(status().isOk())
                .andExpect(content().contentTypeCompatibleWith("application/x-ndjson")).andReturn().getResponse();
        assertThat(response.getContentAsString(java.nio.charset.StandardCharsets.UTF_8)).contains("干咳3天", "本次结果", "示例过敏原", "\"done\":true")
                .doesNotContain("虚构诊断", "干咳30天", "无依据");
    }

    @Test
    void usesDoctorDiagnosisForEducationButNeverInventsExamsOrOrders() throws Exception {
        var controller = completionController();
        input.putObject("fields").put("diagnosis", "测试诊断").put("physical_examination", "原始所见");
        input.put("active_field", "treatment");
        when(model.streamNote(anyList(), anyInt())).thenAnswer(call -> {
            List<Message> messages = call.getArgument(0);
            assertThat(messages.get(1).getText()).contains("测试诊断", "原始所见", "treatment");
            return java.util.stream.Stream.of("""
                    {"field":"diagnosis","source":"diagnosis","quote":"测试诊断","text":"更换诊断"}
                    {"field":"physical_examination","source":"physical_examination","quote":"原始所见","text":"原始所见，新增所见"}
                    {"field":"physical_examination","source":"physical_examination","quote":"原始所见","text":"原始所见。"}
                    {"field":"treatment","source":"diagnosis","quote":"测试诊断","text":"请服用测试药物"}
                    {"field":"treatment","source":"triage","quote":"干咳","text":"无诊断依据的建议"}
                    {"field":"treatment","source":"diagnosis","quote":"测试诊断","text":"记录症状的变化情况。"}
                    """);
        });
        var out = new java.io.ByteArrayOutputStream();
        controller.complete("DOC_1", "ENC_1", input).getBody().writeTo(out);
        assertThat(out.toString(java.nio.charset.StandardCharsets.UTF_8))
                .contains("原始所见。", "记录症状的变化情况", "education")
                .doesNotContain("更换诊断", "新增所见", "测试药物", "无诊断依据");
    }

    @Test
    void staleStreamCannotPublishFurtherCandidates() throws Exception {
        var controller = completionController();
        input.putObject("fields");
        assertThatThrownBy(() -> controller.complete("DOC_2", "ENC_1", input)).isInstanceOf(ApiException.class);
        when(model.streamNote(anyList(), anyInt())).thenAnswer(call -> {
            jdbc.sql("UPDATE ai_triage_encounters SET version=2").update();
            return java.util.stream.Stream.of("""
                    {"field":"chief_complaint","source":"triage","quote":"干咳3天","text":"干咳3天"}
                    """);
        });
        var output = new java.io.ByteArrayOutputStream();
        controller.complete("DOC_1", "ENC_1", input).getBody().writeTo(output);
        assertThat(output.toString(java.nio.charset.StandardCharsets.UTF_8)).contains("stale").doesNotContain("干咳", "done");
    }

    @Test
    void missingModelContentIsNotASuccessfulEmptySuggestionList() throws Exception {
        var controller = completionController();
        input.putObject("fields").put("diagnosis", "测试诊断");
        when(model.streamNote(anyList(), anyInt())).thenReturn(java.util.stream.Stream.empty());
        var out = new java.io.ByteArrayOutputStream();
        controller.complete("DOC_1", "ENC_1", input).getBody().writeTo(out);
        assertThat(out.toString(java.nio.charset.StandardCharsets.UTF_8)).contains("unavailable").doesNotContain("done");
    }

    @Test
    void continuationKeepsExactPrefixAndRejectsRewritesAndOtherFields() throws Exception {
        var controller = completionController();
        String prefix = "  患者自述，\n  ";
        input.put("active_field", "present_illness");
        input.putObject("fields").put("present_illness", prefix).put("diagnosis", "无关诊断");
        when(model.streamNote(anyList(), anyInt())).thenAnswer(call -> {
            List<Message> messages = call.getArgument(0);
            var context = json.readTree(messages.get(1).getText());
            assertThat(context.path("append").asText()).isEqualTo("present_illness");
            assertThat(context.at("/sources/present_illness").asText()).isEqualTo(prefix);
            assertThat(context.has("review") || context.has("fill")).isFalse();
            assertThat(context.toString()).doesNotContain("无关诊断", "姓名甲");
            assertThat((int) call.getArgument(1)).isEqualTo(384);
            return java.util.stream.Stream.of("""
                    {"field":"chief_complaint","text":"干咳3天","source":"triage","quote":"干咳3天"}
                    {"field":"present_illness","text":"改写","source":"triage","quote":"干咳3天"}
                    {"field":"present_illness","suffix":"患者自述，干咳3天","source":"triage","quote":"干咳3天"}
                    {"field":"present_illness","suffix":"干咳8天","source":"triage","quote":"干咳3天"}
                    """, "{\"field\":\"present_illness\",\"suffix\":\"干", "咳3天\",\"source\":\"triage\",\"quote\":\"干咳3天\"}");
        });
        var out = new java.io.ByteArrayOutputStream();
        controller.complete("DOC_1", "ENC_1", input).getBody().writeTo(out);
        var lines = out.toString(java.nio.charset.StandardCharsets.UTF_8).lines().toList();
        assertThat(lines).hasSize(2);
        var candidate = json.readTree(lines.get(0));
        assertThat(candidate.path("text").asText()).isEqualTo(prefix + "干咳3天");
        assertThat(candidate.has("suffix")).isFalse();
        assertThat(json.readTree(lines.get(1)).path("done").asBoolean()).isTrue();
    }

    @Test
    void arrayWrappedSuggestionsStillUseIndividualEvidenceAndClinicalChecks() throws Exception {
        var controller = completionController();
        input.put("active_field", "treatment");
        input.putObject("fields").put("diagnosis", "示例诊断");
        when(model.streamNote(anyList(), anyInt())).thenReturn(java.util.stream.Stream.of("""
                [
                {"field":"treatment","text":"测试药物方案","source":"diagnosis","quote":"示例诊断"},
                {"field":"treatment","text":"观察症状变化。","source":"diagnosis","quote":"示例诊断"},
                {"field":"treatment","text":"第二条重复建议","source":"diagnosis","quote":"示例诊断"},
                {"field":"present_illness","text":"无关资料","source":"report_0","quote":"其他患者"},
                {"field":"present_illness","text":"患者干咳3天","source":"triage","quote":"干咳3天"}
                ]
                """));
        var out = new java.io.ByteArrayOutputStream();
        controller.complete("DOC_1", "ENC_1", input).getBody().writeTo(out);
        assertThat(out.toString(java.nio.charset.StandardCharsets.UTF_8)).contains("观察症状变化", "education", "患者干咳3天")
                .doesNotContain("药物", "重复建议", "无关资料");
    }

    @Test
    void treatmentContinuationRequiresDiagnosisAndOnlyAppendsEducation() throws Exception {
        var controller = completionController();
        input.put("active_field", "treatment");
        var fields = input.putObject("fields").put("treatment", "观察");
        assertThat(NotePrompt.plan(fields, "treatment", false).append()).isEmpty();
        fields.put("diagnosis", "测试诊断");
        when(model.streamNote(anyList(), anyInt())).thenReturn(java.util.stream.Stream.of("""
                {"field":"treatment","suffix":"测试药物用量","source":"diagnosis","quote":"测试诊断"}
                {"field":"treatment","suffix":"症状的变化情况。","source":"diagnosis","quote":"测试诊断"}
                """));
        var out = new java.io.ByteArrayOutputStream();
        controller.complete("DOC_1", "ENC_1", input).getBody().writeTo(out);
        assertThat(out.toString(java.nio.charset.StandardCharsets.UTF_8))
                .contains("观察症状的变化情况。", "education").doesNotContain("药物");
    }

    @Test
    void complaintContinuationCanAlsoReviewExistingHistoryWithoutRewritingComplaint() throws Exception {
        var fields = json.createObjectNode().put("chief_complaint", "干咳").put("present_illness", "干咳三天");
        var plan = NotePrompt.plan(fields, "chief_complaint", false);
        assertThat(plan.append()).isEqualTo("chief_complaint");
        assertThat(plan.review()).containsExactly("present_illness");
        assertThat(plan.fill()).isEmpty();
        assertThat(plan.assemble(json.createObjectNode().put("text", "改写"), "chief_complaint", "干咳")).isEmpty();
    }
}
