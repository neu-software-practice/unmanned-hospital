package com.neusoft.triage.schedule;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.neusoft.triage.ApiException;
import com.neusoft.triage.agent.ScheduleRuleInterpreter;
import com.neusoft.triage.agent.ScheduleRuleInterpreter.Doctor;
import com.neusoft.triage.schedule.ScheduleRules.Assignment;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.Clock;
import java.time.DayOfWeek;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.HashSet;
import java.util.List;
import java.util.Objects;
import java.util.Optional;
import java.util.regex.Pattern;
import org.springframework.dao.DuplicateKeyException;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.PlatformTransactionManager;
import org.springframework.transaction.TransactionDefinition;
import org.springframework.transaction.support.TransactionTemplate;

@Service
class ScheduleService {
    private static final Clock CLOCK = Clock.system(ZoneId.of("Asia/Shanghai"));
    private static final int DOCTOR_LIMIT = 40;
    private static final Pattern DOCTOR_ID = Pattern.compile("DOC_[A-Za-z0-9_-]{1,60}");
    private static final String READ_PLAN = """
            SELECT week_start, department, revision, body, published_at_ms FROM ai_triage_weekly_schedules
             WHERE week_start = :week
            """;

    record Generate(LocalDate weekStart, String department, List<String> candidateDoctorIds, String ruleText,
                    Integer revision, List<Doctor> doctors) {}
    record Edit(LocalDate weekStart, String department, Integer revision, List<Assignment> slots) {}
    record Publish(LocalDate weekStart, String department, Integer revision) {}
    record Reply(Schedule schedule, List<String> issues) {
        static Reply success(Schedule schedule) { return new Reply(schedule, List.of()); }
        static Reply problems(List<String> issues) { return new Reply(null, issues); }
    }
    record Overview(List<Schedule> schedules, List<String> issues) {}
    record Schedule(LocalDate weekStart, String department, int revision, String status, Long publishedAtMs,
                    String ruleText, List<Doctor> doctors, List<Assignment> slots) {}

    private record Key(LocalDate weekStart, String department) {}
    private record Content(String ruleText, List<Doctor> doctors, ScheduleRules rules, List<Assignment> slots) {}
    private record Plan(Key key, int revision, Long publishedAtMs, Content content) {
        Schedule view() {
            return new Schedule(key.weekStart(), key.department(), revision, publishedAtMs == null ? "DRAFT" : "PUBLISHED",
                    publishedAtMs, content.ruleText(), content.doctors(), content.slots());
        }
    }

    private final JdbcClient jdbc;
    private final ObjectMapper json;
    private final ScheduleRuleInterpreter interpreter;
    private final SchedulePublisher publisher;
    private final TransactionTemplate transactions;

    ScheduleService(JdbcClient jdbc, ObjectMapper json, ScheduleRuleInterpreter interpreter,
                    SchedulePublisher publisher, PlatformTransactionManager transactionManager) {
        this.jdbc = jdbc;
        this.json = json;
        this.interpreter = interpreter;
        this.publisher = publisher;
        transactions = new TransactionTemplate(transactionManager);
        transactions.setIsolationLevel(TransactionDefinition.ISOLATION_READ_COMMITTED);
    }

    Object query(LocalDate weekStart, String department) {
        if (department != null) {
            return Reply.success(find(key(weekStart, department), false).map(Plan::view).orElse(null));
        }
        checkWeek(weekStart);
        var plans = jdbc.sql(READ_PLAN + " ORDER BY department")
                .param("week", weekStart).query(this::mapPlan).list();
        return new Overview(plans.stream().map(Plan::view).toList(), List.of());
    }

