package com.neu.hospital.journey;

import com.neu.hospital.scheduling.api.ApiEnvelope;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.HttpStatus;
import org.springframework.web.bind.annotation.*;
import org.springframework.web.server.ResponseStatusException;
import java.util.UUID;

@RestController
@RequestMapping("/v1/ai-triage")
public class JourneyPresentationController {
    private final JourneyPresentationService presentation;
    private final String token;
    public JourneyPresentationController(JourneyPresentationService presentation,@Value("${app.internal-token}") String token) {
        this.presentation=presentation; this.token=token;
    }
    private void trusted(String supplied) {
        if(!token.equals(supplied)) throw new ResponseStatusException(HttpStatus.UNAUTHORIZED,"trusted gateway required");
    }
    @GetMapping("/journey/view")
    public ApiEnvelope<?> read(@RequestHeader("X-Patient-Id") String patient,@RequestHeader("X-Internal-Token") String supplied,
            @RequestParam(value="appointment_id",required=false) String appointmentId,
            @RequestHeader(value="X-Request-ID",required=false) String id) {
        trusted(supplied);
        return ApiEnvelope.ok(presentation.read(patient,appointmentId),id==null?UUID.randomUUID().toString():id);
    }
}
