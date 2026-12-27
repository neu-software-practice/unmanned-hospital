package com.neusoft.triage.schedule;

import com.google.ortools.Loader;
import com.google.ortools.sat.BoolVar;
import com.google.ortools.sat.CpModel;
import com.google.ortools.sat.CpSolver;
import com.google.ortools.sat.CpSolverStatus;
import com.google.ortools.sat.IntVar;
import com.google.ortools.sat.LinearExpr;
import com.neusoft.triage.agent.ScheduleRuleInterpreter.Doctor;
import com.neusoft.triage.schedule.ScheduleRules.Assignment;
import com.neusoft.triage.schedule.ScheduleRules.Coverage;
import com.neusoft.triage.schedule.ScheduleRules.Preference;
import com.neusoft.triage.schedule.ScheduleRules.SlotRef;
import java.time.DayOfWeek;
import java.time.LocalDate;
import java.time.temporal.ChronoUnit;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.regex.Pattern;

/** Deterministic CP-SAT planning for one or more departments in a shared weekly plan. */
public final class JointScheduleSolver {
    private static final int MAX_DEPARTMENTS = 20;
    private static final int MAX_DOCTORS_PER_DEPARTMENT = 40;
    private static final int MAX_DOCTORS = 160;
    private static final int PERIODS_PER_WEEK = 14;
    private static final int MAX_CAPACITY = 10_000;
    private static final Pattern DEPARTMENT = Pattern.compile(".{1,100}");
    private static final Pattern DOCTOR_ID = Pattern.compile("DOC_[A-Za-z0-9_-]{1,60}");

    public record DepartmentRequest(String department, List<String> doctorIds, List<Doctor> doctors,
                                    ScheduleRules rules) {}

    public record GlobalConstraints(Integer maxShiftsPerDoctor, Integer maxConsecutiveDays,
                                    Integer minRestDaysPerWeek, List<Preference> preferences,
                                    Map<String, Integer> historicalDoctorLoads) {
        public GlobalConstraints(Integer maxShiftsPerDoctor, Integer maxConsecutiveDays,
                                 Integer minRestDaysPerWeek, List<Preference> preferences) {
            this(maxShiftsPerDoctor, maxConsecutiveDays, minRestDaysPerWeek, preferences, Map.of());
        }
    }

    public record DepartmentAssignment(String department, Assignment assignment) {}

    public record Result(List<DepartmentAssignment> slots, List<String> issues) {}

    private record Slot(String department, String doctorId, LocalDate date, String timeSlot) {}
    private record Period(String department, LocalDate date, String timeSlot) {}
    private record DoctorPeriod(String doctorId, LocalDate date, String timeSlot) {}
    private record DepartmentData(String name, List<String> doctors, ScheduleRules rules,
                                  Set<Slot> fixed, Set<Slot> unavailable, Map<Period, Integer> coverage) {}

    static {
        Loader.loadNativeLibraries();
    }

    private JointScheduleSolver() {}

