package com.neusoft.triage.agent;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.neusoft.triage.ApiException;
import com.neusoft.triage.schedule.ScheduleRules;
import com.neusoft.triage.schedule.ScheduleRules.Assignment;
import com.neusoft.triage.schedule.ScheduleSolver;
import java.time.LocalDate;
import java.util.List;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.Function;
import org.springframework.ai.chat.messages.AssistantMessage;
import org.springframework.ai.chat.messages.Message;
import org.springframework.ai.chat.messages.SystemMessage;
import org.springframework.ai.chat.messages.ToolResponseMessage;
import org.springframework.ai.chat.messages.UserMessage;
import org.springframework.ai.tool.function.FunctionToolCallback;
import org.springframework.stereotype.Component;

@Component
public class SchedulePlanningAgent {
    private static final String TOOL_NAME = "solve_weekly_schedule";

    public record Plan(List<Assignment> slots, List<String> issues, String summary) {}
    private record Context(LocalDate weekStart, String department, List<String> candidateDoctorIds,
                           ScheduleRules rules) {}
    private record SolverCommand(String action) {}
    private record SolverObservation(boolean feasible, int assignmentCount, List<String> issues) {}

    private final TriageChatModel model;
    private final ObjectMapper json;

    SchedulePlanningAgent(TriageChatModel model, ObjectMapper json) {
        this.model = model;
        this.json = json;
    }

    public Plan plan(LocalDate weekStart, String department, List<String> candidateDoctorIds, ScheduleRules rules) {
        String context = encode(new Context(weekStart, department, candidateDoctorIds, rules));
        var system = new SystemMessage("""
                你是门诊周排班规划助手。后端已校验候选医生和排班约束。
                你必须先且只调用一次 solve_weekly_schedule，参数 action 固定为 SOLVE。
                工具会严格按输入约束运行确定性求解器。你不能更改固定出诊、请假、最低出诊人数、每人班次上限、号源数或已锁定班次。
                收到工具结果后，用中文简要说明结果。若无解，说明工具返回的冲突并建议管理员调整相应规则。不要声称排班已发布。
                """);
        var user = new UserMessage("排班上下文 JSON：" + context);
        var solved = new AtomicReference<ScheduleSolver.Result>();
        Function<SolverCommand, SolverObservation> runSolver = command -> {
            if (command == null || !"SOLVE".equals(command.action())) {
                throw new ApiException(50301, "排班 Agent 返回了无效的求解动作");
            }
            ScheduleSolver.Result result = ScheduleSolver.solve(weekStart, candidateDoctorIds, rules);
            solved.set(result);
            return new SolverObservation(result.issues().isEmpty(), result.slots().size(), result.issues());
        };
        var callback = FunctionToolCallback.builder(TOOL_NAME, runSolver)
                .description("使用服务端校验后的原始规则运行周排班求解器。不得修改任何约束。")
                .inputType(SolverCommand.class).build();

        AssistantMessage request = model.chat(List.of(system, user), callback, true);
        AssistantMessage.ToolCall call = onlyCall(request);
        SolverCommand command = decode(call.arguments(), SolverCommand.class);
        SolverObservation observation = runSolver.apply(command);
        ScheduleSolver.Result result = solved.get();
        if (result == null) {
            throw new ApiException(50301, "排班 Agent 未运行求解器");
        }

        String summary = summarize(system, user, request, call, observation);
        return new Plan(result.slots(), result.issues(), summary);
    }

    private String summarize(Message system, Message user, AssistantMessage request,
                             AssistantMessage.ToolCall call, SolverObservation observation) {
        String toolResult = encode(observation);
        var messages = List.<Message>of(system, user, request, new ToolResponseMessage(List.of(
                new ToolResponseMessage.ToolResponse(call.id(), TOOL_NAME, toolResult))));
        try {
            AssistantMessage answer = model.chat(messages, null, false);
            String summary = answer.getText();
            if (summary != null && !summary.isBlank()) {
                return summary.strip();
            }
        } catch (ApiException ignored) {
            // A deterministic result remains usable if the optional summary call is unavailable.
        }
        if (observation.feasible()) {
            return "已生成 " + observation.assignmentCount() + " 个班次的排班草稿，请核对后再发布。";
        }
        return "当前规则无法生成排班，请根据冲突提示调整规则后重试。";
    }

    private AssistantMessage.ToolCall onlyCall(AssistantMessage answer) {
        if (answer.getToolCalls() == null || answer.getToolCalls().size() != 1
                || !TOOL_NAME.equals(answer.getToolCalls().get(0).name())) {
            throw new ApiException(50301, "排班 Agent 未返回唯一的求解工具调用，请重试");
        }
        return answer.getToolCalls().get(0);
    }

    private <T> T decode(String value, Class<T> type) {
        try {
            T result = json.readValue(value, type);
            if (result != null) {
                return result;
            }
        } catch (JsonProcessingException | IllegalArgumentException error) {
            throw new ApiException(50301, "排班 Agent 工具参数无法读取，请重试");
        }
        throw new ApiException(50301, "排班 Agent 工具参数为空，请重试");
    }

    private String encode(Object value) {
        try {
            return json.writeValueAsString(value);
        } catch (JsonProcessingException error) {
            throw new ApiException(50001, "无法读取排班 Agent 数据");
        }
    }
}
