package com.neusoft.triage.schedule;

import com.neusoft.triage.schedule.ScheduleRules.Assignment;
import com.neusoft.triage.schedule.ScheduleRules.Coverage;
import com.neusoft.triage.schedule.ScheduleRules.Preference;
import com.neusoft.triage.schedule.ScheduleRules.SlotRef;
import com.neusoft.triage.agent.ScheduleRuleInterpreter.Doctor;
import java.time.DayOfWeek;
import java.time.LocalDate;
import java.time.temporal.ChronoUnit;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.regex.Pattern;

public final class ScheduleSolver {
    private static final int MAX_DOCTORS = 40;
    private static final int PERIODS_PER_WEEK = 14;
    private static final int MAX_CAPACITY = 10_000;
    private static final Pattern DOCTOR_ID = Pattern.compile("[A-Za-z0-9_-]{1,64}");
    private static final Comparator<Period> PERIOD_ORDER = Comparator.comparing(Period::date).thenComparing(Period::timeSlot);
    private static final Comparator<Assignment> ASSIGNMENT_ORDER = Comparator.comparing(Assignment::date)
            .thenComparing(Assignment::timeSlot).thenComparing(Assignment::doctorId);

    public record Result(List<Assignment> slots, List<String> issues) {}

    private record Period(LocalDate date, String timeSlot) {
        SlotRef withDoctor(String doctorId) {
            return new SlotRef(doctorId, date, timeSlot);
        }

        String label() {
            return date + ("AM".equals(timeSlot) ? " 上午" : " 下午");
        }
    }

    private record Problem(List<String> doctors, Set<SlotRef> fixed, Set<SlotRef> unavailable,
                           Map<Period, Integer> coverage, int maxShifts, List<String> issues) {}

    private ScheduleSolver() {}

    public static Result solve(LocalDate weekStart, List<String> doctorIds, ScheduleRules rules) {
        if (rules != null && (rules.maxConsecutiveDays() != null || rules.minRestDaysPerWeek() != null)) {
            List<Doctor> doctors = doctorIds == null ? List.of()
                    : doctorIds.stream().map(id -> new Doctor(id, id)).toList();
            var group = JointScheduleSolver.solve(weekStart,
                    List.of(new JointScheduleSolver.DepartmentRequest("SINGLE", doctorIds, doctors, rules)),
                    new JointScheduleSolver.GlobalConstraints(rules.maxShiftsPerDoctor(), rules.maxConsecutiveDays(),
                            rules.minRestDaysPerWeek(), rules.preferences()), List.of());
            return new Result(group.slots().stream().map(JointScheduleSolver.DepartmentAssignment::assignment).toList(),
                    group.issues());
        }
        var problem = prepare(weekStart, doctorIds, rules);
        if (!problem.issues().isEmpty()) {
            return new Result(List.of(), List.copyOf(problem.issues()));
        }
        if (problem.doctors().stream().anyMatch(doctor -> rules.capacityFor(doctor) == null)) {
            return new Result(List.of(), List.of("请指定每班号源容量，范围为 1 至 10000"));
        }

        var doctorLoad = new HashMap<String, Integer>();
        var fixedCoverage = new HashMap<Period, Integer>();
        for (SlotRef slot : problem.fixed()) {
            doctorLoad.merge(slot.doctorId(), 1, Integer::sum);
            fixedCoverage.merge(period(slot), 1, Integer::sum);
        }
        List<Period> periods = problem.coverage().keySet().stream()
                .filter(period -> fixedCoverage.getOrDefault(period, 0) < problem.coverage().get(period)).toList();
        int periodBase = 1 + problem.doctors().size();
        int sink = periodBase + periods.size();
        var flow = new Matches(sink + 1);
        int totalRequired = 0;
        for (int d = 0; d < problem.doctors().size(); d++) {
            String doctor = problem.doctors().get(d);
            flow.add(0, d + 1, problem.maxShifts() - doctorLoad.getOrDefault(doctor, 0));
        }
        for (int p = 0; p < periods.size(); p++) {
            Period period = periods.get(p);
            int required = problem.coverage().get(period);
            int fixed = fixedCoverage.getOrDefault(period, 0);
            int available = fixed;
            for (int d = 0; d < problem.doctors().size(); d++) {
                String doctor = problem.doctors().get(d);
                SlotRef slot = period.withDoctor(doctor);
                if (flow.capacity(0, d + 1) > 0 && !problem.fixed().contains(slot) && !problem.unavailable().contains(slot)) {
                    flow.add(d + 1, periodBase + p, 1);
                    available++;
                }
            }
            if (available < required) {
                problem.issues().add(period.label() + "要求至少 " + required + " 名医生，可安排 " + available + " 名");
            }
            flow.add(periodBase + p, sink, required - fixed);
            totalRequired += required - fixed;
        }
        if (!problem.issues().isEmpty()) {
            return new Result(List.of(), List.copyOf(problem.issues()));
        }

        int matched = flow.fill(0, sink);
        if (matched < totalRequired) {
            problem.issues().add("在不可排班时段和每名医生每周最多 " + problem.maxShifts()
                    + " 班的限制下，需要补足 " + totalRequired + " 个班次，最多可补足 " + matched + " 个");
            for (int p = 0; p < periods.size(); p++) {
                int shortage = flow.capacity(periodBase + p, sink);
                if (shortage > 0) {
                    Period period = periods.get(p);
                    int required = problem.coverage().get(period);
                    problem.issues().add(period.label() + "要求至少 " + required + " 名医生，本次分配 "
                            + (required - shortage) + " 名，缺 " + shortage + " 名");
                }
            }
            return new Result(List.of(), List.copyOf(problem.issues()));
        }

        var slots = new ArrayList<Assignment>();
        for (SlotRef slot : problem.fixed()) {
            slots.add(assignment(slot, rules.capacityFor(slot.doctorId())));
        }
        for (int d = 0; d < problem.doctors().size(); d++) {
            for (int p = 0; p < periods.size(); p++) {
                if (flow.capacity(periodBase + p, d + 1) == 1) {
                    String doctorId = problem.doctors().get(d);
                    slots.add(assignment(periods.get(p).withDoctor(doctorId), rules.capacityFor(doctorId)));
                }
            }
        }
        slots.sort(ASSIGNMENT_ORDER);
        return new Result(optimize(slots, problem, present(rules.preferences())), List.of());
    }