    public static Result solve(LocalDate weekStart, List<DepartmentRequest> departments,
                               GlobalConstraints global, List<DepartmentAssignment> lockedAssignments) {
        List<String> issues = validateInput(weekStart, departments, global, lockedAssignments);
        if (!issues.isEmpty()) {
            return new Result(List.of(), issues);
        }

        CpModel model = new CpModel();
        var variables = new LinkedHashMap<Slot, BoolVar>();
        var departmentData = new ArrayList<DepartmentData>();
        var allDoctors = new LinkedHashSet<String>();
        var preferences = new LinkedHashMap<String, Integer>();
        mergePreferences(preferences, global.preferences());

        for (DepartmentRequest request : departments) {
            Set<Slot> fixed = toSlots(request.department(), request.rules().fixed());
            Set<Slot> unavailable = toSlots(request.department(), request.rules().unavailable());
            for (DepartmentAssignment locked : present(lockedAssignments)) {
                if (request.department().equals(locked.department())) {
                    Assignment item = locked.assignment();
                    fixed.add(new Slot(request.department(), item.doctorId(), item.date(), item.timeSlot()));
                }
            }
            var coverage = new LinkedHashMap<Period, Integer>();
            for (Coverage item : present(request.rules().coverage())) {
                coverage.merge(new Period(request.department(), item.date(), item.timeSlot()), item.minimumDoctors(), Math::max);
            }
            for (String doctor : request.doctorIds()) {
                allDoctors.add(doctor);
                for (int day = 0; day < 7; day++) {
                    LocalDate date = weekStart.plusDays(day);
                    for (String timeSlot : List.of("AM", "PM")) {
                        Slot slot = new Slot(request.department(), doctor, date, timeSlot);
                        BoolVar assigned = model.newBoolVar("shift_" + variables.size());
                        variables.put(slot, assigned);
                        if (unavailable.contains(slot)) {
                            model.addEquality(assigned, 0);
                        }
                        if (fixed.contains(slot)) {
                            model.addEquality(assigned, 1);
                        }
                    }
                }
            }
            departmentData.add(new DepartmentData(request.department(), request.doctorIds(), request.rules(),
                    fixed, unavailable, coverage));
            mergePreferences(preferences, request.rules().preferences());
        }

        addExactCoverage(model, variables, departmentData, weekStart);
        addDoctorLimits(model, variables, departmentData, allDoctors, global);
        addGlobalNoOverlap(model, variables);
        addRotation(model, variables, allDoctors, weekStart, global, departmentData);
        addWorkloadObjective(model, variables, allDoctors, weekStart, preferences,
                global.historicalDoctorLoads());

        CpSolver solver = new CpSolver();
        solver.getParameters().setMaxTimeInSeconds(10.0);
        solver.getParameters().setNumSearchWorkers(1);
        solver.getParameters().setRandomSeed(17);
        CpSolverStatus status = solver.solve(model);
        if (status == CpSolverStatus.INFEASIBLE) {
            return new Result(List.of(), List.of(conflictDescription(departmentData, global)));
        }
        if (status == CpSolverStatus.UNKNOWN) {
            return new Result(List.of(), List.of("联合排班求解超时，请减少候选科室或医生后重试。"));
        }
        if (status != CpSolverStatus.OPTIMAL && status != CpSolverStatus.FEASIBLE) {
            throw new IllegalStateException("Invalid CP-SAT scheduling model: " + status);
        }

        var capacity = new HashMap<String, Integer>();
        for (DepartmentData department : departmentData) {
            capacity.put(department.name(), department.rules().capacity());
        }
        var lockedCapacities = new HashMap<Slot, Integer>();
        for (DepartmentAssignment locked : present(lockedAssignments)) {
            Assignment assignment = locked.assignment();
            lockedCapacities.put(new Slot(locked.department(), assignment.doctorId(), assignment.date(), assignment.timeSlot()),
                    assignment.capacity());
        }
        var assigned = new ArrayList<DepartmentAssignment>();
        for (var entry : variables.entrySet()) {
            if (solver.booleanValue(entry.getValue())) {
                Slot slot = entry.getKey();
                assigned.add(new DepartmentAssignment(slot.department(),
                        new Assignment(slot.doctorId(), slot.date(), slot.timeSlot(),
                                lockedCapacities.getOrDefault(slot,
                                        departmentCapacity(departmentData, slot.department(), slot.doctorId(), capacity)))));
            }
        }
        assigned.sort(Comparator.comparing(DepartmentAssignment::department)
                .thenComparing(item -> item.assignment().date())
                .thenComparing(item -> item.assignment().timeSlot())
                .thenComparing(item -> item.assignment().doctorId()));
        return new Result(List.copyOf(assigned), List.of());
    }

