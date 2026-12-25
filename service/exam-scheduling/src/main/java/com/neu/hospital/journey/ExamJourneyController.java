package com.neu.hospital.journey;

import com.neu.hospital.scheduling.api.ApiEnvelope;
import org.springframework.web.bind.annotation.*;
import java.util.UUID;

@RestController
@RequestMapping("/v1/ai-triage")
public class ExamJourneyController {
    private final ExamJourneyService journeys;
    public ExamJourneyController(ExamJourneyService journeys) { this.journeys=journeys; }
    private <T> ApiEnvelope<T> ok(T data) { return ApiEnvelope.ok(data,"req-"+UUID.randomUUID()); }
    @GetMapping("/journey") public ApiEnvelope<?> read(@RequestHeader("X-Patient-Id") String patient) { return ok(journeys.read(patient)); }
    @PostMapping("/journey/restart") public ApiEnvelope<?> restart(@RequestHeader("X-Patient-Id") String patient) { return ok(journeys.restart(patient)); }
    public record Start(String current_location) {}
    @PostMapping("/journey/start") public ApiEnvelope<?> start(@RequestHeader("X-Patient-Id") String patient,@RequestBody Start body) { return ok(journeys.start(patient,body.current_location())); }
    @PostMapping("/journey/arrivals") public ApiEnvelope<?> arrive(@RequestHeader("X-Patient-Id") String patient,@RequestBody ExamJourneyService.Step step) { return ok(journeys.arrive(patient,step)); }
    @PostMapping("/journey/completions") public ApiEnvelope<?> complete(@RequestHeader("X-Patient-Id") String patient,@RequestHeader("X-Request-ID") String id,@RequestBody ExamJourneyService.Step step) { return ok(journeys.complete(patient,step,id)); }
    @PostMapping("/journey/replan") public ApiEnvelope<?> replan(@RequestHeader("X-Patient-Id") String patient) { return ok(journeys.replan(patient)); }
    @GetMapping("/exam-rooms/{location}/queue") public ApiEnvelope<?> queue(@RequestHeader("X-Patient-Id") String patient,@PathVariable String location) { return ok(journeys.queue(patient,location)); }
}
