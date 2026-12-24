package com.neusoft.triage.assist;

import com.fasterxml.jackson.databind.node.ObjectNode;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RestController;

@RestController
class DoctorAssistController {
    private final DoctorAssistService service;

    DoctorAssistController(DoctorAssistService service) {
        this.service = service;
    }

    @PostMapping("/internal/online/assist")
    ObjectNode online(@RequestHeader("X-Patient-ID") String patient, @RequestBody ObjectNode request) {
        return service.online(patient, request);
    }

    @PostMapping("/v1/ai-triage/doctor/encounters/{id}/assist")
    ObjectNode assist(@RequestHeader("X-Doctor-ID") String doctor, @PathVariable String id,
                      @RequestBody ObjectNode request) {
        return service.assist(doctor, id, request);
    }
}
