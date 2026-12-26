package com.neusoft.triage.schedule;

import static org.assertj.core.api.Assertions.assertThat;

import com.neusoft.triage.agent.ScheduleRuleInterpreter.Doctor;
import com.neusoft.triage.schedule.JointScheduleSolver.DepartmentAssignment;
import com.neusoft.triage.schedule.JointScheduleSolver.DepartmentRequest;
import com.neusoft.triage.schedule.JointScheduleSolver.GlobalConstraints;
import com.neusoft.triage.schedule.ScheduleRules.Coverage;
import com.neusoft.triage.schedule.ScheduleRules.Preference;
import com.neusoft.triage.schedule.ScheduleRules.SlotRef;
import java.time.LocalDate;
import java.util.List;
import java.util.Map;
import org.junit.jupiter.api.Test;

class JointScheduleSolverTest {
    private static final LocalDate MONDAY = LocalDate.of(2026, 12, 21);
    private static final String FIRST = "DOC_001";
    private static final String SECOND = "DOC_002";

    @Test
    void balancesWorkloadAcrossDoctorsInTheJointPlan() {
        var rules = rules(List.of(), List.of(new Coverage(MONDAY, "AM", 1),
                        new Coverage(MONDAY.plusDays(1), "AM", 1)),
                2, 10, List.of(new Preference(ScheduleRules.BALANCE_WORKLOAD, 5)));

        var plan = solve(List.of(department("皮肤科", List.of(FIRST, SECOND), rules)),
                new GlobalConstraints(2, null, null, List.of()), List.of());

        assertThat(plan.issues()).isEmpty();
        assertThat(plan.slots()).hasSize(2);
        assertThat(plan.slots()).extracting(item -> item.assignment().doctorId()).containsExactlyInAnyOrder(FIRST, SECOND);
    }

    @Test
    void prefersTheDoctorWithLowerHistoricalAttendance() {
        var rules = rules(List.of(), List.of(new Coverage(MONDAY, "AM", 1)), 2, 10, List.of());

        var plan = solve(List.of(department("皮肤科", List.of(FIRST, SECOND), rules)),
                new GlobalConstraints(2, null, null, List.of(), Map.of(FIRST, 30, SECOND, 2)), List.of());

        assertThat(plan.issues()).isEmpty();
        assertThat(plan.slots()).singleElement()
                .extracting(item -> item.assignment().doctorId()).isEqualTo(SECOND);
    }

    @Test
    void appliesPerDoctorCapacityOverridesAndPreservesLockedCapacities() {
        var rules = new ScheduleRules(List.of(), List.of(), List.of(new Coverage(MONDAY, "AM", 2)),
                2, 12, List.of(), null, null, Map.of(FIRST, 8));
        var locked = new DepartmentAssignment("皮肤科", new ScheduleRules.Assignment(FIRST, MONDAY, "AM", 8));

        var plan = solve(List.of(department("皮肤科", List.of(FIRST, SECOND), rules)),
                new GlobalConstraints(2, null, null, List.of()), List.of(locked));

        assertThat(plan.issues()).isEmpty();
        assertThat(plan.slots()).containsExactlyInAnyOrder(locked,
                new DepartmentAssignment("皮肤科", new ScheduleRules.Assignment(SECOND, MONDAY, "AM", 12)));
    }

    @Test
    void rejectsSameDoctorFixedForOverlappingDepartments() {
        var mondaySlot = new SlotRef(FIRST, MONDAY, "AM");
        var departments = List.of(
                department("皮肤科", List.of(FIRST), rules(List.of(mondaySlot), List.of(), 2, 10, List.of())),
                department("全科", List.of(FIRST), rules(List.of(mondaySlot), List.of(), 2, 10, List.of())));

        var plan = solve(departments, new GlobalConstraints(4, null, null, List.of()), List.of());

        assertThat(plan.slots()).isEmpty();
        assertThat(plan.issues()).singleElement().asString().contains("班次", "冲突");
    }

    @Test
    void appliesHardConsecutiveDayRotationToTheSharedDoctorPool() {
        var departments = List.of(department("皮肤科", List.of(FIRST), rules(List.of(), List.of(
                new Coverage(MONDAY, "AM", 1), new Coverage(MONDAY.plusDays(1), "AM", 1)), 2, 10, List.of())));

        var plan = solve(departments, new GlobalConstraints(4, 1, null, List.of()), List.of());

        assertThat(plan.slots()).isEmpty();
        assertThat(plan.issues()).singleElement().asString().contains("最多连续出诊 1 天", "冲突");
    }

    @Test
    void respectsWeeklyRestDaysAndPreservesLockedSlots() {
        var rules = rules(List.of(), List.of(new Coverage(MONDAY, "AM", 1),
                        new Coverage(MONDAY.plusDays(1), "AM", 1), new Coverage(MONDAY.plusDays(2), "AM", 1)),
                4, 10, List.of());
        var department = department("皮肤科", List.of(FIRST, SECOND), rules);
        var locked = new DepartmentAssignment("皮肤科",
                new ScheduleRules.Assignment(FIRST, MONDAY, "AM", 10));
        var plan = solve(List.of(department), new GlobalConstraints(4, 2, 4, List.of()), List.of(locked));

        assertThat(plan.issues()).isEmpty();
        assertThat(plan.slots()).contains(locked);
        assertThat(plan.slots()).extracting(item -> item.assignment().doctorId()).contains(FIRST, SECOND);
    }

    private static JointScheduleSolver.Result solve(List<DepartmentRequest> departments,
                                                    GlobalConstraints constraints,
                                                    List<DepartmentAssignment> locked) {
        return JointScheduleSolver.solve(MONDAY, departments, constraints, locked);
    }

    private static DepartmentRequest department(String name, List<String> doctorIds, ScheduleRules rules) {
        var doctors = doctorIds.stream().map(id -> new Doctor(id, id)).toList();
        return new DepartmentRequest(name, doctorIds, doctors, rules);
    }

    private static ScheduleRules rules(List<SlotRef> fixed, List<Coverage> coverage, int maximum, int capacity,
                                       List<Preference> preferences) {
        return new ScheduleRules(fixed, List.of(), coverage, maximum, capacity, preferences);
    }
}
