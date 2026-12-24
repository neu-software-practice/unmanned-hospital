package com.neusoft.triage.lab;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.UUID;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Component;

/** Writes immutable exam-scheduling events inside the caller's short local transaction. */
@Component
class LabOutbox {
    static final String SOURCE_SYSTEM = "outpatient";
    static final int PAYMENT_SEQ = 10;
    static final int IN_SERVICE_SEQ = 20;
    static final int COMPLETED_TASK_SEQ = 30;
    static final int COMPLETED_QUEUE_SEQ = 40;
    static final int CANCELLED_TASK_SEQ = 50;

    record Task(String task_id, String patient_id, String source_patient_id, String source_order_id,
                String source_order_item_id, String source_registration_id, String exam_item_id,
                String status, long ordered_at_ms, Long completed_at_ms) {}
    record TaskSync(String source_system, List<Task> tasks) {}
    record QueueUpdate(String queue_entry_id, String location_id, String status, int priority,
                       long joined_at_ms, Long service_started_at_ms, Long service_ended_at_ms) {}

    private final JdbcClient jdbc;
    private final ObjectMapper json;

    LabOutbox(JdbcClient jdbc, ObjectMapper json) {
        this.jdbc = jdbc;
        this.json = json;
    }

    void payment(ExaminationService.Exam order, long now) {
        enqueueTask(order, PAYMENT_SEQ, "PENDING", null, now);
    }

    void ensurePayment(ExaminationService.Exam order, long now) {
        enqueueTask(order, PAYMENT_SEQ, "PENDING", null, now);
    }

    void inService(ExaminationService.Exam order, long acceptedAt) {
        ensurePayment(order, acceptedAt);
        enqueueQueue(order, IN_SERVICE_SEQ, "IN_SERVICE", acceptedAt, null, acceptedAt);
    }

    void completed(ExaminationService.Exam order, long completedAt) {
        ensurePayment(order, completedAt);
        long acceptedAt = order.acceptedAtMs() == null ? completedAt : order.acceptedAtMs();
        enqueueQueue(order, IN_SERVICE_SEQ, "IN_SERVICE", acceptedAt, null, completedAt);
        enqueueTask(order, COMPLETED_TASK_SEQ, "COMPLETED", completedAt, completedAt);
        enqueueQueue(order, COMPLETED_QUEUE_SEQ, "COMPLETED", acceptedAt, completedAt, completedAt);
    }

    /** Records a paid-before-acceptance refund after the payment event in the same local transaction. */
    void cancelled(ExaminationService.Exam order, long now) {
        ensurePayment(order, now);
        enqueueTask(order, CANCELLED_TASK_SEQ, "CANCELLED", null, now);
    }

    private void enqueueTask(ExaminationService.Exam order, int sequence, String status,
                             Long completedAt, long now) {
        if (exists(order.examId(), sequence)) return;
        Task task = new Task(order.examId(), order.patientId(), order.patientId(), order.encounterId(),
                order.examId(), order.appointmentId(), examItemId(order.code()), status,
                order.createdAtMs(), completedAt);
        insert(order.examId(), sequence, "TASK_SYNC", new TaskSync(SOURCE_SYSTEM, List.of(task)), now);
    }

    private void enqueueQueue(ExaminationService.Exam order, int sequence, String status,
                              long startedAt, Long endedAt, long now) {
        if (exists(order.examId(), sequence)) return;
        long joinedAt = order.paidAtMs() == null ? order.createdAtMs() : order.paidAtMs();
        QueueUpdate update = new QueueUpdate(queueEntryId(order.examId()), locationId(order.code()),
                status, 0, joinedAt, startedAt, endedAt);
        insert(order.examId(), sequence, "QUEUE_UPDATE", update, now);
    }

    private boolean exists(String examId, int sequence) {
        return jdbc.sql("""
                SELECT COUNT(*) FROM ai_triage_lab_outbox
                 WHERE exam_id=:exam AND event_seq=:sequence
                """).param("exam", examId).param("sequence", sequence).query(Long.class).single() > 0;
    }

    private void insert(String examId, int sequence, String type, Object payload, long now) {
        String body;
        try {
            body = json.writeValueAsString(payload);
        } catch (JsonProcessingException error) {
            throw new IllegalStateException("检查调度事件无法编码", error);
        }
        jdbc.sql("""
                INSERT INTO ai_triage_lab_outbox
                    (event_id, exam_id, event_seq, event_type, payload, status, attempts,
                     available_at_ms, created_at_ms)
                VALUES (:id, :exam, :sequence, :type, :payload, 'PENDING', 0, :now, :now)
                """).param("id", "EVT_" + UUID.randomUUID()).param("exam", examId)
                .param("sequence", sequence).param("type", type).param("payload", body)
                .param("now", now).update();
    }

    static String examItemId(String code) {
        return code;
    }

    static String locationId(String code) {
        return switch (code) {
            case "CT" -> "ct";
            case "US" -> "ultrasound";
            default -> "blood";
        };
    }

    static String queueEntryId(String taskId) {
        return "JQ_" + UUID.nameUUIDFromBytes(taskId.getBytes(StandardCharsets.UTF_8))
                .toString().replace("-", "");
    }
}
