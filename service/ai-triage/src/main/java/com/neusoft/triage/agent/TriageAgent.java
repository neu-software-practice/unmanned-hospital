package com.neusoft.triage.agent;

import com.fasterxml.jackson.annotation.JsonProperty;
import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.github.benmanes.caffeine.cache.Cache;
import com.github.benmanes.caffeine.cache.Caffeine;
import com.neusoft.triage.ApiException;
import com.neusoft.triage.booking.BookingService;
import com.neusoft.triage.booking.BookingService.Appointment;
import com.neusoft.triage.booking.BookingService.Slot;
import java.time.Duration;
import java.time.LocalDate;
import java.time.ZoneId;
import java.time.format.DateTimeParseException;
import java.util.ArrayList;
import java.util.List;
import java.util.UUID;
import java.util.function.Function;
import org.springframework.ai.chat.messages.AssistantMessage;
import org.springframework.ai.chat.messages.Message;
import org.springframework.ai.chat.messages.SystemMessage;
import org.springframework.ai.chat.messages.ToolResponseMessage;
import org.springframework.ai.chat.messages.UserMessage;
import org.springframework.ai.tool.function.FunctionToolCallback;
import org.springframework.stereotype.Service;

@Service
class TriageAgent {
    private static final String QUERY_TOOL = "query_available_slots";
    private static final String BOOK_TOOL = "create_appointment";
    private static final ZoneId HOSPITAL_ZONE = ZoneId.of("Asia/Shanghai");

    record MessageRequest(String sessionId, String text) {}
    record Confirmation(String sessionId, String slotId) {}
    record Reply(String sessionId, String text, State state, String department, List<Slot> slots, Appointment booking) {}

    enum State { ASKING, SELECT_SLOT, NO_SLOTS, URGENT, BOOKED }

    private record Search(String department, String date) {}
    private record Create(@JsonProperty("slot_id") String slotId) {}
    private record Availability(String department, List<Slot> slots) {
        private static final Availability EMPTY = new Availability(null, List.of());
    }

    private static final class Session {
        private final String id = "SES_TRIAGE_" + UUID.randomUUID();
        private final String patientId;
        private final List<Message> history = new ArrayList<>();
        private String initialComplaint;
        private Availability availability = Availability.EMPTY;
        private String bookedSlot;
        private String appointmentId;

        private Session(String patientId) {
            this.patientId = patientId;
        }

        private void addTurn(UserMessage user, String answer) {
            // Keep the patient-authored text shown at confirmation even when older turns roll off.
            if (history.isEmpty()) {
                initialComplaint = user.getText();
            }
            history.add(user);
            history.add(new AssistantMessage(answer));
            if (history.size() > 16) {
                history.subList(0, 2).clear();
            }
        }
    }

    private final BookingService booking;
    private final TriageChatModel model;
    private final ObjectMapper json;
    private final Cache<String, Session> sessions = Caffeine.newBuilder().maximumSize(500)
            .expireAfterAccess(Duration.ofMinutes(30)).build();

    TriageAgent(BookingService booking, TriageChatModel model, ObjectMapper json) {
        this.booking = booking;
        this.model = model;
        this.json = json;
    }

    Reply message(String patientId, MessageRequest request) {
        if (request.text() == null || request.text().isBlank() || request.text().length() > 800) {
            throw new ApiException(40001, "请输入 1 至 800 个字符的症状描述或补充信息");
        }
        Session session = session(patientId, request.sessionId());
        synchronized (session) {
            if (session.appointmentId != null) {
                throw new ApiException(40901, "本次导诊已完成预约，请查看挂号记录或开始新的导诊");
            }
            var user = new UserMessage(request.text().trim());
            if (EmergencySymptomGuard.shouldEscalate(user.getText())) {
                session.availability = Availability.EMPTY;
                String guidance = "你描述的情况可能需要立即处理。若相关症状正在发生或情况严重，请立即拨打 120 或前往最近的急诊。";
                session.addTurn(user, guidance);
                return reply(session, guidance, State.URGENT, null);
            }

            List<String> departments = booking.departments();
            List<Message> messages = new ArrayList<>();
            messages.add(new SystemMessage("""
                    你是云脑医疗的就医导诊助手。用中文简洁回答。每轮最多追问一个重点。
                    明显紧急的情况优先建议线下急诊。不做诊断或开药，不声称已预约。
                    信息足够时从医院科室列表选科室，调用 query_available_slots 查询号源。
                    用户指定日期时传 YYYY-MM-DD；否则省略 date。只使用工具返回的医生和时段。
                    有号源时只提示患者从列表选择；无号源时可请患者提供其他日期。
                    患者必须在页面明确确认挂号。
                    今天是 %s，医院科室：%s
                    """.formatted(LocalDate.now(HOSPITAL_ZONE), String.join("、", departments))));
            messages.addAll(session.history);
            messages.add(user);

            Function<Search, Availability> query = input -> {
                if (!departments.contains(input.department())) {
                    throw new ApiException(40001, "请从医院目录选择科室");
                }
                LocalDate date = searchDate(input.date());
                return new Availability(input.department(), booking.availableSlots(null, input.department(), date));
            };
            var callback = FunctionToolCallback.builder(QUERY_TOOL, query)
                    .description("按科室名称和可选日期查询可预约的门诊时段。")
                    .inputType(Search.class).build();

            boolean firstTurn = session.history.isEmpty();
            AssistantMessage answer = model.chat(messages, firstTurn ? null : callback, false);
            Availability availability = Availability.EMPTY;
            if (answer.hasToolCalls()) {
                if (firstTurn) {
                    throw new ApiException(50301, "当前还需要补充症状和持续时间，请重试");
                }
                var call = onlyCall(answer, QUERY_TOOL);
                availability = query.apply(readToolArguments(call.arguments(), Search.class));
                messages.add(answer);
                messages.add(new ToolResponseMessage(List.of(new ToolResponseMessage.ToolResponse(
                        call.id(), QUERY_TOOL, writeToolResult(availability)))));
                try {
                    answer = model.chat(messages, null, false);
                } catch (ApiException error) {
                    answer = new AssistantMessage(fallback(availability));
                }
            }
            String text = answer.getText();
            if (text == null || text.isBlank()) {
                text = fallback(availability);
            }
            session.availability = availability;
            session.addTurn(user, text);
            State state = availability.department() == null ? State.ASKING : slotState(availability);
            return reply(session, text, state, null);
        }
    }