    public static List<String> validate(LocalDate weekStart, List<String> doctorIds, ScheduleRules rules,
                                        List<Assignment> assignments) {
        if (rules != null && (rules.maxConsecutiveDays() != null || rules.minRestDaysPerWeek() != null)) {
            List<Doctor> doctors = doctorIds == null ? List.of()
                    : doctorIds.stream().map(id -> new Doctor(id, id)).toList();
            var department = new JointScheduleSolver.DepartmentRequest("SINGLE", doctorIds, doctors, rules);
            var global = new JointScheduleSolver.GlobalConstraints(rules.maxShiftsPerDoctor(), rules.maxConsecutiveDays(),
                    rules.minRestDaysPerWeek(), rules.preferences());
            var assigned = assignments == null ? List.<JointScheduleSolver.DepartmentAssignment>of()
                    : assignments.stream().map(slot -> new JointScheduleSolver.DepartmentAssignment("SINGLE", slot)).toList();
            return JointScheduleSolver.validate(weekStart, List.of(department), global, List.of(), assigned);
        }
        var problem = prepare(weekStart, doctorIds, rules);
        if (!problem.issues().isEmpty()) {
            return List.copyOf(problem.issues());
        }
        var issues = problem.issues();
        if (assignments == null || assignments.isEmpty()) {
            return List.of("排班表至少需要 1 个班次");
        }
        if (assignments.size() > PERIODS_PER_WEEK * problem.doctors().size()) {
            return List.of("排班表包含 " + assignments.size() + " 个班次，超过本周医生可安排的班次数");
        }
        var doctors = new HashSet<>(problem.doctors());
        var actual = new HashSet<SlotRef>();
        var doctorLoad = new HashMap<String, Integer>();
        var actualCoverage = new HashMap<Period, Integer>();
        for (Assignment assignment : assignments) {
            SlotRef slot = assignment == null ? null : new SlotRef(assignment.doctorId(), assignment.date(), assignment.timeSlot());
            if (!validSlot(weekStart, doctors, slot, "排班表", issues)) {
                continue;
            }
            if (!actual.add(slot)) {
                issues.add("重复安排 " + slotLabel(slot));
                continue;
            }
            if (problem.unavailable().contains(slot)) {
                issues.add(slotLabel(slot) + "不可排班");
            }
            if (!validCapacity(assignment.capacity())) {
                issues.add(slotLabel(slot) + "号源容量必须在 1 至 10000 之间，当前为 " + assignment.capacity());
            }
            doctorLoad.merge(slot.doctorId(), 1, Integer::sum);
            actualCoverage.merge(period(slot), 1, Integer::sum);
        }
        for (SlotRef slot : problem.fixed()) {
            if (!actual.contains(slot)) {
                issues.add("缺少固定班次 " + slotLabel(slot));
            }
        }
        for (var coverage : problem.coverage().entrySet()) {
            int actualCount = actualCoverage.getOrDefault(coverage.getKey(), 0);
            if (actualCount < coverage.getValue()) {
                issues.add(coverage.getKey().label() + "要求至少 " + coverage.getValue() + " 名医生，已安排 " + actualCount + " 名");
            }
        }
        checkWorkload(problem.doctors(), doctorLoad, problem.maxShifts(), issues);
        return List.copyOf(issues);
    }

