package com.neusoft.triage.exam;

import com.neusoft.triage.ApiException;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.Instant;
import java.util.List;
import java.util.UUID;
import java.util.regex.Pattern;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

@Service
class ExamQueueService {
    private static final Pattern ID = Pattern.compile("[A-Za-z0-9_.-]{1,64}");
    private static final String READ = """
            SELECT task.task_id, task.exam_item_id, task.status AS task_status, task.ordered_at_ms,
                   entry.queue_entry_id, entry.location_id, loc.name AS location_name,
                   entry.status AS queue_status, entry.joined_at_ms
              FROM ai_triage_exam_tasks AS task
              LEFT JOIN ai_triage_exam_queue_entries AS entry ON entry.queue_entry_id = (
                    SELECT candidate.queue_entry_id FROM ai_triage_exam_queue_entries AS candidate
                     WHERE candidate.task_id = task.task_id
                     ORDER BY CASE WHEN candidate.status IN ('WAITING', 'IN_SERVICE') THEN 0 ELSE 1 END,
                              candidate.joined_at_ms DESC, candidate.queue_entry_id DESC
                     LIMIT 1)
              LEFT JOIN ai_triage_navigation_locations AS loc ON loc.location_id = entry.location_id
             WHERE task.patient_id = :patient
            """;

    record ExamTask(String taskId, String examItemId, String status, long orderedAtMs, QueueEntry queue) {}
    record QueueEntry(String queueEntryId, String locationId, String locationName, String status, long joinedAtMs) {}
    record TaskList(List<ExamTask> items) {}
    private record Task(String sourceSystem, String examItemId, String status) {}
    private record Room(String locationId, String name) {}

    private final JdbcClient jdbc;

    ExamQueueService(JdbcClient jdbc) {
        this.jdbc = jdbc;
    }

    TaskList list(String patient) {
        var items = jdbc.sql(READ + " ORDER BY task.ordered_at_ms, task.task_id")
                .param("patient", patient)
                .query(ExamQueueService::mapTask).list();
        return new TaskList(items);
    }

    @Transactional
    public ExamTask join(String patient, String taskId, String locationId) {
        if (!ID.matcher(taskId).matches() || (locationId != null && !ID.matcher(locationId).matches())) {
            throw new ApiException(40001, "检查任务或检查室编号格式错误");
        }
        var task = jdbc.sql("""
                SELECT source_system, exam_item_id, status FROM ai_triage_exam_tasks
                 WHERE task_id = :task AND patient_id = :patient FOR UPDATE
                """)
                .param("task", taskId).param("patient", patient)
                .query((row, index) -> new Task(row.getString("source_system"),
                        row.getString("exam_item_id"), row.getString("status")))
                .optional().orElseThrow(() -> new ApiException(40401, "未找到检查任务"));
        if (!"PENDING".equals(task.status())) {
            throw new ApiException(40901, "仅待检查任务可以排队");
        }

        ExamTask current = get(patient, taskId);
        QueueEntry entry = current.queue();
        if (entry != null && ("WAITING".equals(entry.status()) || "IN_SERVICE".equals(entry.status()))) {
            if (locationId != null && !locationId.equals(entry.locationId())) {
                throw new ApiException(40901, "该检查已在其他检查室排队");
            }
            return current;
        }

        var room = availableRoom(task, locationId);
        var queued = new QueueEntry("EXQ_" + UUID.randomUUID(), room.locationId(), room.name(),
                "WAITING", Instant.now().toEpochMilli());
        jdbc.sql("""
                INSERT INTO ai_triage_exam_queue_entries
                       (queue_entry_id, task_id, location_id, status, joined_at_ms)
                VALUES (:entry, :task, :loc, :status, :joined)
                """)
                .param("entry", queued.queueEntryId()).param("task", taskId).param("loc", room.locationId())
                .param("status", queued.status()).param("joined", queued.joinedAtMs()).update();
        return new ExamTask(taskId, task.examItemId(), task.status(), current.orderedAtMs(), queued);
    }

    private ExamTask get(String patient, String taskId) {
        return jdbc.sql(READ + " AND task.task_id = :task")
                .param("patient", patient).param("task", taskId).query(ExamQueueService::mapTask).single();
    }

    private Room availableRoom(Task task, String locationId) {
        String roomFilter = locationId == null ? "" : " AND room.location_id = :loc";
        var query = jdbc.sql("""
                SELECT room.location_id, loc.name
                  FROM ai_triage_exam_item_locations AS mapping
                  JOIN ai_triage_exam_room_configs AS room ON room.location_id = mapping.location_id
                  JOIN ai_triage_navigation_locations AS loc ON loc.location_id = room.location_id
                 WHERE mapping.source_system = :source AND mapping.exam_item_id = :item
                   AND mapping.enabled = TRUE AND room.operating_status = 'OPEN'
                   AND room.active_service_count > 0
                """ + roomFilter + " ORDER BY room.location_id LIMIT 1 FOR UPDATE")
                .param("source", task.sourceSystem()).param("item", task.examItemId());
        if (locationId != null) {
            query.param("loc", locationId);
        }
        return query.query((row, index) -> new Room(row.getString("location_id"), row.getString("name")))
                .optional().orElseThrow(() -> new ApiException(40901, "该检查暂无可排队的检查室"));
    }

    private static ExamTask mapTask(ResultSet row, int index) throws SQLException {
        String queueEntryId = row.getString("queue_entry_id");
        QueueEntry entry = queueEntryId == null ? null : new QueueEntry(queueEntryId, row.getString("location_id"),
                row.getString("location_name"), row.getString("queue_status"), row.getLong("joined_at_ms"));
        return new ExamTask(row.getString("task_id"), row.getString("exam_item_id"), row.getString("task_status"),
                row.getLong("ordered_at_ms"), entry);
    }
}
