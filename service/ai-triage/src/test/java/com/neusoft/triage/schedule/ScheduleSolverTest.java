package com.neusoft.triage.schedule;

import static org.assertj.core.api.Assertions.assertThat;

import com.neusoft.triage.schedule.ScheduleRules.Assignment;
import com.neusoft.triage.schedule.ScheduleRules.Coverage;
import com.neusoft.triage.schedule.ScheduleRules.SlotRef;
import java.time.LocalDate;
import java.util.List;
import java.util.Map;
import java.util.stream.IntStream;
import org.junit.jupiter.api.Test;

class ScheduleSolverTest {
    private static final LocalDate MONDAY = LocalDate.of(2026, 12, 21);
    private static final LocalDate TUESDAY = MONDAY.plusDays(1);
    private static final String FIRST = "DOC_001";
    private static final String SECOND = "DOC_002";
    private static final String THIRD = "DOC_003";

    @Test
    void reassignsAnEarlierShiftWhenTheOnlyDoctorForTheNextShiftIsAtTheirLimit() {
        var rules = new ScheduleRules(null, List.of(new SlotRef(SECOND, TUESDAY, "AM")),
                List.of(new Coverage(MONDAY, "AM", 1), new Coverage(TUESDAY, "AM", 1)), 1, 15);

        var solved = ScheduleSolver.solve(MONDAY, List.of(SECOND, FIRST), rules);

        assertThat(solved.issues()).isEmpty();
        assertThat(solved.slots()).containsExactly(new Assignment(SECOND, MONDAY, "AM", 15),
                new Assignment(FIRST, TUESDAY, "AM", 15));
        assertThat(ScheduleSolver.solve(MONDAY, List.of(FIRST, SECOND), rules)).isEqualTo(solved);
        assertThat(ScheduleSolver.validate(MONDAY, List.of(FIRST, SECOND), rules, solved.slots())).isEmpty();
    }

    @Test
    void fixedAssignmentsSatisfyCoverageAndConsumeWeeklyCapacity() {
        var rules = new ScheduleRules(List.of(new SlotRef(FIRST, MONDAY, "AM")), null,
                List.of(new Coverage(MONDAY, "AM", 2), new Coverage(TUESDAY, "PM", 1)), 1, 20);

        var solved = ScheduleSolver.solve(MONDAY, List.of(THIRD, FIRST, SECOND), rules);

        assertThat(solved.issues()).isEmpty();
        assertThat(solved.slots()).containsExactly(new Assignment(FIRST, MONDAY, "AM", 20),
                new Assignment(SECOND, MONDAY, "AM", 20), new Assignment(THIRD, TUESDAY, "PM", 20));
    }

    @Test
    void appliesPerDoctorCapacityOverridesToEveryGeneratedShift() {
        var rules = new ScheduleRules(null, null, List.of(new Coverage(MONDAY, "AM", 2)), 2, 12,
                List.of(), null, null, Map.of(FIRST, 8));

        var solved = ScheduleSolver.solve(MONDAY, List.of(FIRST, SECOND), rules);

        assertThat(solved.issues()).isEmpty();
        assertThat(solved.slots()).containsExactly(new Assignment(FIRST, MONDAY, "AM", 8),
                new Assignment(SECOND, MONDAY, "AM", 12));
        assertThat(ScheduleSolver.validate(MONDAY, List.of(FIRST, SECOND), rules, List.of(
                new Assignment(FIRST, MONDAY, "AM", 9), new Assignment(SECOND, MONDAY, "AM", 12)))).isEmpty();
    }

    @Test
    void explainsSlotShortageAndCollectiveWorkloadConflict() {
        var slotConflict = new ScheduleRules(null, List.of(new SlotRef(SECOND, MONDAY, "AM")),
                List.of(new Coverage(MONDAY, "AM", 2)), 2, 10);
        var shortage = ScheduleSolver.solve(MONDAY, List.of(FIRST, SECOND), slotConflict);
        assertThat(shortage.slots()).isEmpty();
        assertThat(shortage.issues()).singleElement().asString().contains("2026-12-21 上午", "至少 2", "可安排 1");

        // Aggregate capacity is enough, but only FIRST can cover either constrained morning.
        var conflict = new ScheduleRules(null, List.of(new SlotRef(SECOND, MONDAY, "AM"), new SlotRef(SECOND, TUESDAY, "AM")),
                List.of(new Coverage(MONDAY, "AM", 1), new Coverage(TUESDAY, "AM", 1)), 1, 10);
        var blocked = ScheduleSolver.solve(MONDAY, List.of(FIRST, SECOND), conflict);
        assertThat(blocked.slots()).isEmpty();
        assertThat(blocked.issues()).hasSize(2);
        assertThat(blocked.issues().get(0)).contains("需要补足 2", "最多可补足 1");
        assertThat(blocked.issues().get(1)).contains("2026-12-22 上午", "至少 1", "缺 1");
    }