    private static Problem prepare(LocalDate weekStart, List<String> doctorIds, ScheduleRules rules) {
        var issues = new ArrayList<String>();
        Set<String> candidates = new HashSet<>();
        Set<SlotRef> fixed = new LinkedHashSet<>();
        Set<SlotRef> unavailable = new LinkedHashSet<>();
        Map<Period, Integer> coverage = new TreeMap<>(PERIOD_ORDER);
        int max = rules == null || rules.maxShiftsPerDoctor() == null ? PERIODS_PER_WEEK : rules.maxShiftsPerDoctor();
        if (weekStart == null || weekStart.getDayOfWeek() != DayOfWeek.MONDAY) {
            issues.add("排班周须从星期一开始，当前为 " + weekStart);
        }
        if (doctorIds == null || doctorIds.isEmpty() || doctorIds.size() > MAX_DOCTORS) {
            issues.add("请选择 1 至 " + MAX_DOCTORS + " 名排班医生");
        } else {
            for (String id : doctorIds) {
                if (id == null || !DOCTOR_ID.matcher(id).matches() || !candidates.add(id)) {
                    issues.add("排班医生编号格式无效或重复：" + id);
                }
            }
        }
        if (rules == null) {
            issues.add("请提供排班规则");
        } else {
            if (max < 0 || max > PERIODS_PER_WEEK) {
                issues.add("每名医生每周最多班次数须在 0 至 14 之间，当前为 " + max);
            }
            if (rules.capacity() != null && !validCapacity(rules.capacity())) {
                issues.add("每班号源容量必须在 1 至 10000 之间，当前为 " + rules.capacity());
            }
            for (var entry : rules.doctorCapacities().entrySet()) {
                String doctorId = entry.getKey();
                Integer doctorCapacity = entry.getValue();
                if (doctorId == null || !candidates.contains(doctorId)) {
                    issues.add("单独设置号源数的医生必须属于候选医生：" + doctorId);
                }
                if (doctorCapacity == null || !validCapacity(doctorCapacity)) {
                    issues.add("医生单独设置的号源容量必须在 1 至 10000 之间：" + doctorId);
                }
            }
            var preferences = present(rules.preferences());
            if (preferences.size() > 2) {
                issues.add("首版最多支持 2 项排班偏好");
            }
            var preferenceTypes = new HashSet<String>();
            for (Preference preference : preferences) {
                if (preference == null || (!ScheduleRules.BALANCE_WORKLOAD.equals(preference.type())
                        && !ScheduleRules.AVOID_CONSECUTIVE_DAYS.equals(preference.type()))) {
                    issues.add("排班偏好类型无效：" + preference);
                } else if (preference.weight() < 1 || preference.weight() > 10) {
                    issues.add("排班偏好权重须在 1 至 10 之间：" + preference.type());
                } else if (!preferenceTypes.add(preference.type())) {
                    issues.add("排班偏好重复：" + preference.type());
                }
            }
            if (present(rules.fixed()).isEmpty() && present(rules.coverage()).isEmpty()) {
                issues.add("至少提供 1 条时段覆盖要求或固定班次");
            }
        }
        var doctors = candidates.stream().sorted().toList();
        var problem = new Problem(doctors, fixed, unavailable, coverage, max, issues);
        if (!issues.isEmpty()) {
            return problem;
        }

        readSlotRefs(weekStart, candidates, present(rules.fixed()), fixed, "固定班次", issues);
        readSlotRefs(weekStart, candidates, present(rules.unavailable()), unavailable, "不可排班", issues);
        var fixedLoad = new HashMap<String, Integer>();
        for (SlotRef slot : fixed) {
            if (unavailable.contains(slot)) {
                issues.add(slotLabel(slot) + "同时被设为固定班次和不可排班");
            }
            fixedLoad.merge(slot.doctorId(), 1, Integer::sum);
        }
        checkWorkload(doctors, fixedLoad, max, issues);
        var coverageRules = present(rules.coverage());
        if (coverageRules.size() > PERIODS_PER_WEEK) {
            issues.add("本周只有 14 个时段，收到 " + coverageRules.size() + " 条覆盖要求");
            return problem;
        }
        for (Coverage item : coverageRules) {
            if (item == null || !validPeriod(weekStart, item.date(), item.timeSlot())) {
                issues.add("覆盖要求的日期或时段无效：" + item + "，请使用本周日期和 AM、PM");
                continue;
            }
            var period = new Period(item.date(), item.timeSlot());
            if (item.minimumDoctors() < 1) {
                issues.add(period.label() + "最少医生数须大于 0，当前为 " + item.minimumDoctors());
                continue;
            }
            if (item.minimumDoctors() > candidates.size()) {
                issues.add(period.label() + "要求至少 " + item.minimumDoctors() + " 名医生，已选候选医生 " + candidates.size() + " 名");
                continue;
            }
            if (coverage.putIfAbsent(period, item.minimumDoctors()) != null) {
                issues.add(period.label() + "的覆盖要求重复");
            }
        }
        return problem;
    }

