package com.neusoft.triage.schedule;

import com.neusoft.triage.ApiException;
import java.time.Clock;
import java.time.DayOfWeek;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;

/** Read-only demand forecasting from the outpatient service's own historical records. */
@Service
class ScheduleHistoryService {
    private static final Clock CLOCK = Clock.system(ZoneId.of("Asia/Shanghai"));
    private static final int DEFAULT_WEEKS = 4;
    private static final int MAX_WEEKS = 12;

    record DoctorLoad(String doctorId, String doctorName, int scheduledCapacity, int booked,
                      int attended, double utilization) {}
    record PeriodDemand(int weekday, String weekdayLabel, String timeSlot, int scheduledCapacity,
                        int booked, int attended, int cancelled, double utilization,
                        double averageDoctors, int recommendedDoctors) {}
    record DepartmentDemand(String department, int scheduledCapacity, int booked, int attended,
                            int cancelled, double utilization, List<PeriodDemand> periods,
                            List<DoctorLoad> doctors, String recommendation) {}
    record Recommendation(String level, String department, int weekday, String weekdayLabel,
                          String timeSlot, int currentDoctors, int recommendedDoctors,
                          String title, String reason) {}
    record Analysis(LocalDate from, LocalDate to, int historyWeeks, int scheduledCapacity,
                    int booked, int attended, int cancelled, double utilization,
                    double attendanceRate, List<DepartmentDemand> departments,
                    List<Recommendation> recommendations, long generatedAtMs) {}

    private record SlotHistory(String department, String doctorId, String doctorName, LocalDate date,
                               String timeSlot, int capacity, int booked, int attended, int cancelled) {}
    private record PeriodKey(String department, DayOfWeek weekday, String timeSlot) {}
    private record DoctorKey(String department, String doctorId, String doctorName) {}
    private static final class Totals {
        int capacity;
        int booked;
        int attended;
        int cancelled;
        int slots;
        void add(SlotHistory row) {
            capacity += row.capacity(); booked += row.booked(); attended += row.attended();
            cancelled += row.cancelled(); slots++;
        }
    }

    private final JdbcClient jdbc;

    ScheduleHistoryService(JdbcClient jdbc) {
        this.jdbc = jdbc;
    }

    Analysis analyze(LocalDate weekStart, Integer requestedWeeks) {
        checkWeek(weekStart);
        int weeks = requestedWeeks == null ? DEFAULT_WEEKS : requestedWeeks;
        if (weeks < 1 || weeks > MAX_WEEKS) {
            throw new ApiException(40001, "历史分析范围须为 1 至 12 周");
        }
        LocalDate to = weekStart;
        LocalDate from = to.minusWeeks(weeks);
        List<SlotHistory> rows = jdbc.sql("""
                SELECT slot.department, slot.doctor_id, slot.doctor_name, slot.visit_date, slot.time_slot,
                       slot.capacity,
                       SUM(CASE WHEN appointment.appointment_id IS NOT NULL
                                     AND appointment.status <> 'CANCELLED' THEN 1 ELSE 0 END) AS booked,
                       SUM(CASE WHEN appointment.status = 'CANCELLED' THEN 1 ELSE 0 END) AS cancelled,
                       SUM(CASE WHEN appointment.status <> 'CANCELLED'
                                     AND (visit.checked_in_at_ms IS NOT NULL OR visit.status IS NOT NULL
                                          OR encounter.encounter_id IS NOT NULL)
                                THEN 1 ELSE 0 END) AS attended
                  FROM ai_triage_slots slot
                  LEFT JOIN ai_triage_appointments appointment ON appointment.slot_id = slot.slot_id
                  LEFT JOIN ai_triage_appointment_visits visit ON visit.appointment_id = appointment.appointment_id
                  LEFT JOIN ai_triage_encounters encounter ON encounter.appointment_id = appointment.appointment_id
                 WHERE slot.visit_date >= :from AND slot.visit_date < :to AND slot.published = TRUE
                 GROUP BY slot.slot_id, slot.department, slot.doctor_id, slot.doctor_name,
                          slot.visit_date, slot.time_slot, slot.capacity
                """).param("from", from).param("to", to)
                .query((row, index) -> new SlotHistory(row.getString("department"), row.getString("doctor_id"),
                        row.getString("doctor_name"), row.getObject("visit_date", LocalDate.class),
                        row.getString("time_slot"), row.getInt("capacity"), row.getInt("booked"),
                        row.getInt("attended"), row.getInt("cancelled"))).list();

        var departmentTotals = new LinkedHashMap<String, Totals>();
        var periodTotals = new HashMap<PeriodKey, Totals>();
        var doctorTotals = new HashMap<DoctorKey, Totals>();
        var total = new Totals();
        for (SlotHistory row : rows) {
            total.add(row);
            departmentTotals.computeIfAbsent(row.department(), ignored -> new Totals()).add(row);
            periodTotals.computeIfAbsent(new PeriodKey(row.department(), row.date().getDayOfWeek(), row.timeSlot()),
                    ignored -> new Totals()).add(row);
            doctorTotals.computeIfAbsent(new DoctorKey(row.department(), row.doctorId(), row.doctorName()),
                    ignored -> new Totals()).add(row);
        }

        var recommendations = new ArrayList<Recommendation>();
        var departments = new ArrayList<DepartmentDemand>();
        for (var departmentEntry : departmentTotals.entrySet()) {
            String department = departmentEntry.getKey();
            Totals aggregate = departmentEntry.getValue();
            var periods = periodTotals.entrySet().stream()
                    .filter(entry -> entry.getKey().department().equals(department))
                    .sorted(Comparator.comparing((Map.Entry<PeriodKey, Totals> entry) -> entry.getKey().weekday())
                            .thenComparing(entry -> entry.getKey().timeSlot()))
                    .map(entry -> period(department, entry.getKey(), entry.getValue(), weeks, recommendations)).toList();
            var doctors = doctorTotals.entrySet().stream()
                    .filter(entry -> entry.getKey().department().equals(department))
                    .map(entry -> new DoctorLoad(entry.getKey().doctorId(), entry.getKey().doctorName(),
                            entry.getValue().capacity, entry.getValue().booked, entry.getValue().attended,
                            ratio(entry.getValue().booked, entry.getValue().capacity)))
                    .sorted(Comparator.comparingInt(DoctorLoad::attended).reversed()
                            .thenComparing(DoctorLoad::doctorName)).toList();
            double utilization = ratio(aggregate.booked, aggregate.capacity);
            String suggestion = utilization >= .85 ? "需求偏高，建议优先增加高峰时段号源与出诊医生"
                    : utilization <= .45 ? "需求偏低，可在保留基本覆盖的前提下减少低峰班次"
                    : "供需基本均衡，建议保持覆盖并继续观察";
            departments.add(new DepartmentDemand(department, aggregate.capacity, aggregate.booked,
                    aggregate.attended, aggregate.cancelled, utilization, periods, doctors, suggestion));
        }
        departments.sort(Comparator.comparingDouble(DepartmentDemand::utilization).reversed()
                .thenComparing(DepartmentDemand::department));
        recommendations.sort(Comparator.comparing((Recommendation item) -> !"HIGH".equals(item.level()))
                .thenComparing(Recommendation::department).thenComparingInt(Recommendation::weekday)
                .thenComparing(Recommendation::timeSlot));
        return new Analysis(from, to.minusDays(1), weeks, total.capacity, total.booked, total.attended,
                total.cancelled, ratio(total.booked, total.capacity), ratio(total.attended, total.booked),
                List.copyOf(departments), List.copyOf(recommendations), CLOCK.millis());
    }

