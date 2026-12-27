package com.neusoft.triage.schedule;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.neusoft.triage.ApiException;
import com.neusoft.triage.agent.CombinedSchedulePlanningAgent;
import com.neusoft.triage.agent.CombinedScheduleRuleInterpreter;
import com.neusoft.triage.agent.ScheduleRuleInterpreter.Doctor;
import com.neusoft.triage.schedule.JointScheduleSolver.DepartmentAssignment;
import com.neusoft.triage.schedule.ScheduleRules.Assignment;
import com.neusoft.triage.schedule.ScheduleRules.Preference;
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
import java.util.LinkedHashMap;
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
class CombinedScheduleService {
    private static final Clock CLOCK = Clock.system(ZoneId.of("Asia/Shanghai"));
    private static final int DEPARTMENT_LIMIT = 20;
    private static final int DOCTOR_LIMIT = 40;
    private static final int DEFAULT_CAPACITY = 12;
    private static final Pattern DOCTOR_ID = Pattern.compile("DOC_[A-Za-z0-9_-]{1,60}");
    private static final String READ_PLAN = """
            SELECT week_start, plan_revision, body, updated_by, published_at_ms
              FROM ai_triage_combined_weekly_schedules WHERE week_start = :week
            """;

    record Department(String department, List<String> candidateDoctorIds, List<Doctor> doctors) {}
    record RestConstraints(Integer maxConsecutiveWorkDays, Integer minRestDaysPerWeek) {}
    record LockedAssignment(String department, String doctorId, LocalDate date, String timeSlot, int capacity) {
        DepartmentAssignment solverAssignment() {
            return new DepartmentAssignment(department, new Assignment(doctorId, date, timeSlot, capacity));
        }
    }
    record Generate(LocalDate weekStart, List<Department> departments, String ruleText, Integer planRevision,
                    List<LockedAssignment> lockedAssignments, RestConstraints restConstraints,
                    List<Preference> preferences, Boolean historyAware, Integer historyWeeks) {
        Generate(LocalDate weekStart, List<Department> departments, String ruleText, Integer planRevision,
                 List<LockedAssignment> lockedAssignments, RestConstraints restConstraints,
                 List<Preference> preferences) {
            this(weekStart, departments, ruleText, planRevision, lockedAssignments, restConstraints,
                    preferences, false, null);
        }
    }
    record Publish(LocalDate weekStart, Integer planRevision) {}
    record Split(LocalDate weekStart, Integer planRevision) {}
    record Reply(Plan plan, List<String> issues, String agentSummary) {
        static Reply success(Plan plan) { return new Reply(plan, List.of(), null); }
        static Reply success(Plan plan, String summary) { return new Reply(plan, List.of(), summary); }
        static Reply problems(List<String> issues) { return new Reply(null, issues, null); }
        static Reply problems(List<String> issues, String summary) { return new Reply(null, issues, summary); }
    }
    record Plan(LocalDate weekStart, int planRevision, String status, String ruleText,
                RestConstraints restConstraints, List<Preference> preferences,
                List<ScheduleService.Schedule> schedules) {}

    private record Key(LocalDate weekStart) {}
    private record DepartmentContent(String department, List<Doctor> doctors, ScheduleRules rules,
                                     List<Assignment> lockedAssignments, List<Assignment> slots,
                                     Integer baseDepartmentRevision) {}
    private record DepartmentBody(String ruleText, List<Doctor> doctors, ScheduleRules rules,
                                  List<Assignment> lockedAssignments, List<Assignment> slots) {}
    private record DepartmentCurrent(Integer revision, Long publishedAtMs) {}
    private record Content(LocalDate weekStart, String ruleText, List<DepartmentContent> departments,
                           CombinedSchedulePlanningAgent.GlobalConstraints constraints,
                           List<DepartmentAssignment> lockedAssignments, boolean split) {}
    private record StoredPlan(Key key, int planRevision, String updatedBy, Long publishedAtMs, Content content) {}

