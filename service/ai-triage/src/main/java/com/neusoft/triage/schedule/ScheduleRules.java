package com.neusoft.triage.schedule;

import java.time.LocalDate;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

public record ScheduleRules(List<SlotRef> fixed, List<SlotRef> unavailable, List<Coverage> coverage,
                            Integer maxShiftsPerDoctor, Integer capacity, List<Preference> preferences,
                            Integer maxConsecutiveDays, Integer minRestDaysPerWeek,
                            Map<String, Integer> doctorCapacities) {
    public static final String BALANCE_WORKLOAD = "BALANCE_WORKLOAD";
    public static final String AVOID_CONSECUTIVE_DAYS = "AVOID_CONSECUTIVE_DAYS";

    public ScheduleRules {
        doctorCapacities = doctorCapacities == null ? Map.of()
                : Collections.unmodifiableMap(new LinkedHashMap<>(doctorCapacities));
    }

    public ScheduleRules(List<SlotRef> fixed, List<SlotRef> unavailable, List<Coverage> coverage,
                         Integer maxShiftsPerDoctor, Integer capacity, List<Preference> preferences,
                         Integer maxConsecutiveDays, Integer minRestDaysPerWeek) {
        this(fixed, unavailable, coverage, maxShiftsPerDoctor, capacity, preferences,
                maxConsecutiveDays, minRestDaysPerWeek, Map.of());
    }

    public ScheduleRules(List<SlotRef> fixed, List<SlotRef> unavailable, List<Coverage> coverage,
                         Integer maxShiftsPerDoctor, Integer capacity) {
        this(fixed, unavailable, coverage, maxShiftsPerDoctor, capacity, List.of(), null, null, Map.of());
    }

    public ScheduleRules(List<SlotRef> fixed, List<SlotRef> unavailable, List<Coverage> coverage,
                         Integer maxShiftsPerDoctor, Integer capacity, List<Preference> preferences) {
        this(fixed, unavailable, coverage, maxShiftsPerDoctor, capacity, preferences, null, null, Map.of());
    }

    public Integer capacityFor(String doctorId) {
        return doctorCapacities.getOrDefault(doctorId, capacity);
    }

    public record SlotRef(String doctorId, LocalDate date, String timeSlot) {}

    public record Coverage(LocalDate date, String timeSlot, int minimumDoctors) {}

    public record Preference(String type, int weight) {}

    public record Assignment(String doctorId, LocalDate date, String timeSlot, int capacity) {}
}
