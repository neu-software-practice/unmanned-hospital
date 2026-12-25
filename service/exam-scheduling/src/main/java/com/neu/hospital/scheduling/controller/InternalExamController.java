package com.neu.hospital.scheduling.controller;

import com.neu.hospital.scheduling.api.*;
import com.neu.hospital.journey.ExamJourneyService;
import com.neu.hospital.scheduling.repository.SchedulingRepository;
import jakarta.validation.Valid;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.web.bind.annotation.*;
import java.util.*;

@RestController
@RequestMapping("/internal/v1/ai-triage")
public class InternalExamController {
    private final SchedulingRepository repo; private final JdbcTemplate jdbc; private final ExamJourneyService journeys;
    private final String token;
    public InternalExamController(SchedulingRepository repo,JdbcTemplate jdbc,ExamJourneyService journeys,
            @Value("${app.internal-token}") String token){this.repo=repo;this.jdbc=jdbc;this.journeys=journeys;this.token=token;}

    @PostMapping("/exam-tasks/sync")
    public ApiEnvelope<Map<String,Object>> syncTasks(@RequestHeader("X-Internal-Token") String supplied,
            @RequestHeader(value="X-Request-ID",required=false) String requestId,@Valid @RequestBody TaskSyncRequest body){
        authorize(supplied);long now=System.currentTimeMillis();
        for(var task:body.tasks()){
            if(!Set.of("PENDING","COMPLETED","CANCELLED").contains(task.status()))throw new IllegalArgumentException("不支持的检查任务状态: "+task.status());
        }
        Set<String> patients=new LinkedHashSet<>();
        for(var task:body.tasks()){
            repo.syncTask(body.source_system(),task,now);
            patients.add(task.patient_id());
        }
        // All task updates are committed by the repository before any local route optimization starts.
        patients.forEach(journeys::advanceAfterTaskSync);
        return ApiEnvelope.ok(Map.of("synced",body.tasks().size(),"synced_at_ms",now),rid(requestId));
    }

    @PutMapping("/exam-queues/{taskId}")
    public ApiEnvelope<Map<String,Object>> queue(@RequestHeader("X-Internal-Token") String supplied,
            @PathVariable String taskId,@RequestHeader(value="X-Request-ID",required=false) String requestId,
            @Valid @RequestBody QueueUpdate body){
        authorize(supplied);
        if(!Set.of("WAITING","IN_SERVICE","COMPLETED","CANCELLED").contains(body.status()))throw new IllegalArgumentException("不支持的队列状态");
        if(body.location_id()==null||body.location_id().isBlank())throw new IllegalArgumentException("缺少检查室");
        repo.upsertQueue(body.queue_entry_id(),taskId,body.location_id(),body.status(),body.priority(),body.joined_at_ms(),body.service_started_at_ms(),body.service_ended_at_ms());
        return ApiEnvelope.ok(Map.of("task_id",taskId,"status",body.status()),rid(requestId));
    }
    public record QueueUpdate(String queue_entry_id,String location_id,String status,int priority,long joined_at_ms,Long service_started_at_ms,Long service_ended_at_ms){}

    @PutMapping("/exam-rooms/{locationId}")
    public ApiEnvelope<Map<String,Object>> room(@RequestHeader("X-Internal-Token") String supplied,@PathVariable String locationId,
            @RequestHeader(value="X-Request-ID",required=false) String requestId,@RequestBody RoomUpdate body){
        authorize(supplied);
        if(!Set.of("OPEN","CLOSED","SUSPENDED").contains(body.operating_status()))throw new IllegalArgumentException("operating_status 仅允许 OPEN/CLOSED/SUSPENDED");
        if("OPEN".equals(body.operating_status())&&body.active_service_count()<=0)throw new IllegalArgumentException("开放检查室的 active_service_count 必须大于 0");
        int n=jdbc.update("INSERT INTO ai_triage_exam_room_configs(location_id,operating_status,active_service_count,updated_at_ms) VALUES(?,?,?,?) " +
                "ON DUPLICATE KEY UPDATE operating_status=VALUES(operating_status),active_service_count=VALUES(active_service_count),updated_at_ms=VALUES(updated_at_ms)",
                locationId,body.operating_status(),body.active_service_count(),System.currentTimeMillis());
        return ApiEnvelope.ok(Map.of("location_id",locationId,"operating_status",body.operating_status(),"active_service_count",body.active_service_count()),rid(requestId));
    }
    public record RoomUpdate(String operating_status,int active_service_count){}
    private void authorize(String supplied){if(!Objects.equals(token,supplied))throw new org.springframework.web.server.ResponseStatusException(org.springframework.http.HttpStatus.UNAUTHORIZED,"internal token invalid");}
    private String rid(String value){return value==null||value.isBlank()?"req-"+UUID.randomUUID():value;}
}
