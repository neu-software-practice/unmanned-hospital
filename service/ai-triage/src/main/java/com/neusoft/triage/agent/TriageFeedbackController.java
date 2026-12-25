package com.neusoft.triage.agent;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PutMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/v1/ai-triage")
class TriageFeedbackController {
    private final TriageFeedback feedback;

    TriageFeedbackController(TriageFeedback feedback) {
        this.feedback = feedback;
    }

    @PutMapping("/recommendations/{id}/feedback")
    TriageFeedback.Feedback patientFeedback(@RequestHeader("X-Patient-ID") String patient,
                                             @PathVariable String id, @RequestBody TriageFeedback.Input input) {
        return feedback.patientFeedback(patient, id, input);
    }

    @GetMapping("/recommendations/feedback-candidates")
    java.util.List<TriageFeedback.PatientCandidate> patientCandidates(@RequestHeader("X-Patient-ID") String patient) {
        return feedback.patientCandidates(patient);
    }

    @GetMapping("/doctor/appointments/{id}/triage-feedback")
    TriageFeedback.DoctorReview doctorReview(@RequestHeader("X-Doctor-ID") String doctor, @PathVariable String id) {
        return feedback.doctorReview(doctor, id);
    }

    @PutMapping("/doctor/appointments/{id}/triage-feedback")
    TriageFeedback.DoctorReview doctorFeedback(@RequestHeader("X-Doctor-ID") String doctor,
                                                @PathVariable String id, @RequestBody TriageFeedback.Input input) {
        return feedback.doctorFeedback(doctor, id, input);
    }
}
