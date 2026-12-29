package com.neusoft.triage.agent;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyBoolean;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.ArgumentMatchers.nullable;
import static org.mockito.Mockito.doReturn;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.times;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.verifyNoInteractions;
import static org.mockito.Mockito.when;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.neusoft.triage.booking.BookingService;
import com.neusoft.triage.booking.BookingService.Appointment;
import com.neusoft.triage.booking.BookingService.Slot;
import java.time.LocalDate;
import java.util.List;
import java.util.Map;
import org.junit.jupiter.api.Test;
import org.mockito.ArgumentCaptor;
import org.springframework.ai.chat.messages.AssistantMessage;
import org.springframework.ai.tool.ToolCallback;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.WebMvcTest;
import org.springframework.context.annotation.Import;
import org.springframework.test.context.bean.override.mockito.MockitoBean;
import org.springframework.test.web.servlet.MockMvc;

@WebMvcTest(controllers = TriageController.class, properties = "triage.internal-token=unit-fixture")
@Import(TriageAgent.class)
class TriageHttpTest {
    private static final String ROOT = "/v1/ai-triage";
    private static final String PATIENT = "P10001";

    @Autowired
    private MockMvc http;

    @Autowired
    private ObjectMapper json;

    @MockitoBean
    private TriageChatModel model;

    @MockitoBean
    private BookingService booking;

    @MockitoBean
    private TriageFeedback feedback;

    @Test
    void rejectsDirectIdentityAndRoutesUrgentSymptomsWithoutModel() throws Exception {
        http.perform(post(ROOT + "/messages").header("X-Patient-ID", PATIENT)
                        .header("X-Request-ID", "req1").contentType("application/json")
                        .content("{\"text\":\"突然呼吸困难\"}"))
                .andExpect(status().isUnauthorized()).andExpect(jsonPath("$.code").value(40101));
        String reply = message(PATIENT, Map.of("text", "突然呼吸困难"));
        assertThat(json.readTree(reply).at("/data/state").asText()).isEqualTo("URGENT");
        verifyNoInteractions(model, booking);
    }