    private final JdbcClient jdbc;
    private final ObjectMapper json;
    private final CombinedScheduleRuleInterpreter interpreter;
    private final CombinedSchedulePlanningAgent planner;
    private final SchedulePublisher publisher;
    private final ScheduleHistoryService history;
    private final TransactionTemplate transactions;

    CombinedScheduleService(JdbcClient jdbc, ObjectMapper json, CombinedScheduleRuleInterpreter interpreter,
                            CombinedSchedulePlanningAgent planner, SchedulePublisher publisher,
                            ScheduleHistoryService history, PlatformTransactionManager transactionManager) {
        this.jdbc = jdbc;
        this.json = json;
        this.interpreter = interpreter;
        this.planner = planner;
        this.publisher = publisher;
        this.history = history;
        transactions = new TransactionTemplate(transactionManager);
        transactions.setIsolationLevel(TransactionDefinition.ISOLATION_READ_COMMITTED);
    }

    Reply query(LocalDate weekStart) {
        checkWeek(weekStart);
        return Reply.success(find(new Key(weekStart), false).map(this::view).orElse(null));
    }

    void requireWholePlanPublication(LocalDate weekStart, String department) {
        find(new Key(weekStart), false)
                .filter(plan -> plan.content().split())
                .filter(plan -> plan.content().departments().stream()
                        .anyMatch(item -> item.department().equals(department)))
                .ifPresent(plan -> {
                    throw new ApiException(40901, "该科室属于全院排班草稿，请返回全院总表统一发布");
                });
    }

    Reply generate(String adminId, Generate request) {
        checkWritableWeek(request.weekStart());
        validateRequest(request);
        StoredPlan current = find(new Key(request.weekStart()), false).orElse(null);
        assertVersion(current, request.planRevision());

        var input = request.departments().stream()
                .map(department -> new CombinedScheduleRuleInterpreter.DepartmentInput(department.department(), department.doctors()))
                .toList();
        var interpreted = interpreter.interpret(request.weekStart(), input, request.ruleText().strip());
        if (!interpreted.issues().isEmpty()) {
            return Reply.problems(interpreted.issues());
        }
        if (!interpreted.rulesByDepartment().keySet().equals(
                request.departments().stream().map(Department::department).collect(java.util.stream.Collectors.toSet()))) {
            return Reply.problems(List.of("模型返回的科室与所选科室不一致，请补充每个科室的出诊规则"));
        }

        var structuredPreferences = present(request.preferences());
        ScheduleHistoryService.Analysis historyAnalysis = Boolean.TRUE.equals(request.historyAware())
                ? history.analyze(request.weekStart(), request.historyWeeks()) : null;
        var departments = new ArrayList<CombinedSchedulePlanningAgent.DepartmentInput>();
        var baseRevisions = new HashMap<String, Integer>();
        for (Department department : request.departments()) {
            baseRevisions.put(department.department(), currentDepartmentRevision(request.weekStart(), department.department(), false));
            ScheduleRules parsed = interpreted.rulesByDepartment().get(department.department());
            if (historyAnalysis != null) {
                parsed = applyHistoricalDemand(department, parsed, historyAnalysis);
            }
            var mergedPreferences = new LinkedHashMap<String, Preference>();
            mergePreferences(mergedPreferences, parsed.preferences());
            mergePreferences(mergedPreferences, structuredPreferences);
            var rules = new ScheduleRules(parsed.fixed(), parsed.unavailable(), parsed.coverage(),
                    parsed.maxShiftsPerDoctor(), parsed.capacity() == null ? DEFAULT_CAPACITY : parsed.capacity(),
                    List.copyOf(mergedPreferences.values()),
                    parsed.maxConsecutiveDays(), parsed.minRestDaysPerWeek(), parsed.doctorCapacities());
            departments.add(new CombinedSchedulePlanningAgent.DepartmentInput(department.department(),
                    department.candidateDoctorIds(), department.doctors(), rules));
        }
        var locked = present(request.lockedAssignments()).stream().map(LockedAssignment::solverAssignment).toList();
        RestConstraints rest = request.restConstraints() == null ? new RestConstraints(null, null) : request.restConstraints();
        Integer maxShifts = departments.stream().map(item -> item.rules().maxShiftsPerDoctor())
                .filter(Objects::nonNull).min(Integer::compareTo).orElse(null);
        var global = new CombinedSchedulePlanningAgent.GlobalConstraints(maxShifts,
                rest.maxConsecutiveWorkDays(), rest.minRestDaysPerWeek(), structuredPreferences,
                historyAnalysis == null ? Map.of() : history.doctorAttendedLoads(historyAnalysis));
        var result = planner.plan(request.weekStart(), departments, global, locked);
        if (!result.issues().isEmpty()) {
            return Reply.problems(result.issues(), result.summary());
        }
        var past = result.slots().stream().map(DepartmentAssignment::assignment)
                .filter(slot -> slot.date().isBefore(LocalDate.now(CLOCK))).map(Assignment::date).distinct()
                .sorted().map(date -> date + " 已过期，请从联合规则中移除该日的出诊要求").toList();
        if (!past.isEmpty()) {
            return Reply.problems(past, result.summary());
        }
        String summary = result.summary();
        if (historyAnalysis != null) {
            summary = "已读取 " + historyAnalysis.historyWeeks() + " 周真实门诊记录（预约 "
                    + historyAnalysis.booked() + " 人、实际到诊 " + historyAnalysis.attended()
                    + " 人），将高峰需求和医生历史负载纳入求解。" + (summary == null ? "" : " " + summary);
        }
        Content content = content(request, departments, baseRevisions, global, locked, result.slots());
        try {
            String finalSummary = summary;
            return transactions.execute(status -> saveGenerated(adminId, request.planRevision(), content, finalSummary));
        } catch (DuplicateKeyException error) {
            throw new ApiException(40901, "联合排班计划已有新版本，请刷新后重试");
        }
    }