    Reply generate(String adminId, Generate request) {
        var key = key(request.weekStart(), request.department());
        ensureWritableWeek(key.weekStart());
        validateCandidates(request.candidateDoctorIds(), request.doctors());
        if (request.ruleText() == null || request.ruleText().isBlank() || request.ruleText().length() > 2000) {
            throw new ApiException(40001, "请输入不超过 2000 字的排班规则");
        }
        assertDraftVersion(find(key, false).orElse(null), request.revision());
        var interpreted = interpreter.interpret(key.weekStart(), request.doctors(), request.ruleText().strip());
        if (!interpreted.issues().isEmpty()) {
            return Reply.problems(interpreted.issues());
        }
        var result = ScheduleSolver.solve(key.weekStart(), request.candidateDoctorIds(), interpreted.rules());
        if (!result.issues().isEmpty()) {
            return Reply.problems(result.issues());
        }
        var pastIssues = pastSlots(result.slots());
        if (!pastIssues.isEmpty()) {
            return Reply.problems(pastIssues);
        }
        var content = new Content(request.ruleText().strip(), request.doctors(), interpreted.rules(), result.slots());
        try {
            return transactions.execute(status -> saveGenerated(adminId, key, request.revision(), content));
        } catch (DuplicateKeyException error) {
            throw new ApiException(40901, "本周排班已有新版本，请刷新后重试");
        }
    }

    Reply edit(String adminId, Edit request) {
        var key = key(request.weekStart(), request.department());
        ensureWritableWeek(key.weekStart());
        requireRevision(request.revision());
        if (request.slots() == null || request.slots().size() > 14 * DOCTOR_LIMIT) {
            throw new ApiException(40001, "请提交有效班次");
        }
        return transactions.execute(status -> {
            var existing = requirePlan(key);
            assertDraftVersion(existing, request.revision());
            var content = existing.content();
            var issues = ScheduleSolver.validate(key.weekStart(), content.doctors().stream().map(Doctor::doctorId).toList(),
                    content.rules(), request.slots());
            if (issues.isEmpty()) {
                issues = pastSlots(request.slots());
            }
            if (!issues.isEmpty()) {
                return Reply.problems(issues);
            }
            return saveDraft(adminId, key, existing, new Content(content.ruleText(), content.doctors(), content.rules(), request.slots()));
        });
    }

    Reply publish(String adminId, Publish request) {
        var key = key(request.weekStart(), request.department());
        requireRevision(request.revision());
        return transactions.execute(status -> {
            var existing = requirePlan(key);
            if (existing.publishedAtMs() != null && existing.revision() == request.revision()) {
                return Reply.success(existing.view());
            }
            assertDraftVersion(existing, request.revision());
            ensureWritableWeek(key.weekStart());
            var content = existing.content();
            var issues = pastSlots(content.slots());
            if (!issues.isEmpty()) {
                return Reply.problems(issues);
            }
            publisher.publish(key.weekStart(), key.department(), LocalDate.now(CLOCK), content.doctors(), content.slots());
            long publishedAt = CLOCK.millis();
            jdbc.sql("""
                    UPDATE ai_triage_weekly_schedules SET published_at_ms = :published, updated_by = :admin
                     WHERE week_start = :week AND department = :department
                    """).param("published", publishedAt).param("admin", adminId)
                    .param("week", key.weekStart()).param("department", key.department()).update();
            return Reply.success(new Plan(key, existing.revision(), publishedAt, content).view());
        });
    }

    private Reply saveGenerated(String adminId, Key key, Integer revision, Content content) {
        var existing = find(key, true).orElse(null);
        assertDraftVersion(existing, revision);
        return saveDraft(adminId, key, existing, content);
    }

    private Reply saveDraft(String adminId, Key key, Plan prior, Content content) {
        int revision = prior == null ? 1 : prior.revision() + 1;
        String sql = prior == null ? """
                INSERT INTO ai_triage_weekly_schedules (week_start, department, revision, body, updated_by)
                VALUES (:week, :department, :revision, :body, :admin)
                """ : """
                UPDATE ai_triage_weekly_schedules SET revision = :revision, body = :body, updated_by = :admin
                 WHERE week_start = :week AND department = :department
                """;
        jdbc.sql(sql).param("week", key.weekStart()).param("department", key.department())
                .param("revision", revision).param("body", encode(content)).param("admin", adminId).update();
        return Reply.success(new Plan(key, revision, null, content).view());
    }