    private static void readSlotRefs(LocalDate weekStart, Set<String> doctors, List<SlotRef> input, Set<SlotRef> output,
                                     String label, List<String> issues) {
        if (input.size() > PERIODS_PER_WEEK * doctors.size()) {
            issues.add(label + "共有 " + input.size() + " 项，超过本周医生可安排的班次数");
            return;
        }
        for (SlotRef slot : input) {
            if (validSlot(weekStart, doctors, slot, label, issues) && !output.add(slot)) {
                issues.add(label + "重复：" + slotLabel(slot));
            }
        }
    }

    private static boolean validSlot(LocalDate weekStart, Set<String> doctors, SlotRef slot, String label, List<String> issues) {
        if (slot == null || !validPeriod(weekStart, slot.date(), slot.timeSlot()) || !doctors.contains(slot.doctorId())) {
            issues.add(label + "的医生、日期或时段无效：" + slot + "，请使用候选医生、本周日期和 AM、PM");
            return false;
        }
        return true;
    }

    private static boolean validPeriod(LocalDate weekStart, LocalDate date, String timeSlot) {
        if (date == null || (!"AM".equals(timeSlot) && !"PM".equals(timeSlot))) {
            return false;
        }
        long days = ChronoUnit.DAYS.between(weekStart, date);
        return days >= 0 && days < 7;
    }

    private static void checkWorkload(List<String> doctors, Map<String, Integer> workload, int max, List<String> issues) {
        for (String doctor : doctors) {
            int shifts = workload.getOrDefault(doctor, 0);
            if (shifts > max) {
                issues.add(doctor + "每周最多 " + max + " 班，已安排 " + shifts + " 班");
            }
        }
    }

    private static Period period(SlotRef slot) {
        return new Period(slot.date(), slot.timeSlot());
    }

    private static String slotLabel(SlotRef slot) {
        return slot.doctorId() + " " + period(slot).label();
    }

    private static Assignment assignment(SlotRef slot, int capacity) {
        return new Assignment(slot.doctorId(), slot.date(), slot.timeSlot(), capacity);
    }

