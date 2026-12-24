package com.neusoft.triage.exam;

import com.neusoft.triage.exam.ExamQueueService.ExamTask;
import com.neusoft.triage.exam.ExamQueueService.TaskList;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/v1/ai-triage/exam-queue")
class ExamQueueController {
    private static final String PATIENT_ID = "X-Patient-ID";
    private final ExamQueueService queue;

    ExamQueueController(ExamQueueService queue) {
        this.queue = queue;
    }

    record JoinExamQueue(String locationId) {}

    @GetMapping
    TaskList list(@RequestHeader(PATIENT_ID) String patient) {
        return queue.list(patient);
    }

    @PostMapping("/{task_id}/join")
    ExamTask join(@RequestHeader(PATIENT_ID) String patient, @PathVariable("task_id") String taskId,
                  @RequestBody(required = false) JoinExamQueue request) {
        return queue.join(patient, taskId, request == null ? null : request.locationId());
    }
}
