package com.neusoft.triage.exam;

import java.util.List;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RestController;

@RestController
class ExamRoomAdminController {
    private final JdbcClient jdbc;

    ExamRoomAdminController(JdbcClient jdbc) {
        this.jdbc = jdbc;
    }

    record Room(String id, String name, String status, long waitingCount) {}

    @GetMapping("/v1/admin/exam-rooms")
    List<Room> rooms(@RequestHeader("X-Schedule-Admin-ID") String admin) {
        return jdbc.sql("""
                SELECT r.location_id, l.name, r.operating_status, COUNT(DISTINCT t.patient_id) AS waiting
                  FROM ai_triage_exam_room_configs r
                  JOIN ai_triage_navigation_locations l ON l.location_id = r.location_id
                  LEFT JOIN ai_triage_exam_queue_entries q ON q.location_id = r.location_id AND q.status = 'WAITING'
                  LEFT JOIN ai_triage_exam_tasks t ON t.task_id = q.task_id AND t.status = 'PENDING'
                       AND t.source_system NOT IN ('demo', 'triage-demo')
                 GROUP BY r.location_id, l.name, r.operating_status
                 ORDER BY r.location_id
                """).query((row, index) -> new Room(row.getString("location_id"), row.getString("name"),
                        row.getString("operating_status"), row.getLong("waiting"))).list();
    }
}
