package com.neusoft.triage.schedule;

import java.time.LocalDate;
import java.util.List;

public record ScheduleRules(List<SlotRef> fixed, List<SlotRef> unavailable, List<Coverage> coverage,
                            Integer maxShiftsPerDoctor, Integer capacity) {
    public record SlotRef(String doctorId, LocalDate date, String timeSlot) {}

    public record Coverage(LocalDate date, String timeSlot, int minimumDoctors) {}

    public record Assignment(String doctorId, LocalDate date, String timeSlot, int capacity) {}
}
