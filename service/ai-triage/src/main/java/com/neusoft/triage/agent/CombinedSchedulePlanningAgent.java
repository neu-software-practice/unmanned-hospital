package com.neusoft.triage.agent;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.neusoft.triage.ApiException;
import com.neusoft.triage.agent.ScheduleRuleInterpreter.Doctor;
import com.neusoft.triage.schedule.JointScheduleSolver;
import com.neusoft.triage.schedule.ScheduleRules;
import com.neusoft.triage.schedule.ScheduleRules.Preference;
import java.time.LocalDate;
import java.util.List;
import java.util.Map;
import java.util.function.Function;
import org.springframework.ai.chat.messages.AssistantMessage;
import org.springframework.ai.chat.messages.Message;
import org.springframework.ai.chat.messages.SystemMessage;
import org.springframework.ai.chat.messages.ToolResponseMessage;
import org.springframework.ai.chat.messages.UserMessage;
import org.springframework.ai.tool.function.FunctionToolCallback;
import org.springframework.stereotype.Component;

@Component
public class CombinedSchedulePlanningAgent {
    private static final String TOOL_NAME = "solve_joint_weekly_schedule";

    public record DepartmentInput(String department, List<String> candidateDoctorIds,
                                  List<Doctor> doctors, ScheduleRules rules) {}
    public record GlobalConstraints(Integer maxShiftsPerDoctor, Integer maxConsecutiveDays,
                                    Integer minRestDaysPerWeek, List<Preference> preferences,
                                    Map<String, Integer> historicalDoctorLoads) {
        public GlobalConstraints(Integer maxShiftsPerDoctor, Integer maxConsecutiveDays,
                                 Integer minRestDaysPerWeek, List<Preference> preferences) {
            this(maxShiftsPerDoctor, maxConsecutiveDays, minRestDaysPerWeek, preferences, Map.of());
        }
    }
    public record Plan(List<JointScheduleSolver.DepartmentAssignment> slots, List<String> issues, String summary) {}
    private record Context(LocalDate weekStart, List<DepartmentInput> departments,
                           GlobalConstraints constraints, List<JointScheduleSolver.DepartmentAssignment> lockedAssignments) {}
    private record SolverCommand(String action) {}
    private record SolverObservation(boolean feasible, int assignmentCount, List<String> issues) {}

    private final TriageChatModel model;
    private final ObjectMapper json;

    CombinedSchedulePlanningAgent(TriageChatModel model, ObjectMapper json) {
        this.model = model;
        this.json = json;
    }

    public Plan plan(LocalDate weekStart, List<DepartmentInput> departments, GlobalConstraints constraints,
                     List<JointScheduleSolver.DepartmentAssignment> lockedAssignments) {
        String context = encode(new Context(weekStart, departments, constraints, lockedAssignments));
        var system = new SystemMessage("""
                You are a constrained multi-department clinic scheduling assistant. The server has validated the
                department doctor directories and hard rest limits. You must call solve_joint_weekly_schedule once
                with action SOLVE. It runs the deterministic CP-SAT solver over the original immutable constraints.
                Never change departments, candidate doctors, fixed shifts, unavailable shifts, minimum coverage,
                capacity, max consecutive work days, minimum rest days, or locked shifts. Explain the result or
                conflict in concise Chinese. Do not state that the draft is published.
                """);
        var user = new UserMessage("联合排班上下文 JSON：" + context);
        Function<SolverCommand, JointScheduleSolver.Result> runSolver = command -> {
            if (command == null || !"SOLVE".equals(command.action())) {
                throw new ApiException(50301, "联合排班 Agent 返回了无效的求解动作");
            }
            var requests = departments.stream().map(department -> new JointScheduleSolver.DepartmentRequest(
                    department.department(), department.candidateDoctorIds(), department.doctors(), department.rules())).toList();
            var global = new JointScheduleSolver.GlobalConstraints(constraints.maxShiftsPerDoctor(),
                    constraints.maxConsecutiveDays(), constraints.minRestDaysPerWeek(), constraints.preferences(),
                    constraints.historicalDoctorLoads());
            return JointScheduleSolver.solve(weekStart, requests, global, lockedAssignments);
        };
        var callback = FunctionToolCallback.builder(TOOL_NAME, runSolver)
                .description("Run deterministic joint CP-SAT scheduling with the server-validated hard constraints and soft preferences unchanged.")
                .inputType(SolverCommand.class).build();
        AssistantMessage request = model.scheduleChat(List.of(system, user), callback, true);
        if (request.getToolCalls() == null || request.getToolCalls().size() != 1
                || !TOOL_NAME.equals(request.getToolCalls().get(0).name())) {
            throw new ApiException(50301, "联合排班 Agent 未返回有效求解工具调用");
        }
        var call = request.getToolCalls().get(0);
        SolverCommand command = decode(call.arguments());
        JointScheduleSolver.Result result = runSolver.apply(command);
        var observation = new SolverObservation(result.issues().isEmpty(), result.slots().size(), result.issues());
        return new Plan(result.slots(), result.issues(), summarize(system, user, request, call, observation));
    }

    private String summarize(Message system, Message user, AssistantMessage request,
                             AssistantMessage.ToolCall call, SolverObservation observation) {
        var response = new ToolResponseMessage(List.of(new ToolResponseMessage.ToolResponse(
                call.id(), TOOL_NAME, encode(observation))));
        try {
            AssistantMessage answer = model.scheduleChat(List.of(system, user, request, response), null, false);
            if (answer.getText() != null && !answer.getText().isBlank()) {
                return answer.getText().strip();
            }
        } catch (ApiException ignored) {
            // The deterministic solver response remains available without a natural-language summary.
        }
        return observation.feasible() ? "已生成联合排班草稿，请核对跨科室班次和轮休后再发布。"
                : "请根据求解提示调整规则或候选医生后重试。";
    }

    private SolverCommand decode(String value) {
        try {
            SolverCommand command = json.readValue(value, SolverCommand.class);
            if (command != null) {
                return command;
            }
        } catch (JsonProcessingException error) {
            throw new ApiException(50301, "联合排班 Agent 工具参数无法读取");
        }
        throw new ApiException(50301, "联合排班 Agent 工具参数为空");
    }

    private String encode(Object value) {
        try {
            return json.writeValueAsString(value);
        } catch (JsonProcessingException error) {
            throw new ApiException(50001, "无法读取联合排班数据");
        }
    }
}
