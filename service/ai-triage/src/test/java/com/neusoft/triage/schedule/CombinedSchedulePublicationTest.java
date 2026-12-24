package com.neusoft.triage.schedule;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyList;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.when;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.neusoft.triage.ApiException;
import com.neusoft.triage.agent.CombinedSchedulePlanningAgent;
import com.neusoft.triage.agent.CombinedScheduleRuleInterpreter;
import com.neusoft.triage.agent.ScheduleRuleInterpreter.Doctor;
import com.neusoft.triage.schedule.JointScheduleSolver.DepartmentAssignment;
import com.neusoft.triage.schedule.ScheduleRules.Assignment;
import com.neusoft.triage.schedule.ScheduleRules.Coverage;
import com.neusoft.triage.schedule.ScheduleRules.Preference;
import java.nio.charset.StandardCharsets;
import java.time.DayOfWeek;
import java.time.LocalDate;
import java.time.ZoneId;
import java.time.temporal.TemporalAdjusters;
import java.util.List;
import java.util.Map;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.core.io.ClassPathResource;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.test.context.bean.override.mockito.MockitoBean;

@SpringBootTest(properties = {
        "spring.datasource.url=jdbc:h2:mem:combined-schedule;MODE=MySQL;DB_CLOSE_DELAY=-1",
        "spring.datasource.username=sa", "spring.datasource.password=",
        "spring.sql.init.mode=never", "triage.internal-token=test-combined-schedule"
})
class CombinedSchedulePublicationTest {
    private static final LocalDate MONDAY = LocalDate.now(ZoneId.of("Asia/Shanghai"))
            .with(TemporalAdjusters.next(DayOfWeek.MONDAY));
    private static final String SKIN = "皮肤科";
    private static final String GENERAL = "全科";
    private static final String DOC_A = "DOC_TEST_A";
    private static final String DOC_B = "DOC_TEST_B";
    private static final List<Doctor> DOCTORS_A = List.of(new Doctor(DOC_A, "林舒宁"));
    private static final List<Doctor> DOCTORS_B = List.of(new Doctor(DOC_B, "周承远"));

    @Autowired private CombinedScheduleService combined;
    @Autowired private ScheduleService schedules;
    @Autowired private JdbcTemplate database;
    @Autowired private ObjectMapper json;
    @MockitoBean private CombinedScheduleRuleInterpreter interpreter;
    @MockitoBean private CombinedSchedulePlanningAgent planner;

