package com.neusoft.triage.schedule;

import java.time.LocalDate;
import java.util.List;

public record ScheduleRules(List<SlotRef> fixed, List<SlotRef> unavailable, List<Coverage> coverage,
                            Integer maxShiftsPerDoctor, Integer capacity, List<Preference> preferences,
                            Integer maxConsecutiveDays, Integer minRestDaysPerWeek) {
    public static final String BALANCE_WORKLOAD = "BALANCE_WORKLOAD";
    public static final String AVOID_CONSECUTIVE_DAYS = "AVOID_CONSECUTIVE_DAYS";

    public ScheduleRules(List<SlotRef> fixed, List<SlotRef> unavailable, List<Coverage> coverage,
                         Integer maxShiftsPerDoctor, Integer capacity) {
        this(fixed, unavailable, coverage, maxShiftsPerDoctor, capacity, List.of(), null, null);
    }

    public ScheduleRules(List<SlotRef> fixed, List<SlotRef> unavailable, List<Coverage> coverage,
                         Integer maxShiftsPerDoctor, Integer capacity, List<Preference> preferences) {
        this(fixed, unavailable, coverage, maxShiftsPerDoctor, capacity, preferences, null, null);
    }

    public record SlotRef(String doctorId, LocalDate date, String timeSlot) {}

    public record Coverage(LocalDate date, String timeSlot, int minimumDoctors) {}

    public record Preference(String type, int weight) {}

    public record Assignment(String doctorId, LocalDate date, String timeSlot, int capacity) {}
}
