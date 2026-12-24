package com.neusoft.triage.schedule;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.Mockito.when;

import com.neusoft.triage.ApiException;
import com.neusoft.triage.agent.SchedulePlanningAgent;
import com.neusoft.triage.agent.ScheduleRuleInterpreter;
import com.neusoft.triage.agent.ScheduleRuleInterpreter.Doctor;
import com.neusoft.triage.booking.BookingService;
import com.neusoft.triage.schedule.ScheduleRules.Assignment;
import com.neusoft.triage.schedule.ScheduleRules.Coverage;
import com.neusoft.triage.schedule.ScheduleRules.SlotRef;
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
        "spring.datasource.url=jdbc:h2:mem:schedule-publish;MODE=MySQL;DB_CLOSE_DELAY=-1",
        "spring.datasource.username=sa", "spring.datasource.password=",
        "spring.sql.init.mode=never", "triage.internal-token=test-schedule"
})
class SchedulePublicationTest {
    private static final String DEPARTMENT = "皮肤科";
    private static final String DOCTOR_ID = "DOC_TEST1";
    private static final LocalDate MONDAY = LocalDate.now(ZoneId.of("Asia/Shanghai"))
            .with(TemporalAdjusters.next(DayOfWeek.MONDAY));
    private static final List<Doctor> DOCTORS = List.of(new Doctor(DOCTOR_ID, "李舒雅"));

    @Autowired private ScheduleService schedules;
    @Autowired private BookingService booking;
    @Autowired private JdbcTemplate database;
    @MockitoBean private ScheduleRuleInterpreter interpreter;
    @MockitoBean private SchedulePlanningAgent planner;