    private ScheduleRules applyHistoricalDemand(Department department, ScheduleRules rules,
                                                ScheduleHistoryService.Analysis analysis) {
        var coverage = new ArrayList<ScheduleRules.Coverage>();
        for (ScheduleRules.Coverage item : present(rules.coverage())) {
            Integer recommended = history.recommendedDoctors(analysis, department.department(), item.date(), item.timeSlot());
            int minimum = recommended == null ? item.minimumDoctors()
                    : Math.min(department.candidateDoctorIds().size(), Math.max(item.minimumDoctors(), recommended));
            coverage.add(new ScheduleRules.Coverage(item.date(), item.timeSlot(), minimum));
        }
        var preferences = new LinkedHashMap<String, Preference>();
        mergePreferences(preferences, rules.preferences());
        preferences.merge(ScheduleRules.BALANCE_WORKLOAD, new Preference(ScheduleRules.BALANCE_WORKLOAD, 8),
                (first, second) -> first.weight() >= second.weight() ? first : second);
        return new ScheduleRules(rules.fixed(), rules.unavailable(), List.copyOf(coverage),
                rules.maxShiftsPerDoctor(), rules.capacity(), List.copyOf(preferences.values()),
                rules.maxConsecutiveDays(), rules.minRestDaysPerWeek(), rules.doctorCapacities());
    }