    public static List<String> validate(LocalDate weekStart, List<DepartmentRequest> departments,
                                        GlobalConstraints global, List<DepartmentAssignment> lockedAssignments,
                                        List<DepartmentAssignment> assignments) {
        var issues = new ArrayList<>(validateInput(weekStart, departments, global, lockedAssignments));
        if (!issues.isEmpty()) {
            return List.copyOf(issues);
        }
        if (assignments == null || assignments.isEmpty() || assignments.size() > PERIODS_PER_WEEK * MAX_DOCTORS) {
            return List.of("联合排班至少需要 1 个且不能超过每位医生每周 14 班");
        }
        var requestByDepartment = new HashMap<String, DepartmentRequest>();
        var chosen = new HashSet<String>();
        for (DepartmentRequest department : departments) {
            requestByDepartment.put(department.department(), department);
            chosen.addAll(department.doctorIds());
        }
        var periods = new HashMap<Period, Integer>();
        var shifts = new HashMap<String, Integer>();
        var departmentShifts = new HashMap<String, Map<String, Integer>>();
        var days = new HashMap<String, Set<LocalDate>>();
        var unique = new HashSet<Slot>();
        var globalUnique = new HashSet<DoctorPeriod>();
        var actual = new HashMap<Slot, Integer>();
        for (DepartmentAssignment item : assignments) {
            if (item == null || item.assignment() == null || !requestByDepartment.containsKey(item.department())) {
                issues.add("排班班次缺少有效科室和班次内容");
                continue;
            }
            Assignment assignment = item.assignment();
            Slot slot = new Slot(item.department(), assignment.doctorId(), assignment.date(), assignment.timeSlot());
            DepartmentRequest department = requestByDepartment.get(item.department());
            if (!department.doctorIds().contains(assignment.doctorId())
                    || !validPeriod(weekStart, assignment.date(), assignment.timeSlot())) {
                issues.add("班次医生不属于所选科室或日期时段无效：" + label(slot));
                continue;
            }
            if (!validCapacity(assignment.capacity())) {
                issues.add("班次号源数超出范围：" + label(slot));
            }
            if (!unique.add(slot) || !globalUnique.add(new DoctorPeriod(slot.doctorId(), slot.date(), slot.timeSlot()))) {
                issues.add("医生在同一时段不能跨科室重复出诊：" + label(slot));
            }
            if (toSlots(item.department(), department.rules().unavailable()).contains(slot)) {
                issues.add("不可排班时段被安排：" + label(slot));
            }
            actual.put(slot, assignment.capacity());
            periods.merge(new Period(slot.department(), slot.date(), slot.timeSlot()), 1, Integer::sum);
            shifts.merge(slot.doctorId(), 1, Integer::sum);
            departmentShifts.computeIfAbsent(slot.department(), ignored -> new HashMap<>())
                    .merge(slot.doctorId(), 1, Integer::sum);
            days.computeIfAbsent(slot.doctorId(), ignored -> new HashSet<>()).add(slot.date());
        }
        for (DepartmentRequest department : departments) {
            Integer limit = department.rules().maxShiftsPerDoctor();
            if (limit != null) {
                departmentShifts.getOrDefault(department.department(), Map.of()).forEach((doctor, count) -> {
                    if (count > limit) {
                        issues.add(department.department() + " " + doctor + " 每周最多 " + limit + " 班");
                    }
                });
            }
            for (Slot fixed : toSlots(department.department(), department.rules().fixed())) {
                if (!actual.containsKey(fixed)) {
                    issues.add("缺少固定班次：" + label(fixed));
                }
            }
            for (DepartmentAssignment locked : present(lockedAssignments)) {
                if (locked.department().equals(department.department())) {
                    Assignment value = locked.assignment();
                    Slot slot = new Slot(locked.department(), value.doctorId(), value.date(), value.timeSlot());
                    if (!java.util.Objects.equals(actual.get(slot), value.capacity())) {
                        issues.add("锁定班次未保留：" + label(slot));
                    }
                }
            }
            for (Coverage coverage : present(department.rules().coverage())) {
                Period period = new Period(department.department(), coverage.date(), coverage.timeSlot());
                if (periods.getOrDefault(period, 0) < coverage.minimumDoctors()) {
                    issues.add(department.department() + " " + period.date()
                            + ("AM".equals(period.timeSlot()) ? " 上午" : " 下午") + " 出诊人数不足");
                }
            }
        }
        int maxShifts = global.maxShiftsPerDoctor() == null
                ? PERIODS_PER_WEEK : global.maxShiftsPerDoctor();
        for (String doctor : chosen) {
            Integer maxConsecutiveDays = global.maxConsecutiveDays();
            Integer minRestDays = global.minRestDaysPerWeek();
            for (DepartmentRequest department : departments) {
                if (!department.doctorIds().contains(doctor)) {
                    continue;
                }
                if (department.rules().maxConsecutiveDays() != null) {
                    maxConsecutiveDays = maxConsecutiveDays == null ? department.rules().maxConsecutiveDays()
                            : Math.min(maxConsecutiveDays, department.rules().maxConsecutiveDays());
                }
                if (department.rules().minRestDaysPerWeek() != null) {
                    minRestDays = minRestDays == null ? department.rules().minRestDaysPerWeek()
                            : Math.max(minRestDays, department.rules().minRestDaysPerWeek());
                }
            }
            int doctorShifts = shifts.getOrDefault(doctor, 0);
            if (doctorShifts > maxShifts) {
                issues.add(doctor + " 每周最多 " + maxShifts + " 班");
            }
            Set<LocalDate> worked = days.getOrDefault(doctor, Set.of());
            checkRest(doctor, worked, weekStart, maxConsecutiveDays, minRestDays, issues);
        }
        return List.copyOf(issues);
    }

