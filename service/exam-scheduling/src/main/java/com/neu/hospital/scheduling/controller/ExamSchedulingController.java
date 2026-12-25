package com.neu.hospital.scheduling.controller;

import com.neu.hospital.scheduling.api.*;
import com.neu.hospital.scheduling.service.ExamSchedulingService;
import jakarta.validation.Valid;
import org.springframework.web.bind.annotation.*;
import java.util.UUID;

@RestController
@RequestMapping("/v1/ai-triage/exam-scheduling")
public class ExamSchedulingController {
    private final ExamSchedulingService service;
    public ExamSchedulingController(ExamSchedulingService service){this.service=service;}

    @PostMapping("/optimize")
    public ApiEnvelope<PlanDtos.Plan> optimize(@RequestHeader("X-Patient-Id") String patientId,
            @RequestHeader(value="X-Request-ID",required=false) String requestId,
            @Valid @RequestBody OptimizeRequest request){
        return ApiEnvelope.ok(service.optimize(patientId,request),id(requestId));
    }
    @GetMapping("/plans/active")
    public ApiEnvelope<PlanDtos.Plan> active(@RequestHeader("X-Patient-Id") String patientId,
            @RequestHeader(value="X-Request-ID",required=false) String requestId){
        return ApiEnvelope.ok(service.getActivePlan(patientId,null),id(requestId));
    }
    @GetMapping("/plans/{planId}")
    public ApiEnvelope<PlanDtos.Plan> get(@RequestHeader("X-Patient-Id") String patientId,@PathVariable String planId,
            @RequestHeader(value="X-Request-ID",required=false) String requestId){
        return ApiEnvelope.ok(service.getActivePlan(patientId,planId),id(requestId));
    }
    @PostMapping("/plans/{planId}/revisions/{revision}/arrivals")
    public ApiEnvelope<PlanDtos.Arrival> arrival(@RequestHeader("X-Patient-Id") String patientId,
            @PathVariable String planId,@PathVariable int revision,@RequestBody ArrivalRequest body,
            @RequestHeader(value="X-Request-ID",required=false) String requestId){
        return ApiEnvelope.ok(service.markArrived(patientId,planId,revision,body.task_id()),id(requestId));
    }
    public record ArrivalRequest(String task_id){}
    private String id(String value){return value==null||value.isBlank()?"req-"+UUID.randomUUID():value;}
}