    @BeforeEach
    void prepareDatabase() throws Exception {
        for (String resource : List.of("schema.sql", "schedule-schema.sql", "combined-schedule-schema.sql")) {
            String sql = new ClassPathResource(resource).getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" DEFAULT CHARACTER SET utf8mb4", "");
            for (String statement : sql.split(";")) {
                if (!statement.isBlank()) {
                    database.execute(statement);
                }
            }
        }
        for (String table : List.of("ai_triage_booking_requests", "ai_triage_appointment_visits",
                "ai_triage_appointments", "ai_triage_slots", "ai_triage_combined_weekly_schedule_revisions",
                "ai_triage_combined_weekly_schedules", "ai_triage_weekly_schedule_revisions", "ai_triage_weekly_schedules")) {
            database.update("DELETE FROM " + table);
        }
        mockRules();
        when(planner.plan(eq(MONDAY), anyList(), any(), anyList())).thenAnswer(invocation -> {
            var departments = invocation.<List<CombinedSchedulePlanningAgent.DepartmentInput>>getArgument(1);
            var global = invocation.<CombinedSchedulePlanningAgent.GlobalConstraints>getArgument(2);
            var locked = invocation.<List<DepartmentAssignment>>getArgument(3);
            var requests = departments.stream().map(department -> new JointScheduleSolver.DepartmentRequest(
                    department.department(), department.candidateDoctorIds(), department.doctors(), department.rules())).toList();
            var result = JointScheduleSolver.solve(MONDAY, requests,
                    new JointScheduleSolver.GlobalConstraints(global.maxShiftsPerDoctor(), global.maxConsecutiveDays(),
                            global.minRestDaysPerWeek(), global.preferences()), locked);
            return new CombinedSchedulePlanningAgent.Plan(result.slots(), result.issues(), "联合计划已校验");
        });
    }

    @Test
    void publishesTwoDepartmentsAsOneCombinedRevision() {
        var draft = combined.generate("schedule.admin", request(null, null));
        assertThat(draft.issues()).isEmpty();
        assertThat(draft.plan().schedules()).extracting(ScheduleService.Schedule::department)
                .containsExactlyInAnyOrder(SKIN, GENERAL);
        assertThat(draft.plan().planRevision()).isEqualTo(1);
        assertThat(combined.query(MONDAY).plan()).isEqualTo(draft.plan());

        var published = combined.publish("schedule.admin", new CombinedScheduleService.Publish(MONDAY, 1));

        assertThat(published.plan().status()).isEqualTo("PUBLISHED");
        assertThat(database.queryForObject("SELECT COUNT(*) FROM ai_triage_slots WHERE published = TRUE", Integer.class)).isEqualTo(2);
        assertThat(database.queryForObject("SELECT COUNT(*) FROM ai_triage_weekly_schedules WHERE published_at_ms IS NOT NULL", Integer.class)).isEqualTo(2);
    }

    @Test
    void splitsGlobalDraftIntoIndependentUnpublishedDepartmentDrafts() {
        var draft = combined.generate("schedule.admin", request(null, null));
        assertThat(draft.issues()).isEmpty();

        var split = combined.splitDraft("schedule.admin", new CombinedScheduleService.Split(MONDAY, 1));

        assertThat(split.plan().status()).isEqualTo("SPLIT");
        assertThat(split.plan().planRevision()).isEqualTo(2);
        assertThat(database.queryForObject("SELECT COUNT(*) FROM ai_triage_weekly_schedules", Integer.class)).isEqualTo(2);
        assertThat(database.queryForObject("SELECT COUNT(*) FROM ai_triage_weekly_schedules WHERE published_at_ms IS NOT NULL", Integer.class)).isZero();
        assertThat(database.queryForObject("SELECT COUNT(*) FROM ai_triage_weekly_schedule_revisions", Integer.class)).isEqualTo(2);
        assertThat(database.queryForObject("SELECT COUNT(*) FROM ai_triage_slots WHERE published = TRUE", Integer.class)).isZero();
        assertThat(combined.query(MONDAY).plan().status()).isEqualTo("SPLIT");
        assertThat(combined.splitDraft("schedule.admin", new CombinedScheduleService.Split(MONDAY, 2)).plan().status())
                .isEqualTo("SPLIT");
        assertThatThrownBy(() -> combined.requireWholePlanPublication(MONDAY, SKIN))
                .isInstanceOf(ApiException.class).hasMessageContaining("统一发布");

        var skinDraft = split.plan().schedules().stream().filter(schedule -> schedule.department().equals(SKIN))
                .findFirst().orElseThrow();
        var editedSlots = skinDraft.slots().stream().map(slot -> new Assignment(slot.doctorId(), slot.date(),
                slot.timeSlot(), 8)).toList();
        var saved = schedules.edit("schedule.admin", new ScheduleService.Edit(MONDAY, SKIN,
                skinDraft.revision(), editedSlots)).schedule();
        var overview = combined.query(MONDAY).plan();
        assertThat(overview.status()).isEqualTo("SPLIT");
        assertThat(overview.schedules().stream().filter(schedule -> schedule.department().equals(SKIN))
                .findFirst().orElseThrow().slots()).isEqualTo(saved.slots());

        var published = combined.publish("schedule.admin", new CombinedScheduleService.Publish(MONDAY, 2));
        assertThat(published.plan().status()).isEqualTo("PUBLISHED");
        assertThat(published.plan().schedules().stream().filter(schedule -> schedule.department().equals(SKIN))
                .findFirst().orElseThrow().slots()).isEqualTo(saved.slots());
        assertThat(database.queryForObject("SELECT COUNT(*) FROM ai_triage_weekly_schedules WHERE published_at_ms IS NOT NULL", Integer.class)).isEqualTo(2);
        assertThat(database.queryForObject("SELECT COUNT(*) FROM ai_triage_slots WHERE published = TRUE", Integer.class)).isEqualTo(2);
    }

    @Test
    void defaultsMissingAppointmentCapacityToTwelveForEveryDepartment() {
        when(interpreter.interpret(eq(MONDAY), anyList(), any())).thenReturn(new CombinedScheduleRuleInterpreter.Interpretation(
                Map.of(SKIN, rulesWithoutCapacity(), GENERAL, rulesWithoutCapacity()), List.of()));

        var draft = combined.generate("schedule.admin", request(null, null));

        assertThat(draft.issues()).isEmpty();
        assertThat(draft.plan().schedules()).flatExtracting(ScheduleService.Schedule::slots)
                .extracting(Assignment::capacity).containsOnly(12);
    }

    @Test
    void appliesPerDoctorCapacityOverrideAndDepartmentDefaultsInJointDraft() {
        var skinRules = new ScheduleRules(List.of(), List.of(), List.of(new Coverage(MONDAY, "AM", 1)),
                null, 5, List.of(), null, null, Map.of(DOC_A, 8));
        when(interpreter.interpret(eq(MONDAY), anyList(), any())).thenReturn(
                new CombinedScheduleRuleInterpreter.Interpretation(
                        Map.of(SKIN, skinRules, GENERAL, rules(GENERAL, "AM")), List.of()));

        var draft = combined.generate("schedule.admin", request(null, null));

        assertThat(draft.issues()).isEmpty();
        assertThat(draft.plan().schedules()).flatExtracting(ScheduleService.Schedule::slots)
                .extracting(slot -> Map.entry(slot.doctorId(), slot.capacity()))
                .containsExactlyInAnyOrder(Map.entry(DOC_A, 8), Map.entry(DOC_B, 5));
    }

    @Test
    void transfersAnUnbookedPublishedShiftBetweenSelectedDepartments() {
        var original = combined.generate("schedule.admin", request(null, null));
        assertThat(original.issues()).isEmpty();
        combined.publish("schedule.admin", new CombinedScheduleService.Publish(MONDAY, 1));

        CombinedScheduleService.Generate transfer = transferRequest();
        when(interpreter.interpret(eq(MONDAY), anyList(), any())).thenReturn(new CombinedScheduleRuleInterpreter.Interpretation(
                Map.of(SKIN, rules(SKIN, "AM"), GENERAL, rules(GENERAL, "AM")), List.of()));
        var revised = combined.generate("schedule.admin", transfer);
        assertThat(revised.issues()).isEmpty();

        var published = combined.publish("schedule.admin", new CombinedScheduleService.Publish(MONDAY, 2));

        assertThat(published.plan().status()).isEqualTo("PUBLISHED");
        assertThat(departmentOf(DOC_A)).isEqualTo(GENERAL);
        assertThat(departmentOf(DOC_B)).isEqualTo(SKIN);
        assertThat(database.queryForObject("SELECT COUNT(*) FROM ai_triage_slots WHERE published = TRUE", Integer.class)).isEqualTo(2);
    }

    @Test
    void refusesToTransferABookedShiftAndRollsBackEveryDepartment() {
        var original = combined.generate("schedule.admin", request(null, null));
        assertThat(original.issues()).isEmpty();
        combined.publish("schedule.admin", new CombinedScheduleService.Publish(MONDAY, 1));
        String bookedSlot = database.queryForObject("SELECT slot_id FROM ai_triage_slots WHERE doctor_id = ?", String.class, DOC_A);
        database.update("""
                INSERT INTO ai_triage_appointments (appointment_id, patient_id, slot_id, status, created_at_ms)
                VALUES ('APPT_BOOKED_TRANSFER', 'P10001', ?, 'BOOKED', ?)
                """, bookedSlot, System.currentTimeMillis());

        when(interpreter.interpret(eq(MONDAY), anyList(), any())).thenReturn(new CombinedScheduleRuleInterpreter.Interpretation(
                Map.of(SKIN, rules(SKIN, "AM"), GENERAL, rules(GENERAL, "AM")), List.of()));
        var revised = combined.generate("schedule.admin", transferRequest());
        assertThat(revised.issues()).isEmpty();

        assertThatThrownBy(() -> combined.publish("schedule.admin", new CombinedScheduleService.Publish(MONDAY, 2)))
                .isInstanceOf(ApiException.class).hasMessageContaining("已有患者预约", "不能跨科室调班");

        assertThat(departmentOf(DOC_A)).isEqualTo(SKIN);
        assertThat(departmentOf(DOC_B)).isEqualTo(GENERAL);
        assertThat(database.queryForObject("SELECT COUNT(*) FROM ai_triage_weekly_schedules WHERE revision = 1 AND published_at_ms IS NOT NULL", Integer.class)).isEqualTo(2);
        assertThat(combined.query(MONDAY).plan().status()).isEqualTo("DRAFT");
    }

    @Test
    void refusesToTransferAShiftFromADepartmentOutsideTheJointPlan() {
        var original = combined.generate("schedule.admin", request(null, null));
        assertThat(original.issues()).isEmpty();
        combined.publish("schedule.admin", new CombinedScheduleService.Publish(MONDAY, 1));
        var destinations = List.of(
                new CombinedScheduleService.Department(GENERAL, List.of(DOC_A), DOCTORS_A),
                new CombinedScheduleService.Department("消化内科", List.of(DOC_B), DOCTORS_B));
        when(interpreter.interpret(eq(MONDAY), anyList(), any())).thenReturn(new CombinedScheduleRuleInterpreter.Interpretation(
                Map.of(GENERAL, rules(GENERAL, "AM"), "消化内科", rulesAt(MONDAY.plusDays(1))), List.of()));
        assertThat(combined.generate("schedule.admin", request(destinations, 1)).issues()).isEmpty();

        assertThatThrownBy(() -> combined.publish("schedule.admin", new CombinedScheduleService.Publish(MONDAY, 2)))
                .isInstanceOf(ApiException.class).hasMessageContaining("未选入联合计划");

        assertThat(departmentOf(DOC_A)).isEqualTo(SKIN);
        assertThat(departmentOf(DOC_B)).isEqualTo(GENERAL);
    }

    @Test
    void rollsBackAllDepartmentPublishesWhenOneDepartmentHasBookedSlotToRemove() {
        var draft = combined.generate("schedule.admin", request(null, null));
        assertThat(draft.issues()).isEmpty();
        database.update("""
                INSERT INTO ai_triage_slots (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
                VALUES ('SLOT_BOOKED_GENERAL', ?, '周承远', ?, ?, 'PM', 3, TRUE)
                """, DOC_B, GENERAL, MONDAY);
        database.update("""
                INSERT INTO ai_triage_appointments (appointment_id, patient_id, slot_id, status, created_at_ms)
                VALUES ('APPT_BOOKED_GENERAL', 'P10001', 'SLOT_BOOKED_GENERAL', 'BOOKED', ?)
                """, System.currentTimeMillis());

        assertThatThrownBy(() -> combined.publish("schedule.admin", new CombinedScheduleService.Publish(MONDAY, 1)))
                .isInstanceOf(ApiException.class).hasMessageContaining("已有患者预约");

        assertThat(database.queryForObject("SELECT COUNT(*) FROM ai_triage_slots WHERE doctor_id = ? AND visit_date = ?", Integer.class,
                DOC_A, MONDAY)).isZero();
        assertThat(database.queryForObject("SELECT COUNT(*) FROM ai_triage_weekly_schedules", Integer.class)).isZero();
        assertThat(combined.query(MONDAY).plan().status()).isEqualTo("DRAFT");
    }

    @Test
    void doctorWorkingCrossDepartmentCannotReceiveTwoSameTimeAssignments() {
        var shared = new Doctor(DOC_A, "林舒宁");
        var departments = List.of(
                new CombinedScheduleService.Department(SKIN, List.of(DOC_A), List.of(shared)),
                new CombinedScheduleService.Department(GENERAL, List.of(DOC_A), List.of(shared)));
        var plan = request(departments, null);
        when(interpreter.interpret(eq(MONDAY), anyList(), any())).thenReturn(new CombinedScheduleRuleInterpreter.Interpretation(
                Map.of(SKIN, rules(SKIN, "AM"), GENERAL, rules(GENERAL, "AM")), List.of()));

        var result = combined.generate("schedule.admin", plan);

        assertThat(result.plan()).isNull();
        assertThat(result.issues()).anyMatch(issue -> issue.contains("冲突"));
    }

    @Test
    void oneDoctorCannotExceedTheParsedWeeklyLimitAcrossDepartments() {
        var shared = new Doctor(DOC_A, "林舒宁");
        var departments = List.of(
                new CombinedScheduleService.Department(SKIN, List.of(DOC_A), List.of(shared)),
                new CombinedScheduleService.Department(GENERAL, List.of(DOC_A), List.of(shared)));
        when(interpreter.interpret(eq(MONDAY), anyList(), any())).thenReturn(new CombinedScheduleRuleInterpreter.Interpretation(
                Map.of(SKIN, limitedRules(MONDAY), GENERAL, limitedRules(MONDAY.plusDays(1))), List.of()));

        var result = combined.generate("schedule.admin", request(departments, null));

        assertThat(result.plan()).isNull();
        assertThat(result.issues()).anyMatch(issue -> issue.contains("每周最多 1 班"));
    }

    private CombinedScheduleService.Generate request(List<CombinedScheduleService.Department> selected, Integer revision) {
        var departments = selected == null ? List.of(
                new CombinedScheduleService.Department(SKIN, List.of(DOC_A), DOCTORS_A),
                new CombinedScheduleService.Department(GENERAL, List.of(DOC_B), DOCTORS_B)) : selected;
        var constraints = new CombinedScheduleService.RestConstraints(5, 1);
        return new CombinedScheduleService.Generate(MONDAY, departments,
                "皮肤科周一上午至少一人，号源 5。全科周一上午至少一人，号源 5。", revision, List.of(), constraints,
                List.of(new Preference(ScheduleRules.BALANCE_WORKLOAD, 3)));
    }

    private CombinedScheduleService.Generate transferRequest() {
        var departments = List.of(
                new CombinedScheduleService.Department(SKIN, List.of(DOC_B), DOCTORS_B),
                new CombinedScheduleService.Department(GENERAL, List.of(DOC_A), DOCTORS_A));
        return request(departments, 1);
    }

    private String departmentOf(String doctorId) {
        return database.queryForObject("SELECT department FROM ai_triage_slots WHERE doctor_id = ?", String.class, doctorId);
    }

    private void mockRules() {
        when(interpreter.interpret(eq(MONDAY), anyList(), any())).thenReturn(new CombinedScheduleRuleInterpreter.Interpretation(
                Map.of(SKIN, rules(SKIN, "AM"), GENERAL, rules(GENERAL, "AM")), List.of()));
    }

    private ScheduleRules rules(String department, String timeSlot) {
        return new ScheduleRules(List.of(), List.of(), List.of(new Coverage(MONDAY, timeSlot, 1)),
                null, 5, List.of(), null, null);
    }

    private ScheduleRules rulesWithoutCapacity() {
        return new ScheduleRules(List.of(), List.of(), List.of(new Coverage(MONDAY, "AM", 1)),
                null, null, List.of(), null, null);
    }

    private ScheduleRules limitedRules(LocalDate date) {
        return new ScheduleRules(List.of(), List.of(), List.of(new Coverage(date, "AM", 1)),
                1, 5, List.of(), null, null);
    }

    private ScheduleRules rulesAt(LocalDate date) {
        return new ScheduleRules(List.of(), List.of(), List.of(new Coverage(date, "AM", 1)),
                null, 5, List.of(), null, null);
    }
}