    @BeforeEach
    void prepareDatabase() throws Exception {
        for (String resource : List.of("schema.sql", "schedule-schema.sql")) {
            String sql = new ClassPathResource(resource).getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" DEFAULT CHARACTER SET utf8mb4", "");
            for (String statement : sql.split(";")) {
                if (!statement.isBlank()) {
                    database.execute(statement);
                }
            }
        }
        for (String table : List.of("ai_triage_booking_requests", "ai_triage_appointments", "ai_triage_slots",
                "ai_triage_weekly_schedule_revisions", "ai_triage_weekly_schedules")) {
            database.update("DELETE FROM " + table);
        }
    }

    @Test
    void revisionAndPublicationControlWhenPatientsCanBook() {
        var rules = new ScheduleRules(List.of(), List.of(), List.of(new Coverage(MONDAY, "AM", 1)), 2, 10);
        mockInterpretation("周一上午至少一人", rules);
        var draft = generate("周一上午至少一人", null).schedule();
        assertThat(draft.status()).isEqualTo("DRAFT");
        assertThat(booking.availableSlots(DOCTOR_ID, DEPARTMENT, MONDAY)).isEmpty();

        var saved = schedules.edit("admin.test", new ScheduleService.Edit(MONDAY, DEPARTMENT, draft.revision(),
                List.of(new Assignment(DOCTOR_ID, MONDAY, "AM", 8)))).schedule();
        assertThatThrownBy(() -> publish(draft.revision())).isInstanceOf(ApiException.class).hasMessageContaining("版本");
        var published = publish(saved.revision()).schedule();
        assertThat(published.status()).isEqualTo("PUBLISHED");
        assertThat(publish(saved.revision()).schedule()).isEqualTo(published);

        var slot = booking.availableSlots(DOCTOR_ID, DEPARTMENT, MONDAY).get(0);
        assertThat(slot.remaining()).isEqualTo(8);
        booking.book("PTEST", slot.slotId(), "schedule-e2e");
        assertThat(booking.availableSlots(DOCTOR_ID, DEPARTMENT, MONDAY).get(0).remaining()).isEqualTo(7);
    }

    @Test
    void generatesAndPublishesTheConfiguredDoctorCapacity() {
        var rules = new ScheduleRules(List.of(), List.of(), List.of(new Coverage(MONDAY, "AM", 1)),
                2, 12, List.of(), null, null, Map.of(DOCTOR_ID, 8));
        mockInterpretation("周一上午至少一人，李舒雅每场 8 个号，其他医生 12 个号", rules);
        var locked = new Assignment(DOCTOR_ID, MONDAY, "AM", 8);
        var draft = schedules.generate("admin.test", new ScheduleService.Generate(MONDAY, DEPARTMENT,
                List.of(DOCTOR_ID), "周一上午至少一人，李舒雅每场 8 个号，其他医生 12 个号", null, DOCTORS,
                List.of(locked))).schedule();

        assertThat(draft.slots()).containsExactly(locked);
        var published = publish(draft.revision()).schedule();
        assertThat(published.slots()).containsExactly(locked);
        assertThat(booking.availableSlots(DOCTOR_ID, DEPARTMENT, MONDAY)).extracting(BookingService.Slot::remaining)
                .containsExactly(8);
    }

    @Test
    void impossibleRulesDoNotOverwriteDraftAndBookedSlotsSurviveFailedPublish() {
        var rules = new ScheduleRules(List.of(), List.of(), List.of(new Coverage(MONDAY, "AM", 1)), 2, 10);
        mockInterpretation("可以排", rules);
        var draft = generate("可以排", null).schedule();
        mockInterpretation("缺人", new ScheduleRules(List.of(), List.of(new SlotRef(DOCTOR_ID, MONDAY, "AM")), rules.coverage(), 2, 10));
        var impossible = generate("缺人", draft.revision());
        assertThat(impossible.schedule()).isNull();
        assertThat(impossible.issues()).anyMatch(issue -> issue.contains(MONDAY.toString()) && issue.contains("可安排 0 名"));
        assertThat(schedules.query(MONDAY, DEPARTMENT)).isEqualTo(ScheduleService.Reply.success(draft));

        database.update("""
                INSERT INTO ai_triage_slots (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
                VALUES ('SLOT_PREVIOUS', ?, '李舒雅', ?, ?, 'PM', 3, TRUE)
                """, DOCTOR_ID, DEPARTMENT, MONDAY);
        booking.book("PTEST", "SLOT_PREVIOUS", "before-publication");
        assertThatThrownBy(() -> publish(draft.revision())).isInstanceOf(ApiException.class).hasMessageContaining("已有患者预约");
        assertThat(booking.availableSlots(DOCTOR_ID, DEPARTMENT, MONDAY)).extracting(BookingService.Slot::slotId)
                .containsExactly("SLOT_PREVIOUS");
        assertThat(schedules.query(MONDAY, DEPARTMENT)).isEqualTo(ScheduleService.Reply.success(draft));
    }

    private void mockInterpretation(String text, ScheduleRules rules) {
        when(interpreter.interpret(MONDAY, DEPARTMENT, DOCTORS, text))
                .thenReturn(new ScheduleRuleInterpreter.Interpretation(rules, List.of()));
        when(planner.plan(org.mockito.ArgumentMatchers.eq(MONDAY), org.mockito.ArgumentMatchers.eq(DEPARTMENT),
                org.mockito.ArgumentMatchers.eq(List.of(DOCTOR_ID)), org.mockito.ArgumentMatchers.any()))
                .thenAnswer(invocation -> {
                    var planRules = invocation.<ScheduleRules>getArgument(3);
                    var result = ScheduleSolver.solve(MONDAY, List.of(DOCTOR_ID), planRules);
                    return new SchedulePlanningAgent.Plan(result.slots(), result.issues(), "test plan");
                });
    }

    private ScheduleService.Reply generate(String text, Integer revision) {
        return schedules.generate("admin.test", new ScheduleService.Generate(MONDAY, DEPARTMENT, List.of(DOCTOR_ID), text, revision, DOCTORS));
    }

    private ScheduleService.Reply publish(int revision) {
        return schedules.publish("admin.test", new ScheduleService.Publish(MONDAY, DEPARTMENT, revision));
    }
}