    private static List<String> validateInput(LocalDate weekStart, List<DepartmentRequest> departments,
                                              GlobalConstraints global, List<DepartmentAssignment> locked) {
        var issues = new ArrayList<String>();
        if (weekStart == null || weekStart.getDayOfWeek() != DayOfWeek.MONDAY) {
            issues.add("排班周须从星期一开始");
            return issues;
        }
        if (departments == null || departments.isEmpty() || departments.size() > MAX_DEPARTMENTS) {
            issues.add("请选择 1 至 " + MAX_DEPARTMENTS + " 个科室");
            return issues;
        }
        if (global == null) {
            issues.add("请提供联合排班约束");
            return issues;
        }
        if (global.maxShiftsPerDoctor() != null && (global.maxShiftsPerDoctor() < 1 || global.maxShiftsPerDoctor() > 14)) {
            issues.add("每位医生每周最多班次数须为 1 至 14");
        }
        if (global.maxConsecutiveDays() != null && (global.maxConsecutiveDays() < 1 || global.maxConsecutiveDays() > 7)) {
            issues.add("最多连续出诊天数须为 1 至 7");
        }
        if (global.minRestDaysPerWeek() != null && (global.minRestDaysPerWeek() < 0 || global.minRestDaysPerWeek() > 7)) {
            issues.add("每周至少休息天数须为 0 至 7");
        }
        validatePreferences(global.preferences(), issues);
        var names = new HashSet<String>();
        var doctorNames = new HashMap<String, String>();
        var candidateDoctors = new HashSet<String>();
        for (DepartmentRequest department : departments) {
            if (department == null || department.department() == null || !DEPARTMENT.matcher(department.department()).matches()
                    || !names.add(department.department())) {
                issues.add("科室名称无效或重复");
                continue;
            }
            if (department.doctorIds() == null || department.doctorIds().isEmpty()
                    || department.doctorIds().size() > MAX_DOCTORS_PER_DEPARTMENT
                    || department.doctors() == null || department.doctors().size() != department.doctorIds().size()) {
                issues.add("科室「" + department.department() + "」须选择 1 至 " + MAX_DOCTORS_PER_DEPARTMENT + " 位医生");
                continue;
            }
            var ids = new HashSet<>(department.doctorIds());
            if (ids.size() != department.doctorIds().size()) {
                issues.add("科室「" + department.department() + "」候选医生重复");
            }
            var directoryIds = new HashSet<String>();
            for (Doctor doctor : department.doctors()) {
                if (doctor == null || doctor.doctorId() == null || !DOCTOR_ID.matcher(doctor.doctorId()).matches()
                        || doctor.name() == null || doctor.name().isBlank() || !ids.contains(doctor.doctorId())
                        || !directoryIds.add(doctor.doctorId())) {
                    issues.add("科室「" + department.department() + "」候选医生须来自统一医生目录");
                    break;
                }
                String existingName = doctorNames.putIfAbsent(doctor.doctorId(), doctor.name());
                if (existingName != null && !existingName.equals(doctor.name())) {
                    issues.add(doctor.doctorId() + " 在不同科室目录中的姓名不一致");
                }
            }
            candidateDoctors.addAll(ids);
            ScheduleRules rules = department.rules();
            if (rules == null || rules.capacity() == null || !validCapacity(rules.capacity())) {
                issues.add("科室「" + department.department() + "」须指定 1 至 10000 个号源");
                continue;
            }
            for (var entry : rules.doctorCapacities().entrySet()) {
                String doctorId = entry.getKey();
                Integer doctorCapacity = entry.getValue();
                if (doctorId == null || !ids.contains(doctorId)) {
                    issues.add("科室「" + department.department() + "」单独设置号源数的医生必须属于候选医生：" + doctorId);
                }
                if (doctorCapacity == null || !validCapacity(doctorCapacity)) {
                    issues.add("科室「" + department.department() + "」医生单独设置的号源数须为 1 至 10000：" + doctorId);
                }
            }
            if (rules.maxShiftsPerDoctor() != null
                    && (rules.maxShiftsPerDoctor() < 1 || rules.maxShiftsPerDoctor() > PERIODS_PER_WEEK)) {
                issues.add("科室「" + department.department() + "」的每人班次上限须为 1 至 14");
            }
            if (rules.maxConsecutiveDays() != null
                    && (rules.maxConsecutiveDays() < 1 || rules.maxConsecutiveDays() > 7)) {
                issues.add("科室「" + department.department() + "」的最多连续出诊天数须为 1 至 7");
            }
            if (rules.minRestDaysPerWeek() != null
                    && (rules.minRestDaysPerWeek() < 0 || rules.minRestDaysPerWeek() > 7)) {
                issues.add("科室「" + department.department() + "」的每周最少休息天数须为 0 至 7");
            }
            validatePreferences(rules.preferences(), issues);
            for (SlotRef slot : present(rules.fixed())) {
                validateSlot(weekStart, department.department(), ids, slot, "固定班次", issues);
            }
            for (SlotRef slot : present(rules.unavailable())) {
                validateSlot(weekStart, department.department(), ids, slot, "不可排班", issues);
            }
            for (Coverage coverage : present(rules.coverage())) {
                if (coverage == null || !validPeriod(weekStart, coverage.date(), coverage.timeSlot())
                        || coverage.minimumDoctors() < 1 || coverage.minimumDoctors() > ids.size()) {
                    issues.add("科室「" + department.department() + "」的最低出诊人数、日期或时段无效");
                }
            }
            if (present(rules.fixed()).isEmpty() && present(rules.coverage()).isEmpty()) {
                issues.add("科室「" + department.department() + "」至少需要固定班次或最低出诊人数");
            }
        }
        if (candidateDoctors.size() > MAX_DOCTORS) {
            issues.add("联合排班最多包含 " + MAX_DOCTORS + " 位不同医生");
        }
        var lockedSlots = new HashSet<Slot>();
        for (DepartmentAssignment lockedItem : present(locked)) {
            if (lockedItem == null || lockedItem.department() == null || lockedItem.assignment() == null) {
                issues.add("锁定班次不能为空");
                continue;
            }
            Assignment assignment = lockedItem.assignment();
            DepartmentRequest department = departments.stream()
                    .filter(item -> item != null && lockedItem.department().equals(item.department())).findFirst().orElse(null);
            if (department == null || !department.doctorIds().contains(assignment.doctorId())
                    || !validPeriod(weekStart, assignment.date(), assignment.timeSlot())
                    || !validCapacity(assignment.capacity())) {
                issues.add("锁定班次须属于对应科室、本周和候选医生，并保持有效号源数");
                continue;
            }
            if (!lockedSlots.add(new Slot(lockedItem.department(), assignment.doctorId(), assignment.date(), assignment.timeSlot()))) {
                issues.add("锁定班次重复");
            }
        }
        return List.copyOf(issues);
    }

