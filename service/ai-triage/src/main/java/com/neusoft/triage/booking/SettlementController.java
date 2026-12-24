package com.neusoft.triage.booking;

import java.util.Map;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/internal/outpatient")
class SettlementController {
    private final SettlementService settlement;

    SettlementController(SettlementService settlement) {
        this.settlement = settlement;
    }

    record Claim(SettlementService.Task task) {}

    @PostMapping("/claim")
    Claim claim() {
        return new Claim(settlement.claim());
    }

    @PostMapping("/ack")
    Map<String, Object> acknowledge(@RequestBody SettlementService.Ack ack) {
        settlement.acknowledge(ack);
        return Map.of();
    }
}