    private static List<Assignment> optimize(List<Assignment> initial, Problem problem, List<Preference> preferences) {
        if (preferences.isEmpty()) {
            return List.copyOf(initial);
        }
        var assignments = new ArrayList<>(initial);
        long currentScore = score(assignments, problem.doctors(), preferences);
        for (int pass = 0; pass < 100; pass++) {
            int bestIndex = -1;
            Assignment bestAssignment = null;
            long bestScore = currentScore;
            for (int index = 0; index < assignments.size(); index++) {
                Assignment current = assignments.get(index);
                SlotRef currentSlot = new SlotRef(current.doctorId(), current.date(), current.timeSlot());
                if (problem.fixed().contains(currentSlot)) {
                    continue;
                }
                for (String doctorId : problem.doctors()) {
                    if (doctorId.equals(current.doctorId())) {
                        continue;
                    }
                    SlotRef replacementSlot = new SlotRef(doctorId, current.date(), current.timeSlot());
                    if (problem.unavailable().contains(replacementSlot) || containsSlot(assignments, replacementSlot)) {
                        continue;
                    }
                    var candidate = new ArrayList<>(assignments);
                    candidate.set(index, new Assignment(doctorId, current.date(), current.timeSlot(), current.capacity()));
                    if (load(candidate, doctorId) > problem.maxShifts()) {
                        continue;
                    }
                    long candidateScore = score(candidate, problem.doctors(), preferences);
                    if (candidateScore < bestScore) {
                        bestIndex = index;
                        bestAssignment = candidate.get(index);
                        bestScore = candidateScore;
                    }
                }
            }
            if (bestIndex < 0) {
                break;
            }
            assignments.set(bestIndex, bestAssignment);
            currentScore = bestScore;
        }
        assignments.sort(ASSIGNMENT_ORDER);
        return List.copyOf(assignments);
    }

    private static long score(List<Assignment> assignments, List<String> doctors, List<Preference> preferences) {
        long score = 0;
        for (Preference preference : preferences) {
            if (ScheduleRules.BALANCE_WORKLOAD.equals(preference.type())) {
                long workloadScore = 0;
                for (String doctor : doctors) {
                    int shifts = load(assignments, doctor);
                    workloadScore += (long) shifts * shifts;
                }
                score += workloadScore * preference.weight();
            } else if (ScheduleRules.AVOID_CONSECUTIVE_DAYS.equals(preference.type())) {
                score += consecutiveDayPairs(assignments) * (long) preference.weight();
            }
        }
        return score;
    }

    private static int consecutiveDayPairs(List<Assignment> assignments) {
        var daysByDoctor = new HashMap<String, Set<LocalDate>>();
        for (Assignment assignment : assignments) {
            daysByDoctor.computeIfAbsent(assignment.doctorId(), ignored -> new HashSet<>()).add(assignment.date());
        }
        int pairs = 0;
        for (Set<LocalDate> dates : daysByDoctor.values()) {
            for (LocalDate date : dates) {
                if (dates.contains(date.plusDays(1))) {
                    pairs++;
                }
            }
        }
        return pairs;
    }

    private static int load(List<Assignment> assignments, String doctorId) {
        return (int) assignments.stream().filter(assignment -> doctorId.equals(assignment.doctorId())).count();
    }

    private static boolean containsSlot(List<Assignment> assignments, SlotRef slot) {
        return assignments.stream().anyMatch(assignment -> assignment.doctorId().equals(slot.doctorId())
                && assignment.date().equals(slot.date()) && assignment.timeSlot().equals(slot.timeSlot()));
    }

    private static boolean validCapacity(int capacity) {
        return capacity > 0 && capacity <= MAX_CAPACITY;
    }

    private static <T> List<T> present(List<T> list) {
        return list == null ? List.of() : list;
    }

    // Residual capacities let an augmenting path move an earlier assignment to another doctor.
    private static final class Matches {
        private final int[][] residual;

        Matches(int nodes) {
            residual = new int[nodes][nodes];
        }

        void add(int from, int to, int capacity) {
            residual[from][to] = capacity;
        }

        int capacity(int from, int to) {
            return residual[from][to];
        }

        int fill(int source, int sink) {
            int matches = 0;
            int[] parent = new int[residual.length];
            while (path(source, sink, parent)) {
                for (int node = sink; node != source; node = parent[node]) {
                    residual[parent[node]][node]--;
                    residual[node][parent[node]]++;
                }
                matches++;
            }
            return matches;
        }

        private boolean path(int source, int sink, int[] parent) {
            Arrays.fill(parent, -1);
            parent[source] = source;
            var queue = new ArrayDeque<Integer>();
            queue.add(source);
            while (!queue.isEmpty()) {
                int from = queue.remove();
                for (int to = 0; to < residual.length; to++) {
                    if (parent[to] < 0 && residual[from][to] > 0) {
                        parent[to] = from;
                        if (to == sink) {
                            return true;
                        }
                        queue.add(to);
                    }
                }
            }
            return false;
        }
    }
}