    private static int departmentCapacity(List<DepartmentData> departments, String department, String doctorId,
                                          Map<String, Integer> defaults) {
        return departments.stream().filter(item -> item.name().equals(department)).findFirst()
                .map(item -> item.rules().capacityFor(doctorId)).orElse(defaults.get(department));
    }

    private static void addExactCoverage(CpModel model, Map<Slot, BoolVar> variables,
                                         List<DepartmentData> departments, LocalDate weekStart) {
        for (DepartmentData department : departments) {
            var covered = new HashSet<Period>();
            for (var entry : department.coverage().entrySet()) {
                Period period = entry.getKey();
                List<BoolVar> shifts = periodVariables(variables, period.department(), period.date(), period.timeSlot());
                long fixedCount = department.fixed().stream().filter(slot -> samePeriod(slot, period)).count();
                model.addEquality(LinearExpr.sum(shifts.toArray(BoolVar[]::new)), Math.max(entry.getValue(), (int) fixedCount));
                covered.add(period);
            }
            for (Slot fixed : department.fixed()) {
                Period period = new Period(fixed.department(), fixed.date(), fixed.timeSlot());
                if (!covered.contains(period)) {
                    model.addEquality(variables.get(fixed), 1);
                }
            }
            for (int day = 0; day < 7; day++) {
                for (String timeSlot : List.of("AM", "PM")) {
                    Period period = new Period(department.name(), weekStart.plusDays(day), timeSlot);
                    if (!covered.contains(period)) {
                        for (Slot fixed : department.fixed()) {
                            if (samePeriod(fixed, period)) {
                                model.addEquality(variables.get(fixed), 1);
                            }
                        }
                        for (var entry : variables.entrySet()) {
                            if (samePeriod(entry.getKey(), period) && !department.fixed().contains(entry.getKey())) {
                                model.addEquality(entry.getValue(), 0);
                            }
                        }
                    }
                }
            }
        }
    }