    @Test
    void usesBookingToolsOnlyForThePatientSelectedSlot() throws Exception {
        var day = LocalDate.of(2030, 1, 2);
        var slot = new Slot("SLOT_ONE", "DOC_002", "医生甲", "皮肤科", day, "AM", 2, 2, 3500);
        when(booking.departments()).thenReturn(List.of("皮肤科"));
        when(booking.availableSlots(null, "皮肤科", day)).thenReturn(List.of(slot));
        when(model.chat(any(), nullable(ToolCallback.class), anyBoolean())).thenReturn(
                new AssistantMessage("痘痘主要长在哪些部位？"),
                new AssistantMessage("最近是在加重、减轻还是差不多？"),
                new AssistantMessage("这段时间尝试过哪些治疗或用药？效果怎么样？"),
                new AssistantMessage("希望哪天就诊？"),
                new AssistantMessage("请选择可预约时段"));
        doReturn(tool("query_available_slots", "{\"department\":\"皮肤科\",\"date\":\"2030-01-02\"}"))
                .when(model).chat(any(), any(ToolCallback.class), eq(true));
        String first = message(PATIENT, Map.of("text", "长痘，3个月"));
        String session = json.readTree(first).at("/data/session_id").asText();
        assertThat(session).startsWith("SES_TRIAGE_");

        assertThat(json.readTree(first).at("/data/state").asText()).isEqualTo("ASKING");
        assertThat(json.readTree(first).at("/data/text").asText()).contains("部位");
        String second = message(PATIENT, Map.of("session_id", session, "text", "额头和下巴"));
        assertThat(json.readTree(second).at("/data/state").asText()).isEqualTo("ASKING");
        String third = message(PATIENT, Map.of("session_id", session, "text", "有些红肿，偶尔发痒"));
        assertThat(json.readTree(third).at("/data/state").asText()).isEqualTo("ASKING");
        String fourth = message(PATIENT, Map.of("session_id", session, "text", "用了药膏，效果一般"));
        assertThat(json.readTree(fourth).at("/data/state").asText()).isEqualTo("ASKING");
        assertThat(json.readTree(fourth).at("/data/text").asText()).contains("哪天");
        verify(booking, never()).availableSlots(any(), any(), any());

        when(feedback.recordRecommendation(PATIENT, "皮肤科")).thenReturn("REC_ONE");
        String fifth = message(PATIENT, Map.of("session_id", session, "text", "下周三"));
        assertThat(json.readTree(fifth).at("/data/recommendation_id").asText()).isEqualTo("REC_ONE");
        assertThat(json.readTree(fifth).at("/data/text").asText()).contains("请选择");
        assertThat(json.readTree(fifth).at("/data/slots/0/slot_id").asText()).isEqualTo(slot.slotId());
        assertThat(json.readTree(fifth).at("/data/slots/0/registration_fee_cents").asInt()).isEqualTo(3500);
        verify(booking).availableSlots(null, "皮肤科", day);
        verify(model, times(5)).chat(any(), nullable(ToolCallback.class), eq(false));
        verify(model, times(1)).chat(any(), nullable(ToolCallback.class), eq(true));

        http.perform(post(ROOT + "/confirm").headers(headers(PATIENT)).contentType("application/json")
                        .content(json.writeValueAsBytes(Map.of("session_id", session, "slot_id", "SLOT_OTHER"))))
                .andExpect(status().isBadRequest());
        when(model.chat(any(), any(), eq(true))).thenReturn(
                tool("create_appointment", "{\"slot_id\":\"SLOT_WRONG\"}"),
                tool("create_appointment", "{\"slot_id\":\"SLOT_ONE\"}"));
        var appointment = new Appointment("APPT_ONE", PATIENT, slot.slotId(), slot.doctorId(), slot.doctorName(),
                slot.department(), day, "AM", "BOOKED", 1800000000000L, null, null, 3500);
        when(booking.bookFromTriage(PATIENT, slot.slotId(), session, "长痘，3个月", "REC_ONE"))
                .thenReturn(appointment);
        when(booking.detail(PATIENT, appointment.appointmentId())).thenReturn(appointment);
        byte[] accepted = json.writeValueAsBytes(Map.of("session_id", session, "slot_id", slot.slotId()));
        http.perform(post(ROOT + "/confirm").headers(headers(PATIENT)).contentType("application/json").content(accepted))
                .andExpect(status().isServiceUnavailable());
        for (int i = 0; i < 2; i++) {
            http.perform(post(ROOT + "/confirm").headers(headers(PATIENT)).contentType("application/json").content(accepted))
                    .andExpect(status().isOk()).andExpect(jsonPath("$.code").value(0))
                    .andExpect(jsonPath("$.request_id").value("req1"))
                    .andExpect(jsonPath("$.data.booking.appointment_id").value("APPT_ONE"));
        }
        verify(booking).bookFromTriage(PATIENT, slot.slotId(), session, "长痘，3个月", "REC_ONE");
        verify(model, times(3)).chat(any(), nullable(ToolCallback.class), eq(true));
    }

    @Test
    void queriesAndRecordsTheFullDepartmentForAUniqueAlias() throws Exception {
        when(booking.departments()).thenReturn(List.of("全科/呼吸内科", "皮肤科"));
        String session = reachDateQuestion("呼吸内科");
        String result = message(PATIENT, Map.of("session_id", session, "text", "今天还有号吗"));
        assertThat(json.readTree(result).at("/data/department").asText()).isEqualTo("全科/呼吸内科");
        verify(booking).availableSlots(null, "全科/呼吸内科", LocalDate.of(2030, 1, 2));
        verify(feedback).recordRecommendation(PATIENT, "全科/呼吸内科");
        var callback = ArgumentCaptor.forClass(ToolCallback.class);
        verify(model).chat(any(), callback.capture(), eq(true));
        var schema = json.readTree(callback.getValue().getToolDefinition().inputSchema());
        assertThat(schema.at("/properties/department/enum"))
                .isEqualTo(json.valueToTree(List.of("全科/呼吸内科", "皮肤科")));
    }

