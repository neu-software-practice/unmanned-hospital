package com.neusoft.triage.schedule;

import java.time.LocalDate;
import org.springframework.format.annotation.DateTimeFormat;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.PutMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/v1/admin/schedules")
class ScheduleController {
    private static final String ADMIN_ID = "X-Schedule-Admin-ID";
    private final ScheduleService schedules;

    ScheduleController(ScheduleService schedules) {
        this.schedules = schedules;
    }

    @GetMapping
    Object query(@RequestParam("week_start") @DateTimeFormat(iso = DateTimeFormat.ISO.DATE) LocalDate weekStart,
                 @RequestParam(required = false) String department) {
        return schedules.query(weekStart, department);
    }

    @PostMapping("/draft")
    ScheduleService.Reply generate(@RequestHeader(ADMIN_ID) String adminId, @RequestBody ScheduleService.Generate request) {
        return schedules.generate(adminId, request);
    }

    @PutMapping("/draft")
    ScheduleService.Reply edit(@RequestHeader(ADMIN_ID) String adminId, @RequestBody ScheduleService.Edit request) {
        return schedules.edit(adminId, request);
    }

    @PostMapping("/publish")
    ScheduleService.Reply publish(@RequestHeader(ADMIN_ID) String adminId, @RequestBody ScheduleService.Publish request) {
        return schedules.publish(adminId, request);
    }
}