    private static void addDoctorLimits(CpModel model, Map<Slot, BoolVar> variables,
                                        List<DepartmentData> departments, Set<String> doctors,
                                        GlobalConstraints global) {
        for (String doctor : doctors) {
            var shifts = variables.entrySet().stream().filter(entry -> entry.getKey().doctorId().equals(doctor))
                    .map(Map.Entry::getValue).toList();
            int max = global.maxShiftsPerDoctor() == null ? PERIODS_PER_WEEK : global.maxShiftsPerDoctor();
            model.addLessOrEqual(LinearExpr.sum(shifts.toArray(BoolVar[]::new)), max);
            for (DepartmentData department : departments) {
                if (department.doctors().contains(doctor) && department.rules().maxShiftsPerDoctor() != null) {
                    var departmentShifts = variables.entrySet().stream()
                            .filter(entry -> entry.getKey().doctorId().equals(doctor)
                                    && entry.getKey().department().equals(department.name()))
                            .map(Map.Entry::getValue).toList();
                    model.addLessOrEqual(LinearExpr.sum(departmentShifts.toArray(BoolVar[]::new)),
                            department.rules().maxShiftsPerDoctor());
                }
            }
        }
    }

    private static void addRotation(CpModel model, Map<Slot, BoolVar> variables, Set<String> doctors,
                                    LocalDate weekStart, GlobalConstraints global,
                                    List<DepartmentData> departments) {
        for (String doctor : doctors) {
            Integer maxConsecutiveDays = global.maxConsecutiveDays();
            Integer minRestDays = global.minRestDaysPerWeek();
            for (DepartmentData department : departments) {
                if (!department.doctors().contains(doctor)) {
                    continue;
                }
                if (department.rules().maxConsecutiveDays() != null) {
                    maxConsecutiveDays = maxConsecutiveDays == null ? department.rules().maxConsecutiveDays()
                            : Math.min(maxConsecutiveDays, department.rules().maxConsecutiveDays());
                }
                if (department.rules().minRestDaysPerWeek() != null) {
                    minRestDays = minRestDays == null ? department.rules().minRestDaysPerWeek()
                            : Math.max(minRestDays, department.rules().minRestDaysPerWeek());
                }
            }
            var workdays = new ArrayList<BoolVar>();
            for (int day = 0; day < 7; day++) {
                LocalDate date = weekStart.plusDays(day);
                List<BoolVar> shifts = variables.entrySet().stream()
                        .filter(entry -> entry.getKey().doctorId().equals(doctor) && entry.getKey().date().equals(date))
                        .map(Map.Entry::getValue).toList();
                BoolVar works = model.newBoolVar("works_" + safe(doctor) + "_" + day);
                for (BoolVar shift : shifts) {
                    model.addGreaterOrEqual(works, shift);
                }
                model.addLessOrEqual(works, LinearExpr.sum(shifts.toArray(BoolVar[]::new)));
                workdays.add(works);
            }
            if (minRestDays != null) {
                model.addLessOrEqual(LinearExpr.sum(workdays.toArray(BoolVar[]::new)), 7 - minRestDays);
            }
            if (maxConsecutiveDays != null) {
                int window = maxConsecutiveDays + 1;
                for (int start = 0; start + window <= 7; start++) {
                    model.addLessOrEqual(LinearExpr.sum(workdays.subList(start, start + window).toArray(BoolVar[]::new)),
                            maxConsecutiveDays);
                }
            }
        }
    }

