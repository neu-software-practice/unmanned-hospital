package com.neusoft.triage.queue;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.servlet.mvc.method.annotation.SseEmitter;

@RestController
@RequestMapping("/v1/ai-triage")
class CallQueueController {
    private static final String PATIENT_ID = "X-Patient-ID";
    private static final String DOCTOR_ID = "X-Doctor-ID";
    private static final String REQUEST_ID = "X-Request-ID";
    private final CallQueueService queue;
    private final CallNotificationService notifications;

    CallQueueController(CallQueueService queue, CallNotificationService notifications) {
        this.queue = queue;
        this.notifications = notifications;
    }

    @GetMapping(value = "/appointments/{appointment_id}/queue/events", produces = "text/event-stream")
    SseEmitter queueEvents(@RequestHeader(PATIENT_ID) String patientId,
                           @PathVariable("appointment_id") String appointmentId) {
        return notifications.subscribe(patientId, appointmentId);
    }

    @GetMapping("/appointments/{appointment_id}/queue")
    CallQueueService.QueueView patientQueue(@RequestHeader(PATIENT_ID) String patientId,
                                            @PathVariable("appointment_id") String appointmentId) {
        return queue.patientQueue(patientId, appointmentId);
    }

    @GetMapping("/doctor/call-queue")
    CallQueueService.QueueList doctorQueue(@RequestHeader(DOCTOR_ID) String doctorId) {
        return queue.doctorQueue(doctorId);
    }

    @PostMapping("/doctor/appointments/{appointment_id}/call")
    CallQueueService.QueueView call(@RequestHeader(DOCTOR_ID) String doctorId,
                                    @PathVariable("appointment_id") String appointmentId) {
        return queue.call(doctorId, appointmentId);
    }

    @PostMapping("/doctor/appointments/{appointment_id}/skip")
    CallQueueService.QueueView skip(@RequestHeader(DOCTOR_ID) String doctorId,
                                    @PathVariable("appointment_id") String appointmentId) {
        return queue.skip(doctorId, appointmentId);
    }

    @PostMapping("/doctor/appointments/{appointment_id}/requeue")
    CallQueueService.QueueView requeue(@RequestHeader(DOCTOR_ID) String doctorId,
                                       @PathVariable("appointment_id") String appointmentId) {
        return queue.requeue(doctorId, appointmentId);
    }

    @PostMapping("/doctor/call-next")
    CallQueueService.QueueView callNext(@RequestHeader(DOCTOR_ID) String doctorId,
                                        @RequestHeader(REQUEST_ID) String requestId) {
        return queue.callNext(doctorId, requestId);
    }
}
