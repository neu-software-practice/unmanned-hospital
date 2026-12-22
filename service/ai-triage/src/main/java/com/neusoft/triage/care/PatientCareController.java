package com.neusoft.triage.care;

import com.fasterxml.jackson.databind.node.ObjectNode;
import com.neusoft.triage.care.PatientCareService.Answers;
import com.neusoft.triage.care.PatientCareService.Document;
import com.neusoft.triage.care.PatientCareService.FollowUpPlan;
import com.neusoft.triage.care.PatientCareService.FollowUpTask;
import com.neusoft.triage.care.PatientCareService.Page;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RequestMethod;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/v1/ai-triage")
class PatientCareController {
    private static final String PATIENT_ID = "X-Patient-ID";
    private final PatientCareService care;

    PatientCareController(PatientCareService care) {
        this.care = care;
    }

    record FollowUpSubmission(Answers answers) {}

    @GetMapping("/examinations")
    Page<ObjectNode> examinations(@RequestHeader(PATIENT_ID) String patient,
                                  @RequestParam(defaultValue = "20") int limit,
                                  @RequestParam(defaultValue = "0") int offset) {
        return care.documents(patient, Document.EXAM, null, limit, offset);
    }

    @GetMapping("/examinations/{id}")
    ObjectNode examination(@RequestHeader(PATIENT_ID) String patient, @PathVariable String id) {
        return care.document(patient, Document.EXAM, id);
    }

    @GetMapping("/examinations/{id}/interpretation")
    ObjectNode interpretation(@RequestHeader(PATIENT_ID) String patient, @PathVariable String id) {
        return care.interpretation(patient, id);
    }

    @GetMapping("/critical-values")
    Page<ObjectNode> criticalValues(@RequestHeader(PATIENT_ID) String patient,
                                    @RequestParam(defaultValue = "20") int limit,
                                    @RequestParam(defaultValue = "0") int offset,
                                    @RequestParam(name = "active_only", defaultValue = "false") boolean activeOnly) {
        return care.documents(patient, Document.CRITICAL, activeOnly ? "PROCESSED" : null, limit, offset);
    }

    @GetMapping("/prescriptions")
    Page<ObjectNode> prescriptions(@RequestHeader(PATIENT_ID) String patient,
                                   @RequestParam(defaultValue = "20") int limit,
                                   @RequestParam(defaultValue = "0") int offset) {
        return care.documents(patient, Document.PRESCRIPTION, null, limit, offset);
    }

    @GetMapping("/prescriptions/{id}")
    ObjectNode prescription(@RequestHeader(PATIENT_ID) String patient, @PathVariable String id) {
        return care.document(patient, Document.PRESCRIPTION, id);
    }

    @RequestMapping(path = "/prescriptions/{id}/medication-guide", method = {RequestMethod.GET, RequestMethod.POST})
    ObjectNode medicationGuide(@RequestHeader(PATIENT_ID) String patient, @PathVariable String id) {
        return care.medicationGuide(patient, id);
    }

    @PostMapping("/prescriptions/{id}/medication-guide/print")
    ObjectNode recordPrint(@RequestHeader(PATIENT_ID) String patient, @PathVariable String id) {
        return care.recordPrint(patient, id);
    }

    @GetMapping("/outpatient-records")
    Page<ObjectNode> outpatientRecords(@RequestHeader(PATIENT_ID) String patient,
                                       @RequestParam(defaultValue = "20") int limit,
                                       @RequestParam(defaultValue = "0") int offset) {
        return care.documents(patient, Document.RECORD, null, limit, offset);
    }

    @GetMapping("/outpatient-records/{id}")
    ObjectNode outpatientRecord(@RequestHeader(PATIENT_ID) String patient, @PathVariable String id) {
        return care.document(patient, Document.RECORD, id);
    }

    @GetMapping("/follow-ups/plans")
    Page<FollowUpPlan> plans(@RequestHeader(PATIENT_ID) String patient,
                             @RequestParam(defaultValue = "20") int limit,
                             @RequestParam(defaultValue = "0") int offset) {
        return care.plans(patient, limit, offset);
    }

    @GetMapping("/follow-ups/pending")
    Page<FollowUpTask> pending(@RequestHeader(PATIENT_ID) String patient,
                              @RequestParam(defaultValue = "20") int limit,
                              @RequestParam(defaultValue = "0") int offset) {
        return care.pending(patient, limit, offset);
    }

    @GetMapping("/follow-ups/{id}")
    FollowUpTask followUp(@RequestHeader(PATIENT_ID) String patient, @PathVariable String id) {
        return care.followUp(patient, id);
    }

    @PostMapping("/follow-ups/{id}/submit")
    FollowUpTask submit(@RequestHeader(PATIENT_ID) String patient, @PathVariable String id,
                        @RequestBody FollowUpSubmission submission) {
        return care.submit(patient, id, submission.answers());
    }
}