    private Plan requirePlan(Key key) {
        return find(key, true).orElseThrow(() -> new ApiException(40401, "本周该科室还没有排班草稿"));
    }

    private Optional<Plan> find(Key key, boolean lock) {
        return jdbc.sql(READ_PLAN + " AND department = :department" + (lock ? " FOR UPDATE" : ""))
                .param("week", key.weekStart()).param("department", key.department()).query(this::mapPlan).optional();
    }

    private Plan mapPlan(ResultSet row, int index) throws SQLException {
        try {
            var key = new Key(row.getObject("week_start", LocalDate.class), row.getString("department"));
            return new Plan(key, row.getInt("revision"), row.getObject("published_at_ms", Long.class),
                    json.readValue(row.getString("body"), Content.class));
        } catch (JsonProcessingException error) {
            throw new ApiException(50001, "排班记录无法读取");
        }
    }

    private String encode(Content content) {
        try {
            return json.writeValueAsString(content);
        } catch (JsonProcessingException error) {
            throw new ApiException(50001, "排班记录无法保存");
        }
    }

    private static void assertDraftVersion(Plan existing, Integer expected) {
        if (existing != null && existing.publishedAtMs() != null) {
            throw new ApiException(40901, "本周排班已发布");
        }
        if (!Objects.equals(existing == null ? null : existing.revision(), expected)) {
            throw new ApiException(40901, "排班草稿版本已变化，请刷新后重试");
        }
    }

    private static void requireRevision(Integer revision) {
        if (revision == null || revision < 1) {
            throw new ApiException(40001, "请选择排班草稿版本");
        }
    }

    private static Key key(LocalDate weekStart, String department) {
        checkWeek(weekStart);
        if (department == null || department.isBlank() || department.length() > 100) {
            throw new ApiException(40001, "请选择科室");
        }
        return new Key(weekStart, department.strip());
    }

    private static void checkWeek(LocalDate weekStart) {
        if (weekStart == null || weekStart.getDayOfWeek() != DayOfWeek.MONDAY) {
            throw new ApiException(40001, "请选择以周一开始的日期");
        }
    }

    private static void ensureWritableWeek(LocalDate weekStart) {
        LocalDate today = LocalDate.now(CLOCK);
        if (weekStart.plusDays(6).isBefore(today) || weekStart.plusDays(6).isAfter(today.plusDays(60))) {
            throw new ApiException(40001, "请选择本周或未来 60 天内完整的一周");
        }
    }

    private static List<String> pastSlots(List<Assignment> slots) {
        LocalDate today = LocalDate.now(CLOCK);
        return slots.stream().filter(slot -> slot.date().isBefore(today)).map(Assignment::date).distinct().sorted()
                .map(date -> date + " 已过期，请从规则和草稿中移除该日的出诊要求").toList();
    }

    private static void validateCandidates(List<String> ids, List<Doctor> doctors) {
        if (ids == null || ids.isEmpty() || ids.size() > DOCTOR_LIMIT || doctors == null || doctors.size() != ids.size()) {
            throw new ApiException(40001, "请选择 1 至 40 位本部门医生");
        }
        var remaining = new HashSet<>(ids);
        for (Doctor doctor : doctors) {
            if (doctor == null || doctor.doctorId() == null || !DOCTOR_ID.matcher(doctor.doctorId()).matches()
                    || doctor.name() == null || doctor.name().isBlank() || doctor.name().length() > 100
                    || !remaining.remove(doctor.doctorId())) {
                throw new ApiException(40001, "候选医生需要来自统一医生目录");
            }
        }
        if (!remaining.isEmpty()) {
            throw new ApiException(40001, "候选医生需要来自统一医生目录");
        }
    }
}