    Reply publish(String adminId, Publish request) {
        checkWeek(request.weekStart());
        requireRevision(request.planRevision());
        return transactions.execute(status -> {
            var key = new Key(request.weekStart());
            StoredPlan stored = requirePlan(key);
            if (stored.publishedAtMs() != null && stored.planRevision() == request.planRevision()) {
                return Reply.success(view(stored));
            }
            assertVersion(stored, request.planRevision());
            checkWritableWeek(key.weekStart());
            Content publishContent;
            var revisions = new HashMap<String, Integer>();
            var publication = new ArrayList<SchedulePublisher.CombinedDepartment>();
            if (stored.content().split()) {
                var departments = new ArrayList<DepartmentContent>();
                for (DepartmentContent original : stored.content().departments()) {
                    DepartmentCurrent current = currentDepartment(key.weekStart(), original.department(), true);
                    if (current == null) {
                        throw new ApiException(40901, "科室「" + original.department() + "」没有可发布的草稿");
                    }
                    if (current.publishedAtMs() != null) {
                        throw new ApiException(40901, "科室「" + original.department() + "」已经发布，请先处理当前版本");
                    }
                    DepartmentBody body = readDepartmentBody(key.weekStart(), original.department());
                    var currentContent = new DepartmentContent(original.department(), body.doctors(), body.rules(),
                            body.lockedAssignments(), body.slots(), current.revision());
                    departments.add(currentContent);
                    revisions.put(original.department(), current.revision());
                    publication.add(new SchedulePublisher.CombinedDepartment(
                            original.department(), body.doctors(), body.slots()));
                }
                publishContent = new Content(stored.content().weekStart(), stored.content().ruleText(), departments,
                        stored.content().constraints(), stored.content().lockedAssignments(), true);
            } else {
                var pastDraft = stored.content().departments().stream().flatMap(item -> item.slots().stream())
                        .filter(slot -> slot.date().isBefore(LocalDate.now(CLOCK))).map(Assignment::date).distinct()
                        .sorted().map(date -> date + " 已过期，无法发布联合排班").toList();
                if (!pastDraft.isEmpty()) {
                    return Reply.problems(pastDraft);
                }
                for (var department : stored.content().departments()) {
                    Integer currentRevision = jdbc.sql("""
                            SELECT revision FROM ai_triage_weekly_schedules
                             WHERE week_start = :week AND department = :department FOR UPDATE
                            """).param("week", key.weekStart()).param("department", department.department())
                            .query(Integer.class).optional().orElse(null);
                    if (!Objects.equals(currentRevision, department.baseDepartmentRevision())) {
                        throw new ApiException(40901, "科室「" + department.department() + "」在联合草稿生成后已有更新，请重新生成");
                    }
                    int revision = saveDepartment(adminId, key, stored.content().ruleText(), department);
                    revisions.put(department.department(), revision);
                    publication.add(new SchedulePublisher.CombinedDepartment(
                            department.department(), department.doctors(), department.slots()));
                }
                publishContent = stored.content();
            }

            var past = publishContent.departments().stream().flatMap(item -> item.slots().stream())
                    .filter(slot -> slot.date().isBefore(LocalDate.now(CLOCK))).map(Assignment::date).distinct()
                    .sorted().map(date -> date + " 已过期，无法发布联合排班").toList();
            if (!past.isEmpty()) {
                return Reply.problems(past);
            }
            publisher.publishCombined(key.weekStart(), LocalDate.now(CLOCK), publication);
            long publishedAt = CLOCK.millis();
            for (var department : publishContent.departments()) {
                int revision = revisions.get(department.department());
                jdbc.sql("""
                        UPDATE ai_triage_weekly_schedules SET published_at_ms = :published
                         WHERE week_start = :week AND department = :department AND revision = :revision
                        """).param("published", publishedAt).param("week", key.weekStart())
                        .param("department", department.department()).param("revision", revision).update();
                jdbc.sql("""
                        UPDATE ai_triage_weekly_schedule_revisions SET published_at_ms = :published
                         WHERE week_start = :week AND department = :department AND revision = :revision
                        """).param("published", publishedAt).param("week", key.weekStart())
                        .param("department", department.department()).param("revision", revision).update();
            }
            jdbc.sql("""
                    UPDATE ai_triage_combined_weekly_schedules
                       SET body = :body, published_at_ms = :published, updated_by = :admin
                     WHERE week_start = :week AND plan_revision = :revision
                    """).param("published", publishedAt).param("admin", adminId).param("week", key.weekStart())
                    .param("revision", stored.planRevision()).param("body", encode(publishContent)).update();
            jdbc.sql("""
                    UPDATE ai_triage_combined_weekly_schedule_revisions SET body = :body, published_at_ms = :published
                     WHERE week_start = :week AND plan_revision = :revision
                    """).param("published", publishedAt).param("week", key.weekStart())
                    .param("revision", stored.planRevision()).param("body", encode(publishContent)).update();
            return Reply.success(view(new StoredPlan(key, stored.planRevision(), adminId, publishedAt, publishContent)));
        });
    }