    private static void addGlobalNoOverlap(CpModel model, Map<Slot, BoolVar> variables) {
        var perDoctorPeriod = new HashMap<DoctorPeriod, List<BoolVar>>();
        for (var entry : variables.entrySet()) {
            Slot slot = entry.getKey();
            perDoctorPeriod.computeIfAbsent(new DoctorPeriod(slot.doctorId(), slot.date(), slot.timeSlot()),
                    ignored -> new ArrayList<>()).add(entry.getValue());
        }
        for (List<BoolVar> period : perDoctorPeriod.values()) {
            model.addAtMostOne(period.toArray(BoolVar[]::new));
        }
    }

    private static void addWorkloadObjective(CpModel model, Map<Slot, BoolVar> variables, Set<String> doctors,
                                             LocalDate weekStart, Map<String, Integer> preferences,
                                             Map<String, Integer> historicalDoctorLoads) {
        Map<String, Integer> history = historicalDoctorLoads == null ? Map.of() : historicalDoctorLoads;
        if (preferences.isEmpty() && history.isEmpty()) {
            return;
        }
        var objective = LinearExpr.newBuilder();
        for (String doctor : doctors) {
            var shifts = variables.entrySet().stream().filter(entry -> entry.getKey().doctorId().equals(doctor))
                    .map(Map.Entry::getValue).toList();
            int priorLoad = Math.max(0, history.getOrDefault(doctor, 0));
            if (priorLoad > 0) {
                // Prefer assigning new shifts to doctors with fewer recent attended visits.
                for (BoolVar shift : shifts) {
                    objective.addTerm(shift, Math.min(10_000, priorLoad));
                }
            }
            if (preferences.containsKey(ScheduleRules.BALANCE_WORKLOAD)) {
                IntVar load = model.newIntVar(0, PERIODS_PER_WEEK, "load_" + safe(doctor));
                model.addEquality(load, LinearExpr.sum(shifts.toArray(BoolVar[]::new)));
                IntVar squared = model.newIntVar(0, PERIODS_PER_WEEK * PERIODS_PER_WEEK, "load_squared_" + safe(doctor));
                model.addMultiplicationEquality(squared, load, load);
                objective.addTerm(squared, preferences.get(ScheduleRules.BALANCE_WORKLOAD));
            }
            if (preferences.containsKey(ScheduleRules.AVOID_CONSECUTIVE_DAYS)) {
                var workdays = new ArrayList<BoolVar>();
                for (int day = 0; day < 7; day++) {
                    LocalDate date = weekStart.plusDays(day);
                    var dayShifts = variables.entrySet().stream().filter(entry -> entry.getKey().doctorId().equals(doctor)
                            && entry.getKey().date().equals(date)).map(Map.Entry::getValue).toList();
                    BoolVar works = model.newBoolVar("preference_work_" + safe(doctor) + "_" + day);
                    for (BoolVar shift : dayShifts) {
                        model.addGreaterOrEqual(works, shift);
                    }
                    model.addLessOrEqual(works, LinearExpr.sum(dayShifts.toArray(BoolVar[]::new)));
                    workdays.add(works);
                }
                for (int day = 0; day < 6; day++) {
                    BoolVar adjacent = model.newBoolVar("adjacent_" + safe(doctor) + "_" + day);
                    model.addMultiplicationEquality(adjacent, workdays.get(day), workdays.get(day + 1));
                    objective.addTerm(adjacent, preferences.get(ScheduleRules.AVOID_CONSECUTIVE_DAYS));
                }
            }
        }
        model.minimize(objective.build());
    }

    private static void checkRest(String doctor, Set<LocalDate> worked, LocalDate weekStart, Integer maxConsecutive,
                                  Integer minRestDays, List<String> issues) {
        if (minRestDays != null && worked.size() > 7 - minRestDays) {
            issues.add(doctor + " 每周至少休息 " + minRestDays + " 天");
        }
        if (maxConsecutive != null) {
            int run = 0;
            for (int day = 0; day < 7; day++) {
                if (worked.contains(weekStart.plusDays(day))) {
                    run++;
                    if (run > maxConsecutive) {
                        issues.add(doctor + " 连续出诊天数超过 " + maxConsecutive + " 天");
                        break;
                    }
                } else {
                    run = 0;
                }
            }
        }
    }