    @Test
    void identifiesConflictingFixedAssignmentsWithTheDoctorAndPeriod() {
        var slot = new SlotRef(FIRST, MONDAY, "PM");
        var rules = new ScheduleRules(List.of(slot), List.of(slot), null, 0, 10);

        var solved = ScheduleSolver.solve(MONDAY, List.of(FIRST), rules);

        assertThat(solved.slots()).isEmpty();
        assertThat(solved.issues()).anySatisfy(issue -> assertThat(issue).contains(FIRST, "2026-12-21 下午", "固定班次和不可排班"));
        assertThat(solved.issues()).anySatisfy(issue -> assertThat(issue).contains(FIRST, "最多 0 班", "已安排 1 班"));
    }

    @Test
    void verifiesEditedCapacityAndAllOriginalConstraints() {
        var rules = new ScheduleRules(List.of(new SlotRef(FIRST, MONDAY, "AM")),
                List.of(new SlotRef(SECOND, TUESDAY, "PM")), List.of(new Coverage(TUESDAY, "AM", 1)), 1, 10);

        assertThat(ScheduleSolver.validate(MONDAY, List.of(FIRST, SECOND), rules,
                List.of(new Assignment(FIRST, MONDAY, "AM", 5), new Assignment(SECOND, TUESDAY, "AM", 10_000))))
                .isEmpty();

        var issues = ScheduleSolver.validate(MONDAY, List.of(FIRST, SECOND), rules, List.of(
                new Assignment(SECOND, MONDAY, "AM", 10_001), new Assignment(SECOND, TUESDAY, "PM", 4),
                new Assignment(SECOND, TUESDAY, "PM", 4), new Assignment(THIRD, TUESDAY, "AM", 4)));
        assertThat(issues).anySatisfy(issue -> assertThat(issue).contains("缺少固定班次", FIRST, "2026-12-21 上午"));
        assertThat(issues).anySatisfy(issue -> assertThat(issue).contains(SECOND, "不可排班"));
        assertThat(issues).anySatisfy(issue -> assertThat(issue).contains(SECOND, "最多 1 班", "已安排 2 班"));
        assertThat(issues).anySatisfy(issue -> assertThat(issue).contains("2026-12-22 上午", "已安排 0 名"));
        assertThat(issues).anySatisfy(issue -> assertThat(issue).contains("重复安排", SECOND));
        assertThat(issues).anySatisfy(issue -> assertThat(issue).contains("号源容量", "10001"));
        assertThat(issues).anySatisfy(issue -> assertThat(issue).contains("医生、日期或时段无效", THIRD));
    }

    @Test
    void rejectsAbsentRulesMissingGenerationCapacityAndInvalidWeekPeriods() {
        var empty = new ScheduleRules(null, null, null, null, 10);
        assertThat(ScheduleSolver.solve(MONDAY, List.of(FIRST), empty).issues()).singleElement().asString().contains("至少提供");

        var noCapacity = new ScheduleRules(List.of(new SlotRef(FIRST, MONDAY, "AM")), null, null, null, null);
        assertThat(ScheduleSolver.solve(MONDAY, List.of(FIRST), noCapacity).issues()).singleElement().asString().contains("请指定每班号源容量");
        assertThat(ScheduleSolver.validate(MONDAY, List.of(FIRST), noCapacity, List.of())).containsExactly("排班表至少需要 1 个班次");
        assertThat(ScheduleSolver.validate(MONDAY, List.of(FIRST), noCapacity, List.of(new Assignment(FIRST, MONDAY, "AM", 3)))).isEmpty();

        var badSlots = new ScheduleRules(List.of(new SlotRef(FIRST, MONDAY.plusWeeks(1), "AM"),
                new SlotRef(FIRST, MONDAY, "夜班")), null, null, null, 10);
        assertThat(ScheduleSolver.solve(MONDAY, List.of(FIRST), badSlots).issues()).hasSize(2);
        assertThat(ScheduleSolver.solve(TUESDAY, List.of(FIRST), noCapacity).issues()).containsExactly("排班周须从星期一开始，当前为 2026-12-22");
        assertThat(ScheduleSolver.solve(MONDAY, List.of(FIRST, "DOC invalid"), noCapacity).issues())
                .containsExactly("排班医生编号格式无效或重复：DOC invalid");
    }

    @Test
    void handlesTheEntireCandidateSetAndWeeklyGridWithTheDefaultMax() {
        var doctors = IntStream.rangeClosed(1, 40).mapToObj(i -> "DOC_" + i).toList();
        var cover = IntStream.range(0, 14)
                .mapToObj(i -> new Coverage(MONDAY.plusDays(i / 2), i % 2 == 0 ? "AM" : "PM", doctors.size())).toList();
        var rules = new ScheduleRules(null, null, cover, null, 1);

        var solved = ScheduleSolver.solve(MONDAY, doctors, rules);

        assertThat(solved.issues()).isEmpty();
        assertThat(solved.slots()).hasSize(560);
        assertThat(ScheduleSolver.validate(MONDAY, doctors, rules, solved.slots())).isEmpty();
    }
}