    Reply splitDraft(String adminId, Split request) {
        checkWeek(request.weekStart());
        requireRevision(request.planRevision());
        return transactions.execute(status -> {
            var key = new Key(request.weekStart());
            StoredPlan stored = requirePlan(key);
            assertVersion(stored, request.planRevision());
            if (stored.publishedAtMs() != null) {
                throw new ApiException(40901, "已发布的联合排班不能拆分，请通过科室排班调整");
            }
            if (stored.content().split()) {
                return Reply.success(view(stored));
            }
            checkWritableWeek(key.weekStart());

            var departments = new ArrayList<DepartmentContent>();
            for (DepartmentContent department : stored.content().departments()) {
                DepartmentCurrent current = currentDepartment(key.weekStart(), department.department(), true);
                Integer currentRevision = current == null ? null : current.revision();
                if (!Objects.equals(currentRevision, department.baseDepartmentRevision())) {
                    throw new ApiException(40901, "科室「" + department.department() + "」排班已更新，请刷新联合草稿后重试");
                }
                if (current != null && current.publishedAtMs() != null) {
                    throw new ApiException(40901, "科室「" + department.department() + "」已有已发布排班，无法拆分覆盖");
                }
                int revision = saveDepartment(adminId, key, stored.content().ruleText(), department);
                departments.add(new DepartmentContent(department.department(), department.doctors(), department.rules(),
                        department.lockedAssignments(), department.slots(), revision));
            }

            Content splitContent = new Content(stored.content().weekStart(), stored.content().ruleText(), departments,
                    stored.content().constraints(), stored.content().lockedAssignments(), true);
            int revision = stored.planRevision() + 1;
            jdbc.sql("""
                    UPDATE ai_triage_combined_weekly_schedules
                       SET plan_revision = :revision, body = :body, updated_by = :admin
                     WHERE week_start = :week
                    """).param("revision", revision).param("body", encode(splitContent)).param("admin", adminId)
                    .param("week", key.weekStart()).update();
            jdbc.sql("""
                    INSERT INTO ai_triage_combined_weekly_schedule_revisions
                        (week_start, plan_revision, body, created_by, created_at_ms)
                    VALUES (:week, :revision, :body, :admin, :created)
                    """).param("week", key.weekStart()).param("revision", revision)
                    .param("body", encode(splitContent)).param("admin", adminId).param("created", CLOCK.millis()).update();
            return Reply.success(view(new StoredPlan(key, revision, adminId, null, splitContent)));
        });
    }

    private Content content(Generate request, List<CombinedSchedulePlanningAgent.DepartmentInput> departments,
                            Map<String, Integer> baseRevisions,
                            CombinedSchedulePlanningAgent.GlobalConstraints global, List<DepartmentAssignment> locks,
                            List<DepartmentAssignment> slots) {
        var contents = departments.stream().map(department -> {
            var locked = locks.stream().filter(item -> item.department().equals(department.department()))
                    .map(DepartmentAssignment::assignment).toList();
            var assigned = slots.stream().filter(item -> item.department().equals(department.department()))
                    .map(DepartmentAssignment::assignment).toList();
            return new DepartmentContent(department.department(), department.doctors(), department.rules(), locked, assigned,
                    baseRevisions.get(department.department()));
        }).toList();
        return new Content(request.weekStart(), request.ruleText().strip(), contents, global, locks, false);
    }