    @Test
    void ambiguousAliasAsksForTheFullNameAndKeepsTheDate() throws Exception {
        when(booking.departments()).thenReturn(List.of("全科/呼吸内科", "全科／消化内科"));
        String session = reachDateQuestion("全科");
        var response = json.readTree(message(PATIENT, Map.of("session_id", session, "text", "2030-01-02")));
        assertThat(response.at("/data/state").asText()).isEqualTo("ASKING");
        assertThat(response.at("/data/text").asText()).contains("全科/呼吸内科", "全科／消化内科");
        verify(booking, never()).availableSlots(any(), any(), any());
        verifyNoInteractions(feedback);

        message(PATIENT, Map.of("session_id", session, "text", "全科／消化内科"));
        verify(booking).availableSlots(null, "全科／消化内科", LocalDate.of(2030, 1, 2));
        verify(model, times(5)).chat(any(), nullable(ToolCallback.class), anyBoolean());
    }

    @Test
    void emptyDirectoryDoesNotOfferOrQueryUnavailableDepartments() throws Exception {
        when(booking.departments()).thenReturn(List.of());
        String session = reachDateQuestion("皮肤科");
        var response = json.readTree(message(PATIENT, Map.of("session_id", session, "text", "今天")));
        assertThat(response.at("/data/text").asText()).contains("没有已发布号源的科室");
        verify(model, never()).chat(any(), any(), eq(true));
        verify(booking, never()).availableSlots(any(), any(), any());
        verifyNoInteractions(feedback);
    }

    @Test
    void exactNamesWinAndPartialOrMissingNamesDoNotMatch() {
        var names = List.of("全科/呼吸内科", "全科", "皮肤科");
        assertThat(TriageAgent.resolveDepartment(names, " 全科 ")).isEqualTo("全科");
        assertThat(TriageAgent.resolveDepartment(names, "呼吸")).isNull();
        assertThat(TriageAgent.resolveDepartment(names, "未知科室")).isNull();
        assertThat(TriageAgent.resolveDepartment(names, " ")).isNull();
        assertThat(TriageAgent.resolveDepartment(names, null)).isNull();
    }

    private String reachDateQuestion(String department) throws Exception {
        when(model.chat(any(), nullable(ToolCallback.class), eq(false))).thenReturn(
                new AssistantMessage("持续多久了？"), new AssistantMessage("有加重吗？"),
                new AssistantMessage("用过药吗？"), new AssistantMessage("希望哪天就诊？"),
                new AssistantMessage("暂无号源。"));
        when(model.chat(any(), any(ToolCallback.class), eq(true))).thenReturn(
                tool("query_available_slots", json.writeValueAsString(Map.of(
                        "department", department, "date", "2030-01-02"))));
        String first = message(PATIENT, Map.of("text", "干咳"));
        String session = json.readTree(first).at("/data/session_id").asText();
        for (String text : List.of("三天", "没有", "没有用药")) {
            message(PATIENT, Map.of("session_id", session, "text", text));
        }
        return session;
    }

    private String message(String patient, Object body) throws Exception {
        return http.perform(post(ROOT + "/messages").headers(headers(patient)).contentType("application/json")
                        .content(json.writeValueAsBytes(body)))
                .andExpect(status().isOk()).andExpect(jsonPath("$.code").value(0))
                .andReturn().getResponse().getContentAsString(java.nio.charset.StandardCharsets.UTF_8);
    }

    private org.springframework.http.HttpHeaders headers(String patient) {
        var headers = new org.springframework.http.HttpHeaders();
        headers.set("X-Patient-ID", patient);
        headers.set("X-Request-ID", "req1");
        headers.set("X-Triage-Token", "unit-fixture");
        return headers;
    }

    private AssistantMessage tool(String name, String arguments) {
        return new AssistantMessage("", Map.of(), List.of(
                new AssistantMessage.ToolCall("call1", "function", name, arguments)));
    }
}