    Reply confirm(String patientId, Confirmation request) {
        if (request.sessionId() == null || request.sessionId().isBlank()
                || request.slotId() == null || request.slotId().isBlank()) {
            throw new ApiException(40001, "请选择可预约时段后确认");
        }
        Session session = session(patientId, request.sessionId());
        synchronized (session) {
            if (session.appointmentId != null) {
                if (!request.slotId().equals(session.bookedSlot)) {
                    throw new ApiException(40901, "本次导诊已确认其他时段");
                }
                Appointment current = booking.detail(patientId, session.appointmentId);
                if ("CANCELLED".equals(current.status())) {
                    throw new ApiException(40901, "该预约已取消，请开始新的导诊");
                }
                return booked(session, current);
            }
            Slot slot = session.availability.slots().stream().filter(s -> s.slotId().equals(request.slotId()))
                    .findFirst().orElseThrow(() -> new ApiException(40001, "请选择本轮导诊返回的可预约时段"));
            Function<Create, Appointment> create = input -> {
                if (!slot.slotId().equals(input.slotId())) {
                    throw new ApiException(50301, "模型返回的号源与确认时段不一致");
                }
                return booking.bookFromTriage(patientId, slot.slotId(), session.id, session.initialComplaint);
            };
            var callback = FunctionToolCallback.builder(BOOK_TOOL, create)
                    .description("按患者明确确认的 slot_id 创建预约。")
                    .inputType(Create.class).build();
            var answer = model.chat(List.of(new SystemMessage("患者已确认预约。请调用 create_appointment，使用所给的 slot_id。"),
                    new UserMessage("已确认 slot_id=" + slot.slotId())), callback, true);
            var call = onlyCall(answer, BOOK_TOOL);
            Create arguments = readToolArguments(call.arguments(), Create.class);
            Appointment appointment;
            try {
                appointment = create.apply(arguments);
            } catch (ApiException error) {
                if (error.code() != 40901 && error.code() != 40401) {
                    throw error;
                }
                LocalDate date = slot.date().isBefore(LocalDate.now(HOSPITAL_ZONE)) ? null : slot.date();
                session.availability = new Availability(slot.department(), booking.availableSlots(null, slot.department(), date));
                return reply(session, "原时段无法预约，请另选时段。", slotState(session.availability), null);
            }
            session.bookedSlot = slot.slotId();
            session.appointmentId = appointment.appointmentId();
            return booked(session, appointment);
        }
    }

    private Session session(String patientId, String id) {
        if (id == null) {
            var session = new Session(patientId);
            sessions.put(session.id, session);
            return session;
        }
        var session = sessions.getIfPresent(id);
        if (session == null || !session.patientId.equals(patientId)) {
            throw new ApiException(40401, "导诊会话已失效，请重新开始");
        }
        return session;
    }

    private LocalDate searchDate(String date) {
        if (date == null || date.isBlank()) {
            return null;
        }
        try {
            return LocalDate.parse(date);
        } catch (DateTimeParseException error) {
            throw new ApiException(40001, "就诊日期格式为 YYYY-MM-DD");
        }
    }

    private AssistantMessage.ToolCall onlyCall(AssistantMessage answer, String expected) {
        if (answer.getToolCalls().size() != 1 || !expected.equals(answer.getToolCalls().get(0).name())) {
            throw new ApiException(50301, "模型暂未返回有效工具调用，请重试");
        }
        return answer.getToolCalls().get(0);
    }

    private <T> T readToolArguments(String arguments, Class<T> type) {
        try {
            T result = json.readValue(arguments, type);
            if (result != null) {
                return result;
            }
        } catch (JsonProcessingException | IllegalArgumentException error) {
            throw new ApiException(50301, "模型返回的工具参数无法读取，请重试");
        }
        throw new ApiException(50301, "模型返回的工具参数为空，请重试");
    }

    private String writeToolResult(Availability availability) {
        try {
            return json.writeValueAsString(availability);
        } catch (JsonProcessingException error) {
            throw new ApiException(50001, "无法读取号源查询结果");
        }
    }

    private State slotState(Availability availability) {
        return availability.slots().isEmpty() ? State.NO_SLOTS : State.SELECT_SLOT;
    }

    private String fallback(Availability availability) {
        if (availability.department() == null) {
            return "请补充一下症状或持续时间。";
        }
        return availability.slots().isEmpty() ? "所查日期暂无号源，可以换个日期。" : "请选择可预约时段。";
    }

    private Reply booked(Session session, Appointment appointment) {
        return reply(session, "挂号成功，预约编号 " + appointment.appointmentId() + "。", State.BOOKED, appointment);
    }

    private Reply reply(Session session, String text, State state, Appointment appointment) {
        return new Reply(session.id, text, state, session.availability.department(),
                appointment == null ? session.availability.slots() : List.of(), appointment);
    }
}
