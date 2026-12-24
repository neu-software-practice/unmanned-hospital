package com.neusoft.triage.agent;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.eq;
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
import org.springframework.ai.chat.messages.AssistantMessage;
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
        var slot = new Slot("SLOT_ONE", "DOC_002", "医生甲", "皮肤科", day, "AM", 2, 2);
        when(booking.departments()).thenReturn(List.of("皮肤科"));
        when(booking.availableSlots(null, "皮肤科", null)).thenReturn(List.of(slot));
        when(model.chat(any(), any(), eq(false))).thenReturn(new AssistantMessage("症状持续多久？"),
                tool("query_available_slots", "{\"department\":\"皮肤科\"}"), new AssistantMessage("请选择时段"));
        String first = message(PATIENT, Map.of("text", "手背发痒"));
        String session = json.readTree(first).at("/data/session_id").asText();
        assertThat(session).startsWith("SES_TRIAGE_");

        http.perform(post(ROOT + "/messages").headers(headers("P10002")).contentType("application/json")
                        .content(json.writeValueAsBytes(Map.of("session_id", session, "text", "两天"))))
                .andExpect(status().isNotFound()).andExpect(jsonPath("$.code").value(40401));
        String second = message(PATIENT, Map.of("session_id", session, "text", "两天"));
        assertThat(json.readTree(second).at("/data/slots/0/slot_id").asText()).isEqualTo(slot.slotId());

        http.perform(post(ROOT + "/confirm").headers(headers(PATIENT)).contentType("application/json")
                        .content(json.writeValueAsBytes(Map.of("session_id", session, "slot_id", "SLOT_OTHER"))))
                .andExpect(status().isBadRequest());
        when(model.chat(any(), any(), eq(true))).thenReturn(
                tool("create_appointment", "{\"slot_id\":\"SLOT_WRONG\"}"),
                tool("create_appointment", "{\"slot_id\":\"SLOT_ONE\"}"));
        var appointment = new Appointment("APPT_ONE", PATIENT, slot.slotId(), slot.doctorId(), slot.doctorName(),
                slot.department(), day, "AM", "BOOKED", 1800000000000L, null, null);
        when(booking.bookFromTriage(PATIENT, slot.slotId(), session, "手背发痒")).thenReturn(appointment);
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
        verify(booking).bookFromTriage(PATIENT, slot.slotId(), session, "手背发痒");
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
