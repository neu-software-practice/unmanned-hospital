package com.neusoft.triage.lab;

import com.neusoft.triage.lab.ExaminationService.Exam;
import com.neusoft.triage.lab.ExaminationService.Page;
import java.util.List;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/v1/ai-triage")
class ExaminationController {
    private final ExaminationService exams;

    ExaminationController(ExaminationService exams) {
        this.exams = exams;
    }

    record Catalog(List<ExaminationService.Item> items) {}
    record Order(String code, String note) {}
    record Report(String summary, String reportText) {}

    @GetMapping("/exam-catalog")
    Catalog patientCatalog(@RequestHeader("X-Patient-ID") String patient) {
        return new Catalog(ExaminationService.CATALOG);
    }

    @GetMapping("/doctor/exam-catalog")
    Catalog catalog(@RequestHeader("X-Doctor-ID") String doctor) {
        return new Catalog(ExaminationService.CATALOG);
    }

    @GetMapping("/doctor/encounters/{id}/exams")
    Page visit(@RequestHeader("X-Doctor-ID") String doctor, @PathVariable String id,
               @RequestParam(defaultValue = "50") int limit, @RequestParam(defaultValue = "0") int offset) {
        return exams.visit(doctor, id, limit, offset);
    }

    @PostMapping("/doctor/encounters/{id}/exams")
    Exam order(@RequestHeader("X-Doctor-ID") String doctor, @PathVariable String id,
               @RequestHeader("X-Request-ID") String request, @RequestBody Order input) {
        return exams.order(doctor, id, request, input.code(), input.note());
    }

    @GetMapping("/doctor/exam-orders")
    Page forDoctor(@RequestHeader("X-Doctor-ID") String doctor, @RequestParam(defaultValue = "PUBLISHED") String status,
                   @RequestParam(defaultValue = "50") int limit, @RequestParam(defaultValue = "0") int offset) {
        return exams.doctorQueue(doctor, status, limit, offset);
    }

    @PostMapping("/doctor/exam-orders/{id}/cancel")
    Exam cancel(@RequestHeader("X-Doctor-ID") String doctor, @PathVariable String id) {
        return exams.cancel(doctor, id);
    }

    @PostMapping("/doctor/exam-orders/{id}/review")
    Exam review(@RequestHeader("X-Doctor-ID") String doctor, @PathVariable String id) {
        return exams.review(doctor, id);
    }

    @GetMapping("/exam-orders")
    Page forPatient(@RequestHeader("X-Patient-ID") String patient,
                    @RequestParam(name = "encounter_id", required = false) String visit,
                    @RequestParam(defaultValue = "50") int limit, @RequestParam(defaultValue = "0") int offset) {
        return exams.patientOrders(patient, visit, limit, offset);
    }

    @GetMapping("/exam-orders/{id}")
    Exam detail(@RequestHeader("X-Patient-ID") String patient, @PathVariable String id) {
        return exams.patientExam(patient, id);
    }

    @PostMapping("/exam-orders/{id}/pay")
    Exam pay(@RequestHeader("X-Patient-ID") String patient, @PathVariable String id) {
        return exams.simulatePayment(patient, id);
    }

    @GetMapping("/lab/exam-orders")
    Page forLab(@RequestHeader("X-Lab-ID") String operator, @RequestParam(defaultValue = "ALL") String status,
                @RequestParam(defaultValue = "50") int limit, @RequestParam(defaultValue = "0") int offset) {
        return exams.labQueue(operator, status, limit, offset);
    }

    @PostMapping("/lab/exam-orders/{id}/accept")
    Exam accept(@RequestHeader("X-Lab-ID") String operator, @PathVariable String id) {
        return exams.accept(operator, id);
    }

    @PostMapping("/lab/exam-orders/{id}/call")
    Exam call(@RequestHeader("X-Lab-ID") String operator, @PathVariable String id) {
        return exams.call(operator, id);
    }

    @PostMapping("/lab/exam-orders/{id}/perform")
    Exam perform(@RequestHeader("X-Lab-ID") String operator, @PathVariable String id) {
        return exams.perform(operator, id);
    }

    @PostMapping("/lab/exam-orders/{id}/publish")
    Exam publish(@RequestHeader("X-Lab-ID") String operator, @PathVariable String id, @RequestBody Report input) {
        return exams.publish(operator, id, input.summary(), input.reportText());
    }
}