    private static void mergePreferences(Map<String, Integer> preferences, List<Preference> additions) {
        for (Preference preference : present(additions)) {
            preferences.merge(preference.type(), preference.weight(), Math::max);
        }
    }

    private static String conflictDescription(List<DepartmentData> departments, GlobalConstraints global) {
        var constraints = new ArrayList<>(List.of("固定班次", "最低出诊人数", "医生同一时段只出一个班"));
        if (global.maxConsecutiveDays() != null) {
            constraints.add("最多连续出诊 " + global.maxConsecutiveDays() + " 天");
        }
        if (global.minRestDaysPerWeek() != null) {
            constraints.add("每周至少休息 " + global.minRestDaysPerWeek() + " 天");
        }
        if (global.maxShiftsPerDoctor() != null) {
            constraints.add("每周最多 " + global.maxShiftsPerDoctor() + " 班");
        }
        String scope = departments.stream().map(DepartmentData::name).sorted().reduce((a, b) -> a + "、" + b).orElse("所选科室");
        return scope + " 的以下约束存在冲突（" + String.join("、", constraints) + "），请调整规则或候选医生。";
    }

    private static void validateSlot(LocalDate week, String department, Set<String> doctors, SlotRef slot,
                                     String rule, List<String> issues) {
        if (slot == null || !doctors.contains(slot.doctorId()) || !validPeriod(week, slot.date(), slot.timeSlot())) {
            issues.add(department + " 的" + rule + "须使用候选医生、本周日期和 AM/PM");
        }
    }

    private static void validatePreferences(List<Preference> preferences, List<String> issues) {
        var types = new HashSet<String>();
        for (Preference preference : present(preferences)) {
            if (preference == null || (!ScheduleRules.BALANCE_WORKLOAD.equals(preference.type())
                    && !ScheduleRules.AVOID_CONSECUTIVE_DAYS.equals(preference.type()))) {
                issues.add("排班偏好类型无效");
            } else if (preference.weight() < 1 || preference.weight() > 10 || !types.add(preference.type())) {
                issues.add("排班偏好权重须为 1 至 10，且同类偏好不能重复");
            }
        }
    }

    private static String label(Slot slot) {
        return slot.department() + " " + slot.doctorId() + " " + slot.date()
                + ("AM".equals(slot.timeSlot()) ? " 上午" : " 下午");
    }

    private static List<BoolVar> periodVariables(Map<Slot, BoolVar> variables, String department,
                                                 LocalDate date, String timeSlot) {
        return variables.entrySet().stream().filter(entry -> entry.getKey().department().equals(department)
                && entry.getKey().date().equals(date) && entry.getKey().timeSlot().equals(timeSlot))
                .map(Map.Entry::getValue).toList();
    }

    private static boolean samePeriod(Slot slot, Period period) {
        return slot.department().equals(period.department()) && slot.date().equals(period.date())
                && slot.timeSlot().equals(period.timeSlot());
    }

    private static Set<Slot> toSlots(String department, List<SlotRef> refs) {
        var slots = new LinkedHashSet<Slot>();
        for (SlotRef ref : present(refs)) {
            slots.add(new Slot(department, ref.doctorId(), ref.date(), ref.timeSlot()));
        }
        return slots;
    }

    private static boolean validPeriod(LocalDate weekStart, LocalDate date, String timeSlot) {
        if (date == null || (!"AM".equals(timeSlot) && !"PM".equals(timeSlot))) {
            return false;
        }
        long days = ChronoUnit.DAYS.between(weekStart, date);
        return days >= 0 && days < 7;
    }

    private static boolean validCapacity(int capacity) {
        return capacity > 0 && capacity <= MAX_CAPACITY;
    }

    private static String safe(String text) {
        return text.replaceAll("[^A-Za-z0-9_]", "_");
    }

    private static <T> List<T> present(List<T> values) {
        return values == null ? List.of() : values;
    }
}