    private Reply saveGenerated(String adminId, Integer expectedRevision, Content content, String summary) {
        var key = new Key(content.weekStart());
        StoredPlan existing = find(key, true).orElse(null);
        assertVersion(existing, expectedRevision);
        int revision = existing == null ? 1 : existing.planRevision() + 1;
        String statement = existing == null ? """
                INSERT INTO ai_triage_combined_weekly_schedules (week_start, plan_revision, body, updated_by)
                VALUES (:week, :revision, :body, :admin)
                """ : """
                UPDATE ai_triage_combined_weekly_schedules
                   SET plan_revision = :revision, body = :body, updated_by = :admin, published_at_ms = NULL
                 WHERE week_start = :week
                """;
        jdbc.sql(statement).param("week", key.weekStart()).param("revision", revision)
                .param("body", encode(content)).param("admin", adminId).update();
        jdbc.sql("""
                INSERT INTO ai_triage_combined_weekly_schedule_revisions
                    (week_start, plan_revision, body, created_by, created_at_ms)
                VALUES (:week, :revision, :body, :admin, :created)
                """).param("week", key.weekStart()).param("revision", revision).param("body", encode(content))
                .param("admin", adminId).param("created", CLOCK.millis()).update();
        return Reply.success(view(new StoredPlan(key, revision, adminId, null, content)), summary);
    }

    private int saveDepartment(String adminId, Key key, String ruleText, DepartmentContent department) {
        Integer existing = currentDepartmentRevision(key.weekStart(), department.department(), true);
        if (!Objects.equals(existing, department.baseDepartmentRevision())) {
            throw new ApiException(40901, "科室「" + department.department() + "」排班版本在联合发布前发生变化");
        }
        int revision = existing == null ? 1 : existing + 1;
        String body = encodeDepartment(new DepartmentBody(ruleText, department.doctors(), department.rules(),
                department.lockedAssignments(), department.slots()));
        String sql = existing == null ? """
                INSERT INTO ai_triage_weekly_schedules (week_start, department, revision, body, updated_by)
                VALUES (:week, :department, :revision, :body, :admin)
                """ : """
                UPDATE ai_triage_weekly_schedules
                   SET revision = :revision, body = :body, updated_by = :admin, published_at_ms = NULL
                 WHERE week_start = :week AND department = :department
                """;
        jdbc.sql(sql).param("week", key.weekStart()).param("department", department.department())
                .param("revision", revision).param("body", body).param("admin", adminId).update();
        jdbc.sql("""
                INSERT INTO ai_triage_weekly_schedule_revisions
                    (week_start, department, revision, body, created_by, created_at_ms)
                VALUES (:week, :department, :revision, :body, :admin, :created)
                """).param("week", key.weekStart()).param("department", department.department())
                .param("revision", revision).param("body", body).param("admin", adminId)
                .param("created", CLOCK.millis()).update();
        return revision;
    }

    private Integer currentDepartmentRevision(LocalDate weekStart, String department, boolean lock) {
        DepartmentCurrent current = currentDepartment(weekStart, department, lock);
        return current == null ? null : current.revision();
    }

    private DepartmentCurrent currentDepartment(LocalDate weekStart, String department, boolean lock) {
        return jdbc.sql("""
                SELECT revision, published_at_ms FROM ai_triage_weekly_schedules
                 WHERE week_start = :week AND department = :department
                """ + (lock ? " FOR UPDATE" : ""))
                .param("week", weekStart).param("department", department)
                .query((row, index) -> new DepartmentCurrent(row.getObject("revision", Integer.class),
                        row.getObject("published_at_ms", Long.class))).optional().orElse(null);
    }

    private DepartmentBody readDepartmentBody(LocalDate weekStart, String department) {
        String body = jdbc.sql("""
                SELECT body FROM ai_triage_weekly_schedules
                 WHERE week_start = :week AND department = :department
                """).param("week", weekStart).param("department", department)
                .query(String.class).optional().orElseThrow(() ->
                        new ApiException(40901, "科室「" + department + "」没有可查看的草稿"));
        try {
            return json.readValue(body, DepartmentBody.class);
        } catch (JsonProcessingException error) {
            throw new ApiException(50001, "科室「" + department + "」排班草稿无法读取");
        }
    }

