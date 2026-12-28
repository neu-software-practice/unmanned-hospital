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
import java.util.Map;
import java.util.UUID;
import java.util.function.Function;
import java.util.regex.Pattern;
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
    private static final int REQUIRED_SYMPTOM_QUESTIONS = 3;
    private static final Pattern DATE_PREFERENCE = Pattern.compile(
            "(?:\\d{4}[-/.年]\\d{1,2}[-/.月]\\d{1,2}(?:日)?|\\d{1,2}月\\d{1,2}[日号]?"
                    + "|今天|明天|后天|大后天|(?:本周|这周|下周|本星期|这星期|下星期)?(?:周|星期)[一二三四五六日天末]"
                    + "|(?:本周|这周|下周|本星期|这星期|下星期)(?:一|二|三|四|五|六|日|天|末)"
                    + "|都可以|都行|不限|无所谓|最近|尽快|有号就行|哪天都行|不指定|没有要求|越快越好)");

    record MessageRequest(String sessionId, String text) {}
    record Confirmation(String sessionId, String slotId) {}
    record Reply(String sessionId, String text, State state, String department, List<Slot> slots, Appointment booking, String recommendationId) {}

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
        private String recommendationId;
        private String bookedSlot;
        private String appointmentId;
        private int symptomQuestionsAsked;
        private boolean dateQuestionAsked;
        private Search pendingSearch;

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
    private final TriageFeedback feedback;
    private final Cache<String, Session> sessions = Caffeine.newBuilder().maximumSize(500)
            .expireAfterAccess(Duration.ofMinutes(30)).build();

    TriageAgent(BookingService booking, TriageChatModel model, ObjectMapper json, TriageFeedback feedback) {
        this.booking = booking;
        this.model = model;
        this.json = json;
        this.feedback = feedback;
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
            Search pending = session.pendingSearch;
            session.pendingSearch = null;
            if (EmergencySymptomGuard.shouldEscalate(user.getText())) {
                session.availability = Availability.EMPTY;
                session.recommendationId = null;
                String guidance = "你描述的情况可能需要立即处理。若相关症状正在发生或情况严重，请立即拨打 120 或前往最近的急诊。";
                session.addTurn(user, guidance);
                return reply(session, guidance, State.URGENT, null);
            }

            List<String> departments = booking.departments();
            boolean datePreferenceProvided = session.dateQuestionAsked && hasDatePreference(user.getText());
            if ((pending != null || datePreferenceProvided) && departments.isEmpty()) {
                return finishTurn(session, user, Availability.EMPTY, "目前没有已发布号源的科室，请稍后再试。");
            }
            if (pending != null && departments.contains(user.getText())) {
                Availability selected = lookup(user.getText(), pending.date());
                return finishTurn(session, user, selected, fallback(selected));
            }
            List<Message> messages = new ArrayList<>();
            messages.add(new SystemMessage("""
                    你是云脑医疗的就医导诊助手。用中文简洁回答。每轮最多追问一个重点。
                    明显紧急的情况优先建议线下急诊。不做诊断或开药，不声称已预约。
                    %s
                    用户指定日期时传 YYYY-MM-DD；否则省略 date。只使用工具返回的医生和时段。
                    有号源时只提示患者从列表选择；无号源时可请患者提供其他日期。
                    患者必须在页面明确确认挂号。
                    今天是 %s，医院科室：%s
                    """.formatted(interviewInstruction(session, datePreferenceProvided),
                    LocalDate.now(HOSPITAL_ZONE), String.join("、", departments))));
            messages.addAll(session.history);
            messages.add(user);

            Function<Search, Availability> query = input -> {
                String department = resolveDepartment(departments, input.department());
                return department == null ? Availability.EMPTY : lookup(department, input.date());
            };
            var callback = datePreferenceProvided ? FunctionToolCallback.builder(QUERY_TOOL, query)
                    .description("按医院目录中的科室全名查询号源，保留斜杠两侧的完整名称。")
                    .inputType(Search.class)
                    .inputSchema(searchSchema(departments))
                    .build() : null;
            AssistantMessage answer = model.chat(messages, callback, datePreferenceProvided);
            Availability availability = Availability.EMPTY;
            if (answer.hasToolCalls()) {
                if (!datePreferenceProvided) {
                    throw new ApiException(50301, "当前导诊仍需补充症状信息或就诊日期，请重试");
                }
                var call = onlyCall(answer, QUERY_TOOL);
                Search search = readToolArguments(call.arguments(), Search.class);
                availability = query.apply(search);
                if (availability.department() == null) {
                    String prompt = "请直接回复以下科室的完整名称，我会按刚才的日期查询号源：" + String.join("、", departments);
                    session.pendingSearch = search;
                    return finishTurn(session, user, Availability.EMPTY, prompt);
                }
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
            if (!datePreferenceProvided) {
                if (session.symptomQuestionsAsked < REQUIRED_SYMPTOM_QUESTIONS) {
                    text = symptomQuestionOrFallback(text, session.symptomQuestionsAsked);
                    session.symptomQuestionsAsked++;
                } else {
                    text = dateQuestionOrFallback(text);
                    session.dateQuestionAsked = true;
                }
            }
            return finishTurn(session, user, availability, text);
        }
    }

    private Reply finishTurn(Session session, UserMessage user, Availability availability, String text) {
        session.recommendationId = availability.department() == null ? null
                : feedback.recordRecommendation(session.patientId, availability.department());
        session.availability = availability;
        session.addTurn(user, text);
        State state = availability.department() == null ? State.ASKING : slotState(availability);
        return reply(session, text, state, null);
    }

    private Availability lookup(String department, String date) {
        return new Availability(department, booking.availableSlots(null, department, searchDate(date)));
    }

    private String searchSchema(List<String> departments) {
        return json.valueToTree(Map.of(
                "type", "object", "required", List.of("department"),
                "properties", Map.of(
                        "department", Map.of("type", "string", "enum", departments),
                        "date", Map.of("type", "string", "description", "YYYY-MM-DD，日期不限时省略"))))
                .toString();
    }

    static String resolveDepartment(List<String> departments, String requested) {
        if (requested == null || requested.isBlank()) {
            return null;
        }
        String name = requested.strip();
        if (departments.contains(name)) {
            return name;
        }
        // Only whole components of a compound name are aliases. Never guess between matches.
        String match = null;
        for (String department : departments) {
            for (String part : department.split("[/／]")) {
                if (part.strip().equals(name)) {
                    if (match != null) {
                        return null;
                    }
                    match = department;
                    break;
                }
            }
        }
        return match;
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
                return booking.bookFromTriage(patientId, slot.slotId(), session.id,
                        session.initialComplaint, session.recommendationId);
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

    private String interviewInstruction(Session session, boolean datePreferenceProvided) {
        if (session.symptomQuestionsAsked < REQUIRED_SYMPTOM_QUESTIONS) {
            return "当前是第 %d 轮症状补充。必须只追问一个症状细节，重点依次覆盖症状部位或表现、变化及伴随症状、已尝试的治疗或用药效果。"
                    .formatted(session.symptomQuestionsAsked + 1)
                    + "暂时不要询问预约日期、推荐科室或查询号源。";
        }
        if (!session.dateQuestionAsked) {
            return "三轮症状补充已完成。现在只询问患者希望就诊的日期，并说明可以回答“最近有号即可”。暂时不要推荐科室或查询号源。";
        }
        if (!datePreferenceProvided) {
            return "患者尚未给出可识别的就诊日期或日期不限偏好。请简短重问日期，不要查询号源。";
        }
        return "症状补充和就诊日期收集已完成。必须调用 query_available_slots 查询号源，不要继续追问症状。";
    }

    private String symptomQuestionFallback(int questionIndex) {
        return switch (questionIndex) {
            case 0 -> "请再说说症状主要出现在哪个部位，外观看起来有什么特点？";
            case 1 -> "最近症状是在加重、减轻还是差不多？有没有疼痛、瘙痒或发热等伴随情况？";
            default -> "这段时间尝试过哪些治疗或用药？效果怎么样？";
        };
    }

    private String symptomQuestionOrFallback(String answer, int questionIndex) {
        boolean asksSymptomDetail = answer.contains("？") || answer.contains("?");
        boolean asksDate = answer.contains("日期") || answer.contains("哪天") || answer.contains("几号")
                || answer.contains("预约时间") || answer.contains("就诊时间");
        return asksSymptomDetail && !asksDate ? answer : symptomQuestionFallback(questionIndex);
    }

    private String dateQuestionOrFallback(String answer) {
        boolean asksDate = answer.contains("日期") || answer.contains("哪天") || answer.contains("几号")
                || answer.contains("预约时间") || answer.contains("就诊时间") || answer.contains("什么时候");
        return asksDate ? answer : "最后请告诉我希望就诊的日期。如果日期不限，请回答“最近有号即可”。";
    }

    private boolean hasDatePreference(String text) {
        return DATE_PREFERENCE.matcher(text).find();
    }

    private Reply booked(Session session, Appointment appointment) {
        return reply(session, "挂号成功，预约编号 " + appointment.appointmentId() + "。", State.BOOKED, appointment);
    }

    private Reply reply(Session session, String text, State state, Appointment appointment) {
        return new Reply(session.id, text, state, session.availability.department(),
                appointment == null ? session.availability.slots() : List.of(), appointment, session.recommendationId);
    }
}
