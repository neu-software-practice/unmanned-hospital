package com.neusoft.triage.agent;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.anyList;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.datatype.jsr310.JavaTimeModule;
import java.time.LocalDate;
import java.util.List;
import org.junit.jupiter.api.Test;

class ScheduleRuleInterpreterTest {
    private static final LocalDate MONDAY = LocalDate.of(2026, 12, 21);

    @Test
    void readsPerDoctorCapacityOverridesFromScheduleRules() {
        var model = mock(TriageChatModel.class);
        when(model.extractScheduleRules(anyList())).thenReturn("""
                {"rules":{"fixed":[],"unavailable":[],"coverage":[
                  {"date":"2026-12-21","time_slot":"AM","minimum_doctors":1}],
                  "max_shifts_per_doctor":null,"capacity":12,
                  "doctor_capacities":{"DOC_001":8},"preferences":[]},"issues":[]}
                """);
        var interpreter = new ScheduleRuleInterpreter(model, snakeCaseMapper());

        var result = interpreter.interpret(MONDAY, "妇科",
                List.of(new ScheduleRuleInterpreter.Doctor("DOC_001", "陈明远")), "陈明远每场 8 个号");

        assertThat(result.issues()).isEmpty();
        assertThat(result.rules().capacity()).isEqualTo(12);
        assertThat(result.rules().capacityFor("DOC_001")).isEqualTo(8);
        assertThat(result.rules().capacityFor("DOC_002")).isEqualTo(12);
    }

    @Test
    void recoversAnExplicitDoctorCapacityWhenTheModelReportsItAsUnsupported() {
        var model = mock(TriageChatModel.class);
        when(model.extractScheduleRules(anyList())).thenReturn("""
                {"rules":{"fixed":[],"unavailable":[],"coverage":[
                  {"date":"2026-12-21","time_slot":"AM","minimum_doctors":1}],
                  "max_shifts_per_doctor":null,"capacity":12,"doctor_capacities":{},"preferences":[]},
                  "issues":["陈明远医生每场号源数为8，但当前结构仅支持统一capacity，无法表达不同医生的不同号源数。"]}
                """);
        var interpreter = new ScheduleRuleInterpreter(model, snakeCaseMapper());

        var result = interpreter.interpret(MONDAY, "全科",
                List.of(new ScheduleRuleInterpreter.Doctor("DOC_001", "陈明远")),
                "陈明远医生的号从12个变成8个；其他医生每场12个号");

        assertThat(result.issues()).isEmpty();
        assertThat(result.rules().capacityFor("DOC_001")).isEqualTo(8);
    }

    @Test
    void readsPerDoctorCapacityOverridesForCombinedDepartments() {
        var model = mock(TriageChatModel.class);
        when(model.extractCombinedScheduleRules(anyList())).thenReturn("""
                {"departments":[{"department":"全科","rules":{"fixed":[],"unavailable":[],
                  "coverage":[{"date":"2026-12-21","time_slot":"AM","minimum_doctors":1}],
                  "max_shifts_per_doctor":null,"capacity":12,
                  "doctor_capacities":{},"preferences":[]}}],
                  "issues":["陈明远的号源数当前结构仅支持统一capacity，无法表达不同医生的不同号源数。"]}
                """);
        var interpreter = new CombinedScheduleRuleInterpreter(model, snakeCaseMapper());

        var result = interpreter.interpret(MONDAY, List.of(new CombinedScheduleRuleInterpreter.DepartmentInput(
                "全科", List.of(new ScheduleRuleInterpreter.Doctor("DOC_001", "陈明远")))),
                "陈明远医生的号从12个变成8个；其他医生每场12个号");

        assertThat(result.issues()).isEmpty();
        assertThat(result.rulesByDepartment().get("全科").capacityFor("DOC_001")).isEqualTo(8);
        assertThat(result.rulesByDepartment().get("全科").capacityFor("DOC_002")).isEqualTo(12);
    }

    private static ObjectMapper snakeCaseMapper() {
        return new ObjectMapper().registerModule(new JavaTimeModule())
                .setPropertyNamingStrategy(PropertyNamingStrategies.SNAKE_CASE);
    }
}