    private Plan view(StoredPlan stored) {
        String status = stored.publishedAtMs() != null ? "PUBLISHED" : stored.content().split() ? "SPLIT" : "DRAFT";
        List<ScheduleService.Schedule> schedules = stored.content().departments().stream().map(department -> {
            DepartmentBody body = stored.content().split()
                    ? readDepartmentBody(stored.key().weekStart(), department.department())
                    : new DepartmentBody(stored.content().ruleText(), department.doctors(), department.rules(),
                            department.lockedAssignments(), department.slots());
            DepartmentCurrent current = stored.content().split()
                    ? currentDepartment(stored.key().weekStart(), department.department(), false) : null;
            String departmentStatus = current != null && current.publishedAtMs() != null ? "PUBLISHED"
                    : stored.publishedAtMs() == null ? "DRAFT" : "PUBLISHED";
            int revision = current == null ? stored.planRevision() : current.revision();
            Long publishedAt = current == null ? stored.publishedAtMs() : current.publishedAtMs();
            return new ScheduleService.Schedule(stored.key().weekStart(), department.department(), revision,
                    departmentStatus, publishedAt, body.ruleText(), body.doctors(), body.slots(),
                    body.lockedAssignments());
        }).toList();
        var constraints = stored.content().constraints();
        return new Plan(stored.key().weekStart(), stored.planRevision(), status, stored.content().ruleText(),
                new RestConstraints(constraints.maxConsecutiveDays(), constraints.minRestDaysPerWeek()),
                constraints.preferences(), schedules);
    }

    private StoredPlan requirePlan(Key key) {
        return find(key, true).orElseThrow(() -> new ApiException(40401, "该周还没有联合排班计划"));
    }

    private Optional<StoredPlan> find(Key key, boolean lock) {
        return jdbc.sql(READ_PLAN + (lock ? " FOR UPDATE" : ""))
                .param("week", key.weekStart()).query(this::mapPlan).optional();
    }

    private StoredPlan mapPlan(ResultSet row, int index) throws SQLException {
        try {
            var key = new Key(row.getObject("week_start", LocalDate.class));
            return new StoredPlan(key, row.getInt("plan_revision"), row.getString("updated_by"),
                    row.getObject("published_at_ms", Long.class), json.readValue(row.getString("body"), Content.class));
        } catch (JsonProcessingException error) {
            throw new ApiException(50001, "联合排班计划无法读取");
        }
    }

    private String encode(Content content) {
        try {
            return json.writeValueAsString(content);
        } catch (JsonProcessingException error) {
            throw new ApiException(50001, "联合排班计划无法保存");
        }
    }

    private String encodeDepartment(DepartmentBody content) {
        try {
            return json.writeValueAsString(content);
        } catch (JsonProcessingException error) {
            throw new ApiException(50001, "科室排班无法保存");
        }
    }