    Map<String, Integer> doctorAttendedLoads(Analysis analysis) {
        var loads = new HashMap<String, Integer>();
        for (DepartmentDemand department : analysis.departments()) {
            for (DoctorLoad doctor : department.doctors()) {
                loads.merge(doctor.doctorId(), doctor.attended(), Integer::sum);
            }
        }
        return Map.copyOf(loads);
    }

    Integer recommendedDoctors(Analysis analysis, String department, LocalDate targetDate, String timeSlot) {
        return analysis.departments().stream().filter(item -> item.department().equals(department))
                .flatMap(item -> item.periods().stream())
                .filter(item -> item.weekday() == targetDate.getDayOfWeek().getValue()
                        && item.timeSlot().equals(timeSlot))
                .map(PeriodDemand::recommendedDoctors).findFirst().orElse(null);
    }

    private PeriodDemand period(String department, PeriodKey key, Totals totals, int weeks,
                                List<Recommendation> recommendations) {
        double averageDoctors = (double) totals.slots / weeks;
        double averageCapacityPerDoctor = totals.slots == 0 ? 12d : (double) totals.capacity / totals.slots;
        double averageBooked = (double) totals.booked / weeks;
        int recommended = Math.max(1, (int) Math.ceil(averageBooked / Math.max(1d, averageCapacityPerDoctor * .85d)));
        int current = Math.max(1, (int) Math.round(averageDoctors));
        double utilization = ratio(totals.booked, totals.capacity);
        String weekday = weekdayLabel(key.weekday());
        if (utilization >= .85 && recommended >= current) {
            int target = Math.max(current + 1, recommended);
            recommendations.add(new Recommendation("HIGH", department, key.weekday().getValue(), weekday,
                    key.timeSlot(), current, target, "增加高峰覆盖",
                    weekday + periodLabel(key.timeSlot()) + "预约利用率 " + percent(utilization)
                            + "，建议由 " + current + " 名增至 " + target + " 名医生"));
            recommended = target;
        } else if (utilization <= .45 && current > 1) {
            int target = Math.max(1, Math.min(current - 1, recommended));
            recommendations.add(new Recommendation("LOW", department, key.weekday().getValue(), weekday,
                    key.timeSlot(), current, target, "收缩低峰班次",
                    weekday + periodLabel(key.timeSlot()) + "预约利用率仅 " + percent(utilization)
                            + "，可由 " + current + " 名降至 " + target + " 名医生"));
            recommended = target;
        }
        return new PeriodDemand(key.weekday().getValue(), weekday, key.timeSlot(), totals.capacity,
                totals.booked, totals.attended, totals.cancelled, utilization, averageDoctors, recommended);
    }

    private static double ratio(int value, int total) {
        return total == 0 ? 0d : Math.round((double) value / total * 10_000d) / 10_000d;
    }

    private static String percent(double value) {
        return Math.round(value * 1000d) / 10d + "%";
    }

    private static String weekdayLabel(DayOfWeek day) {
        return switch (day) {
            case MONDAY -> "周一"; case TUESDAY -> "周二"; case WEDNESDAY -> "周三";
            case THURSDAY -> "周四"; case FRIDAY -> "周五"; case SATURDAY -> "周六";
            case SUNDAY -> "周日";
        };
    }

    private static String periodLabel(String timeSlot) {
        return "AM".equals(timeSlot) ? "上午" : "下午";
    }

    private static void checkWeek(LocalDate weekStart) {
        if (weekStart == null || weekStart.getDayOfWeek() != DayOfWeek.MONDAY) {
            throw new ApiException(40001, "请选择以周一开始的排班周");
        }
    }
}
