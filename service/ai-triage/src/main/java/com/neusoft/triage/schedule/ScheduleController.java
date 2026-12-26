package com.neusoft.triage.schedule;

import java.time.LocalDate;
import org.springframework.format.annotation.DateTimeFormat;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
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
    private final CombinedScheduleService combined;
    private final ScheduleHistoryService history;

    ScheduleController(ScheduleService schedules, CombinedScheduleService combined, ScheduleHistoryService history) {
        this.schedules = schedules;
        this.combined = combined;
        this.history = history;
    }

    @GetMapping
    Object query(@RequestParam("week_start") @DateTimeFormat(iso = DateTimeFormat.ISO.DATE) LocalDate weekStart,
                 @RequestParam(required = false) String department) {
        return schedules.query(weekStart, department);
    }

    @GetMapping("/analytics")
    ScheduleHistoryService.Analysis analytics(
            @RequestParam("week_start") @DateTimeFormat(iso = DateTimeFormat.ISO.DATE) LocalDate weekStart,
            @RequestParam(name = "history_weeks", required = false) Integer historyWeeks) {
        return history.analyze(weekStart, historyWeeks);
    }

    @GetMapping("/revisions")
    ScheduleService.RevisionOverview revisions(
            @RequestParam("week_start") @DateTimeFormat(iso = DateTimeFormat.ISO.DATE) LocalDate weekStart,
            @RequestParam String department) {
        return schedules.revisions(weekStart, department);
    }

    @GetMapping("/revisions/{revision}")
    ScheduleService.Schedule revision(
            @RequestParam("week_start") @DateTimeFormat(iso = DateTimeFormat.ISO.DATE) LocalDate weekStart,
            @RequestParam String department, @PathVariable int revision) {
        return schedules.revision(weekStart, department, revision);
    }

    @GetMapping("/diff")
    ScheduleService.RevisionDiff diff(
            @RequestParam("week_start") @DateTimeFormat(iso = DateTimeFormat.ISO.DATE) LocalDate weekStart,
            @RequestParam String department, @RequestParam("from_revision") int fromRevision,
            @RequestParam("to_revision") int toRevision) {
        return schedules.diff(weekStart, department, fromRevision, toRevision);
    }

    @PostMapping("/draft")
    ScheduleService.Reply generate(@RequestHeader(ADMIN_ID) String adminId, @RequestBody ScheduleService.Generate request) {
        return schedules.generate(adminId, request);
    }

    @PutMapping("/draft")
    ScheduleService.Reply edit(@RequestHeader(ADMIN_ID) String adminId, @RequestBody ScheduleService.Edit request) {
        return schedules.edit(adminId, request);
    }

    @PostMapping("/restore")
    ScheduleService.Reply restore(@RequestHeader(ADMIN_ID) String adminId,
                                  @RequestBody ScheduleService.Restore request) {
        return schedules.restore(adminId, request);
    }

    @PostMapping("/publish")
    ScheduleService.Reply publish(@RequestHeader(ADMIN_ID) String adminId, @RequestBody ScheduleService.Publish request) {
        combined.requireWholePlanPublication(request.weekStart(), request.department());
        return schedules.publish(adminId, request);
    }

    @GetMapping("/combined")
    CombinedScheduleService.Reply combined(@RequestParam("week_start")
            @DateTimeFormat(iso = DateTimeFormat.ISO.DATE) LocalDate weekStart) {
        return combined.query(weekStart);
    }

    @PostMapping("/combined/draft")
    CombinedScheduleService.Reply generateCombined(@RequestHeader(ADMIN_ID) String adminId,
            @RequestBody CombinedScheduleService.Generate request) {
        return combined.generate(adminId, request);
    }

    @PostMapping("/combined/publish")
    CombinedScheduleService.Reply publishCombined(@RequestHeader(ADMIN_ID) String adminId,
            @RequestBody CombinedScheduleService.Publish request) {
        return combined.publish(adminId, request);
    }

    @PostMapping("/combined/split")
    CombinedScheduleService.Reply splitCombined(@RequestHeader(ADMIN_ID) String adminId,
            @RequestBody CombinedScheduleService.Split request) {
        return combined.splitDraft(adminId, request);
    }
}