    private static void validateRequest(Generate request) {
        if (request == null || request.ruleText() == null || request.ruleText().isBlank()
                || request.ruleText().length() > 2000) {
            throw new ApiException(40001, "请输入不超过 2000 字的联合排班规则");
        }
        if (request.departments() == null || request.departments().size() < 2
                || request.departments().size() > DEPARTMENT_LIMIT) {
            throw new ApiException(40001, "请选择 2 至 20 个科室进行联合排班");
        }
        var names = new HashSet<String>();
        var ids = new HashSet<String>();
        for (Department department : request.departments()) {
            if (department == null || department.department() == null || department.department().isBlank()
                    || department.department().length() > 100 || !names.add(department.department())) {
                throw new ApiException(40001, "联合排班科室名称无效或重复");
            }
            if (department.candidateDoctorIds() == null || department.doctors() == null
                    || department.candidateDoctorIds().isEmpty() || department.candidateDoctorIds().size() > DOCTOR_LIMIT
                    || department.candidateDoctorIds().size() != department.doctors().size()) {
                throw new ApiException(40001, "每个科室须选择 1 至 40 位医生");
            }
            var departmentIds = new HashSet<>(department.candidateDoctorIds());
            if (departmentIds.size() != department.candidateDoctorIds().size()) {
                throw new ApiException(40001, "同一科室的候选医生不能重复");
            }
            for (String id : departmentIds) {
                if (id == null || !DOCTOR_ID.matcher(id).matches()) {
                    throw new ApiException(40001, "请选择来自医生目录的有效医生");
                }
            }
            for (Doctor doctor : department.doctors()) {
                if (doctor == null || doctor.doctorId() == null || doctor.name() == null
                        || !departmentIds.contains(doctor.doctorId()) || doctor.name().isBlank()) {
                    throw new ApiException(40001, "候选医生资料与医生目录不一致");
                }
            }
            ids.addAll(departmentIds);
        }
        if (ids.size() > 160) {
            throw new ApiException(40001, "联合排班最多包含 160 位不同医生");
        }
        RestConstraints rest = request.restConstraints();
        if (rest != null && ((rest.maxConsecutiveWorkDays() != null
                && (rest.maxConsecutiveWorkDays() < 1 || rest.maxConsecutiveWorkDays() > 7))
                || (rest.minRestDaysPerWeek() != null
                && (rest.minRestDaysPerWeek() < 0 || rest.minRestDaysPerWeek() > 7)))) {
            throw new ApiException(40001, "轮休约束的天数范围无效");
        }
        if (request.planRevision() != null && request.planRevision() < 1) {
            throw new ApiException(40001, "联合排班版本无效");
        }
        if (request.historyWeeks() != null && (request.historyWeeks() < 1 || request.historyWeeks() > 12)) {
            throw new ApiException(40001, "历史分析范围须为 1 至 12 周");
        }
        var types = new HashSet<String>();
        for (Preference preference : present(request.preferences())) {
            if (preference == null || (!ScheduleRules.BALANCE_WORKLOAD.equals(preference.type())
                    && !ScheduleRules.AVOID_CONSECUTIVE_DAYS.equals(preference.type()))
                    || preference.weight() < 1 || preference.weight() > 10 || !types.add(preference.type())) {
                throw new ApiException(40001, "排班偏好类型或权重无效");
            }
        }
        if (present(request.lockedAssignments()).size() > 14 * 160 || present(request.lockedAssignments()).stream().anyMatch(Objects::isNull)) {
            throw new ApiException(40001, "锁定班次不能为空，且数量不能超出上限");
        }
    }

    private static void assertVersion(StoredPlan current, Integer expected) {
        if (!Objects.equals(current == null ? null : current.planRevision(), expected)) {
            throw new ApiException(40901, "联合排班版本已变化，请刷新后重试");
        }
    }

    private static void requireRevision(Integer revision) {
        if (revision == null || revision < 1) {
            throw new ApiException(40001, "请选择联合排班计划版本");
        }
    }

    private static void checkWeek(LocalDate weekStart) {
        if (weekStart == null || weekStart.getDayOfWeek() != DayOfWeek.MONDAY) {
            throw new ApiException(40001, "请选择以周一开始的日期");
        }
    }

    private static void checkWritableWeek(LocalDate weekStart) {
        checkWeek(weekStart);
        LocalDate today = LocalDate.now(CLOCK);
        if (weekStart.plusDays(6).isBefore(today) || weekStart.plusDays(6).isAfter(today.plusDays(60))) {
            throw new ApiException(40001, "请选择本周或未来 60 天内完整的一周");
        }
    }

    private static void mergePreferences(Map<String, Preference> target, List<Preference> preferences) {
        for (Preference preference : present(preferences)) {
            if (preference != null) {
                target.merge(preference.type(), preference, (first, second) ->
                        first.weight() >= second.weight() ? first : second);
            }
        }
    }

    private static <T> List<T> present(List<T> values) {
        return values == null ? List.of() : values;
    }
}
