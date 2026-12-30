package com.neusoft.triage.lab;

import com.neusoft.triage.ApiException;
import java.util.Map;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/internal/outpatient/exams")
class ExaminationSettlementController {
    private final ExaminationService exams;

    ExaminationSettlementController(ExaminationService exams) {
        this.exams = exams;
    }

    record Claim(String examId, String patientId, String doctorId) {}
    record Refund(String examId, String patientId, String orderNo) {}

    @PostMapping("/online")
    ExaminationService.OnlineOptions online(@RequestBody ExaminationService.OnlineAdvice input) {
        return exams.online(input);
    }

    @PostMapping("/claim")
    ExaminationService.Claim claim(@RequestBody(required = false) Claim input) {
        if (input == null || input.examId() == null && input.patientId() == null && input.doctorId() == null) {
            return new ExaminationService.Claim(exams.claim());
        }
        return new ExaminationService.Claim(exams.claim(input.examId(), input.patientId(), input.doctorId()));
    }

    @PostMapping("/ack")
    Map<String, Object> acknowledge(@RequestBody ExaminationService.Ack input) {
        exams.acknowledge(input);
        return Map.of();
    }

    @PostMapping("/refund")
    Map<String, Object> refund(@RequestBody Refund input) {
        if (input == null) throw new ApiException(40001, "无效的检查退款申请");
        exams.refund(input.examId(), input.patientId(), input.orderNo());
        return Map.of();
    }
}
