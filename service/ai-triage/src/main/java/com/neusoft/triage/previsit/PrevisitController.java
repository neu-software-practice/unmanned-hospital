package com.neusoft.triage.previsit;

import com.neusoft.triage.previsit.PrevisitService.Confirmed;
import com.neusoft.triage.previsit.PrevisitService.Draft;
import com.neusoft.triage.previsit.PrevisitService.Notes;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.PutMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/v1/ai-triage")
class PrevisitController {
    private final PrevisitService service;

    PrevisitController(PrevisitService service) {
        this.service = service;
    }

    record Confirmation(String summary, Long version) {}

    @GetMapping("/appointments/{id}/previsit")
    Confirmed read(@RequestHeader("X-Patient-ID") String patient, @PathVariable String id) {
        return service.read(patient, id);
    }

    @PostMapping("/appointments/{id}/previsit/suggest")
    Draft suggest(@RequestHeader("X-Patient-ID") String patient, @PathVariable String id, @RequestBody Notes notes) {
        return service.suggest(patient, id, notes);
    }

    @PutMapping("/appointments/{id}/previsit")
    Confirmed confirm(@RequestHeader("X-Patient-ID") String patient, @PathVariable String id,
                      @RequestBody Confirmation input) {
        return service.confirm(patient, id, input.summary(), input.version());
    }

    @GetMapping("/doctor/encounters/{id}/previsit")
    Confirmed readForDoctor(@RequestHeader("X-Doctor-ID") String doctor, @PathVariable String id) {
        return service.readForDoctor(doctor, id);
    }
}
