package com.neusoft.triage.agent;

import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/v1/ai-triage")
class TriageController {
    private final TriageAgent agent;

    TriageController(TriageAgent agent) {
        this.agent = agent;
    }

    @PostMapping("/messages")
    TriageAgent.Reply message(@RequestHeader("X-Patient-ID") String patient,
                              @RequestBody TriageAgent.MessageRequest request) {
        return agent.message(patient, request);
    }

    @PostMapping("/confirm")
    TriageAgent.Reply confirm(@RequestHeader("X-Patient-ID") String patient,
                              @RequestBody TriageAgent.Confirmation request) {
        return agent.confirm(patient, request);
    }
}
