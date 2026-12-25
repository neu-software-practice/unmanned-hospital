package com.neusoft.triage.schedule;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.neusoft.triage.ApiException;
import com.neusoft.triage.agent.SchedulePlanningAgent;
import com.neusoft.triage.agent.ScheduleRuleInterpreter;
import com.neusoft.triage.agent.ScheduleRuleInterpreter.Doctor;
import com.neusoft.triage.schedule.ScheduleRules.Assignment;
import com.neusoft.triage.schedule.ScheduleRules.SlotRef;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.Clock;
import java.time.DayOfWeek;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.Optional;
import java.util.Set;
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
                    Integer revision, List<Doctor> doctors, List<Assignment> lockedAssignments) {
        Generate(LocalDate weekStart, String department, List<String> candidateDoctorIds, String ruleText,
                 Integer revision, List<Doctor> doctors) {
            this(weekStart, department, candidateDoctorIds, ruleText, revision, doctors, List.of());
        }
    }
    record Edit(LocalDate weekStart, String department, Integer revision, List<Assignment> slots,
                List<Assignment> lockedAssignments) {
        Edit(LocalDate weekStart, String department, Integer revision, List<Assignment> slots) {
            this(weekStart, department, revision, slots, null);
        }
    }
    record Publish(LocalDate weekStart, String department, Integer revision) {}
    record Restore(LocalDate weekStart, String department, Integer sourceRevision, Integer revision) {}
    record Reply(Schedule schedule, List<String> issues, String agentSummary) {
        static Reply success(Schedule schedule) { return new Reply(schedule, List.of(), null); }
        static Reply success(Schedule schedule, String summary) { return new Reply(schedule, List.of(), summary); }
        static Reply problems(List<String> issues) { return new Reply(null, issues, null); }
        static Reply problems(List<String> issues, String summary) { return new Reply(null, issues, summary); }
    }
    record Overview(List<Schedule> schedules, List<String> issues) {}
    record RevisionItem(int revision, String status, long createdAtMs, String createdBy) {}
    record RevisionOverview(List<RevisionItem> revisions) {}
    record Changed(Assignment before, Assignment after) {}
    record RevisionDiff(int fromRevision, int toRevision, List<Assignment> added,
                        List<Assignment> removed, List<Changed> changed) {}
    record Schedule(LocalDate weekStart, String department, int revision, String status, Long publishedAtMs,
                    String ruleText, List<Doctor> doctors, List<Assignment> slots,
                    List<Assignment> lockedAssignments) {}

    private record Key(LocalDate weekStart, String department) {}
    private record AssignmentKey(String doctorId, LocalDate date, String timeSlot) {}
    private record Content(String ruleText, List<Doctor> doctors, ScheduleRules rules,
                           List<Assignment> lockedAssignments, List<Assignment> slots) {}
    private record Revision(Key key, int revision, long createdAtMs, String createdBy,
                            Long publishedAtMs, Content content) {
        Schedule view() {
            return new Schedule(key.weekStart(), key.department(), revision,
                    publishedAtMs == null ? "DRAFT" : "PUBLISHED", publishedAtMs,
                    content.ruleText(), content.doctors(), content.slots(),
                    content.lockedAssignments() == null ? List.of() : content.lockedAssignments());
        }
    }
    private record Plan(Key key, int revision, Long publishedAtMs, Content content) {
        Schedule view() {
            return new Schedule(key.weekStart(), key.department(), revision, publishedAtMs == null ? "DRAFT" : "PUBLISHED",
                    publishedAtMs, content.ruleText(), content.doctors(), content.slots(),
                    content.lockedAssignments() == null ? List.of() : content.lockedAssignments());
        }
    }

    private final JdbcClient jdbc;
    private final ObjectMapper json;
    private final ScheduleRuleInterpreter interpreter;
    private final SchedulePlanningAgent planner;
    private final SchedulePublisher publisher;
    private final TransactionTemplate transactions;

    ScheduleService(JdbcClient jdbc, ObjectMapper json, ScheduleRuleInterpreter interpreter,
                    SchedulePlanningAgent planner, SchedulePublisher publisher,
                    PlatformTransactionManager transactionManager) {
        this.jdbc = jdbc;
        this.json = json;
        this.interpreter = interpreter;
        this.planner = planner;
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

    RevisionOverview revisions(LocalDate weekStart, String department) {
        var key = key(weekStart, department);
        var items = jdbc.sql("""
                SELECT revision, published_at_ms, created_at_ms, created_by
                  FROM ai_triage_weekly_schedule_revisions
                 WHERE week_start = :week AND department = :department
                 ORDER BY revision DESC
                """).param("week", key.weekStart()).param("department", key.department())
                .query((row, index) -> new RevisionItem(row.getInt("revision"),
                        row.getObject("published_at_ms", Long.class) == null ? "DRAFT" : "PUBLISHED",
                        row.getLong("created_at_ms"), row.getString("created_by"))).list();
        return new RevisionOverview(items);
    }

    Schedule revision(LocalDate weekStart, String department, int revision) {
        var key = key(weekStart, department);
        return findRevision(key, revision).map(Revision::view).orElseThrow(() -> new ApiException(40401, "未找到该排班版本"));
    }

    RevisionDiff diff(LocalDate weekStart, String department, int fromRevision, int toRevision) {
        if (fromRevision < 1 || toRevision < 1 || fromRevision == toRevision) {
            throw new ApiException(40001, "请选择两个不同的有效排班版本");
        }
        var key = key(weekStart, department);
        var before = findRevision(key, fromRevision).orElseThrow(() -> new ApiException(40401, "未找到要比较的旧版本"));
        var after = findRevision(key, toRevision).orElseThrow(() -> new ApiException(40401, "未找到要比较的新版本"));
        var beforeByKey = assignmentMap(before.content().slots());
        var afterByKey = assignmentMap(after.content().slots());
        var added = new ArrayList<Assignment>();
        var removed = new ArrayList<Assignment>();
        var changed = new ArrayList<Changed>();
        for (var entry : beforeByKey.entrySet()) {
            Assignment replacement = afterByKey.get(entry.getKey());
            if (replacement == null) {
                removed.add(entry.getValue());
            } else if (!replacement.equals(entry.getValue())) {
                changed.add(new Changed(entry.getValue(), replacement));
            }
        }
        for (var entry : afterByKey.entrySet()) {
            if (!beforeByKey.containsKey(entry.getKey())) {
                added.add(entry.getValue());
            }
        }
        return new RevisionDiff(fromRevision, toRevision, sorted(added), sorted(removed), changed);
    }

    Reply generate(String adminId, Generate request) {
        var key = key(request.weekStart(), request.department());
        ensureWritableWeek(key.weekStart());
        validateCandidates(request.candidateDoctorIds(), request.doctors());
        if (request.ruleText() == null || request.ruleText().isBlank() || request.ruleText().length() > 2000) {
            throw new ApiException(40001, "请输入不超过 2000 字的排班规则");
        }
        assertDraftVersion(find(key, false).orElse(null), request.revision());
        var interpreted = interpreter.interpret(key.weekStart(), key.department(), request.doctors(), request.ruleText().strip());
        if (!interpreted.issues().isEmpty()) {
            return Reply.problems(interpreted.issues());
        }
        List<Assignment> locked = request.lockedAssignments() == null ? List.of() : request.lockedAssignments();
        var lockIssues = validateLocks(key.weekStart(), request.candidateDoctorIds(), interpreted.rules(), locked);
        if (!lockIssues.isEmpty()) {
            return Reply.problems(lockIssues);
        }
        ScheduleRules solveRules = withLocks(interpreted.rules(), locked);
        var plan = planner.plan(key.weekStart(), key.department(), request.candidateDoctorIds(), solveRules);
        if (!plan.issues().isEmpty()) {
            return Reply.problems(plan.issues(), plan.summary());
        }
        var pastIssues = pastSlots(plan.slots());
        if (!pastIssues.isEmpty()) {
            return Reply.problems(pastIssues, plan.summary());
        }
        var content = new Content(request.ruleText().strip(), request.doctors(), interpreted.rules(),
                List.copyOf(locked), plan.slots());
        try {
            return transactions.execute(status -> saveGenerated(adminId, key, request.revision(), content, plan.summary()));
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
            List<Assignment> locks = request.lockedAssignments() == null
                    ? normalizedLocks(content.lockedAssignments()) : request.lockedAssignments();
            var lockIssues = validateLocks(key.weekStart(), content.doctors().stream().map(Doctor::doctorId).toList(),
                    content.rules(), locks);
            if (!lockIssues.isEmpty()) {
                return Reply.problems(lockIssues);
            }
            ScheduleRules editRules = withLocks(content.rules(), locks);
            var issues = ScheduleSolver.validate(key.weekStart(), content.doctors().stream().map(Doctor::doctorId).toList(),
                    editRules, request.slots());
            if (issues.isEmpty()) {
                issues = validateLockedPresent(locks, request.slots());
            }
            if (issues.isEmpty()) {
                issues = pastSlots(request.slots());
            }
            if (!issues.isEmpty()) {
                return Reply.problems(issues);
            }
            return Reply.success(saveDraft(adminId, key, existing,
                    new Content(content.ruleText(), content.doctors(), content.rules(), List.copyOf(locks), request.slots())));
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
            jdbc.sql("""
                    UPDATE ai_triage_weekly_schedule_revisions
                       SET published_at_ms = :published
                     WHERE week_start = :week AND department = :department AND revision = :revision
                    """).param("published", publishedAt).param("week", key.weekStart())
                    .param("department", key.department()).param("revision", existing.revision()).update();
            return Reply.success(new Plan(key, existing.revision(), publishedAt, content).view());
        });
    }

    Reply restore(String adminId, Restore request) {
        var key = key(request.weekStart(), request.department());
        requireRevision(request.revision());
        if (request.sourceRevision() == null || request.sourceRevision() < 1) {
            throw new ApiException(40001, "请选择要恢复的排班版本");
        }
        return transactions.execute(status -> {
            var existing = requirePlan(key);
            assertDraftVersion(existing, request.revision());
            var source = findRevision(key, request.sourceRevision())
                    .orElseThrow(() -> new ApiException(40401, "未找到要恢复的排班版本"));
            var content = source.content();
            var doctors = content.doctors().stream().map(Doctor::doctorId).toList();
            ScheduleRules restoreRules = withLocks(content.rules(), normalizedLocks(content.lockedAssignments()));
            var issues = ScheduleSolver.validate(key.weekStart(), doctors, restoreRules, content.slots());
            if (issues.isEmpty()) {
                issues = validateLockedPresent(normalizedLocks(content.lockedAssignments()), content.slots());
            }
            if (issues.isEmpty()) {
                issues = pastSlots(content.slots());
            }
            if (!issues.isEmpty()) {
                return Reply.problems(issues);
            }
            return Reply.success(saveDraft(adminId, key, existing, content));
        });
    }

    private Reply saveGenerated(String adminId, Key key, Integer revision, Content content, String summary) {
        var existing = find(key, true).orElse(null);
        assertDraftVersion(existing, revision);
        return Reply.success(saveDraft(adminId, key, existing, content), summary);
    }

    private Schedule saveDraft(String adminId, Key key, Plan prior, Content content) {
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
        jdbc.sql("""
                INSERT INTO ai_triage_weekly_schedule_revisions
                    (week_start, department, revision, body, created_by, created_at_ms)
                VALUES (:week, :department, :revision, :body, :admin, :created)
                """).param("week", key.weekStart()).param("department", key.department())
                .param("revision", revision).param("body", encode(content)).param("admin", adminId)
                .param("created", CLOCK.millis()).update();
        return new Plan(key, revision, null, content).view();
    }

    private Plan requirePlan(Key key) {
        return find(key, true).orElseThrow(() -> new ApiException(40401, "本周该科室还没有排班草稿"));
    }

    private Optional<Plan> find(Key key, boolean lock) {
        return jdbc.sql(READ_PLAN + " AND department = :department" + (lock ? " FOR UPDATE" : ""))
                .param("week", key.weekStart()).param("department", key.department()).query(this::mapPlan).optional();
    }

    private Optional<Revision> findRevision(Key key, int revision) {
        return jdbc.sql("""
                SELECT week_start, department, revision, body, created_by, created_at_ms, published_at_ms
                  FROM ai_triage_weekly_schedule_revisions
                 WHERE week_start = :week AND department = :department AND revision = :revision
                """).param("week", key.weekStart()).param("department", key.department()).param("revision", revision)
                .query(this::mapRevision).optional();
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

    private Revision mapRevision(ResultSet row, int index) throws SQLException {
        try {
            var key = new Key(row.getObject("week_start", LocalDate.class), row.getString("department"));
            Content content = json.readValue(row.getString("body"), Content.class);
            if (content.lockedAssignments() == null) {
                content = new Content(content.ruleText(), content.doctors(), content.rules(), List.of(), content.slots());
            }
            return new Revision(key, row.getInt("revision"), row.getLong("created_at_ms"),
                    row.getString("created_by"), row.getObject("published_at_ms", Long.class), content);
        } catch (JsonProcessingException error) {
            throw new ApiException(50001, "排班历史记录无法读取");
        }
    }

    private String encode(Content content) {
        try {
            return json.writeValueAsString(content);
        } catch (JsonProcessingException error) {
            throw new ApiException(50001, "排班记录无法保存");
        }
    }

    private static ScheduleRules withLocks(ScheduleRules rules, List<Assignment> lockedAssignments) {
        if (rules == null) {
            return null;
        }
        var fixed = new LinkedHashSet<>(rules.fixed() == null ? List.<SlotRef>of() : rules.fixed());
        for (Assignment assignment : normalizedLocks(lockedAssignments)) {
            fixed.add(new SlotRef(assignment.doctorId(), assignment.date(), assignment.timeSlot()));
        }
        return new ScheduleRules(List.copyOf(fixed), rules.unavailable(), rules.coverage(),
                rules.maxShiftsPerDoctor(), rules.capacity(), rules.preferences(),
                rules.maxConsecutiveDays(), rules.minRestDaysPerWeek(), rules.doctorCapacities());
    }

    private static List<Assignment> normalizedLocks(List<Assignment> lockedAssignments) {
        return lockedAssignments == null ? List.of() : lockedAssignments;
    }

    private static List<String> validateLocks(LocalDate weekStart, List<String> candidateDoctorIds,
                                              ScheduleRules rules, List<Assignment> lockedAssignments) {
        if (lockedAssignments.size() > 14 * DOCTOR_LIMIT) {
            return List.of("锁定班次超过本周可安排班次数");
        }
        var candidates = new HashSet<>(candidateDoctorIds);
        var seen = new HashSet<AssignmentKey>();
        var issues = new ArrayList<String>();
        for (Assignment assignment : lockedAssignments) {
            if (assignment == null || assignment.doctorId() == null || assignment.date() == null
                    || assignment.timeSlot() == null) {
                issues.add("锁定班次缺少医生、日期或时段");
                continue;
            }
            var key = new AssignmentKey(assignment.doctorId(), assignment.date(), assignment.timeSlot());
            if (!candidates.contains(assignment.doctorId()) || assignment.date().isBefore(weekStart)
                    || !assignment.date().isBefore(weekStart.plusDays(7))
                    || (!"AM".equals(assignment.timeSlot()) && !"PM".equals(assignment.timeSlot()))) {
                issues.add("锁定班次必须属于本周和已选医生：" + assignment.doctorId() + " " + assignment.date());
                continue;
            }
            if (!seen.add(key)) {
                issues.add("锁定班次重复：" + assignment.doctorId() + " " + assignment.date() + " " + assignment.timeSlot());
            }
            if (assignment.capacity() < 1 || assignment.capacity() > 10_000) {
                issues.add("锁定班次号源数须在 1 至 10000 之间：" + assignment.doctorId() + " " + assignment.date());
            }
            Integer expectedCapacity = rules == null ? null : rules.capacityFor(assignment.doctorId());
            if (expectedCapacity != null && assignment.capacity() != expectedCapacity) {
                issues.add("锁定班次号源数与本次规则不一致：" + assignment.doctorId() + " " + assignment.date());
            }
        }
        return List.copyOf(issues);
    }

    private static List<String> validateLockedPresent(List<Assignment> lockedAssignments, List<Assignment> slots) {
        var actual = new HashSet<>(slots);
        return normalizedLocks(lockedAssignments).stream().filter(assignment -> !actual.contains(assignment))
                .map(assignment -> "锁定班次必须保持医生、日期、时段和号源数不变：" + assignment.doctorId()
                        + " " + assignment.date() + " " + assignment.timeSlot()).toList();
    }

    private static Map<AssignmentKey, Assignment> assignmentMap(List<Assignment> assignments) {
        var result = new HashMap<AssignmentKey, Assignment>();
        for (Assignment assignment : assignments) {
            result.put(new AssignmentKey(assignment.doctorId(), assignment.date(), assignment.timeSlot()), assignment);
        }
        return result;
    }

    private static List<Assignment> sorted(List<Assignment> assignments) {
        return assignments.stream().sorted(Comparator.comparing(Assignment::date)
                .thenComparing(Assignment::timeSlot).thenComparing(Assignment::doctorId)).toList();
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
