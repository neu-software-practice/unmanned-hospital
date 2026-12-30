package com.neusoft.triage.schedule;

import java.time.LocalDate;
import org.springframework.format.annotation.DateTimeFormat;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

@RestController
class ScheduleResourcesController {
    private final JdbcClient jdbc;

    ScheduleResourcesController(JdbcClient jdbc) { this.jdbc = jdbc; }

    record Resources(LocalDate date, long doctors, long capacity, long departments) {}

    @GetMapping("/v1/admin/schedules/resources")
    Resources resources(@RequestHeader("X-Schedule-Admin-ID") String admin,
                        @RequestParam("date") @DateTimeFormat(iso = DateTimeFormat.ISO.DATE) LocalDate date) {
        return jdbc.sql("""
                SELECT COUNT(DISTINCT doctor_id) AS doctors, COALESCE(SUM(capacity), 0) AS capacity,
                       COUNT(DISTINCT department) AS departments
                  FROM ai_triage_slots WHERE visit_date = :date AND published = TRUE
                """).param("date", date).query((row, index) -> new Resources(date,
                        row.getLong("doctors"), row.getLong("capacity"), row.getLong("departments"))).single();
    }
}
