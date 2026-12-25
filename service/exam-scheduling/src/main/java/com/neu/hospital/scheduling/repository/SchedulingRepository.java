package com.neu.hospital.scheduling.repository;

import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.stereotype.Repository;
import org.springframework.transaction.annotation.Transactional;
import java.nio.charset.StandardCharsets;
import java.util.*;

@Repository
public class SchedulingRepository {
    private static final String DEMO_SOURCE_SQL = "'demo','triage-demo'";
    private static final String VISIBLE_TASK_SQL =
            "(t.source_system NOT IN (" + DEMO_SOURCE_SQL + ") OR ?=TRUE AND NOT EXISTS (" +
            "SELECT 1 FROM ai_triage_exam_tasks formal_task " +
            "WHERE formal_task.patient_id=t.patient_id AND formal_task.source_system NOT IN (" + DEMO_SOURCE_SQL + ")))";

    private final JdbcTemplate jdbc;
    public SchedulingRepository(JdbcTemplate jdbc) { this.jdbc = jdbc; }

    public record TaskRow(String taskId, String patientId, String sourceSystem, String examItemId) {}
    public record RoomRow(String locationId, int capacity, String calculationVersion) {}
    public record MappingRow(String locationId, int serviceSeconds) {}
    public record QueueRow(String taskId, String status, int priority, long joinedAtMs,
                           Long serviceStartedAtMs, Integer serviceSeconds) {}
    public record CostRow(double distanceM, double timeS, String version) {}

    public List<TaskRow> pendingTasks(String patientId) {
        return pendingTasks(patientId, false);
    }

    public List<TaskRow> pendingTasks(String patientId, boolean demoEnabled) {
        return jdbc.query("SELECT t.task_id,t.patient_id,t.source_system,t.exam_item_id FROM ai_triage_exam_tasks t " +
                        "WHERE t.patient_id=? AND t.status='PENDING' AND " + VISIBLE_TASK_SQL +
                        " ORDER BY t.ordered_at_ms,t.task_id",
                (rs,n)->new TaskRow(rs.getString(1),rs.getString(2),rs.getString(3),rs.getString(4)),
                patientId, demoEnabled);
    }

    public List<MappingRow> mappings(String sourceSystem, String examItemId) {
        return jdbc.query("SELECT m.location_id,m.estimated_service_s FROM ai_triage_exam_item_locations m " +
                        "JOIN ai_triage_exam_room_configs r ON r.location_id=m.location_id " +
                        "WHERE m.source_system=? AND m.exam_item_id=? AND m.enabled=1 AND r.operating_status='OPEN' AND r.active_service_count>0 ORDER BY m.location_id",
                (rs,n)->new MappingRow(rs.getString(1),rs.getInt(2)), sourceSystem, examItemId);
    }

    public Map<String, RoomRow> openRooms(Collection<String> locationIds) {
        if (locationIds.isEmpty()) return Map.of();
        String marks = String.join(",", Collections.nCopies(locationIds.size(), "?"));
        List<RoomRow> rows = jdbc.query("SELECT location_id,active_service_count,'' AS calculation_version FROM ai_triage_exam_room_configs " +
                        "WHERE location_id IN ("+marks+") AND operating_status='OPEN' AND active_service_count>0",
                (rs,n)->new RoomRow(rs.getString(1),rs.getInt(2),rs.getString(3)), locationIds.toArray());
        Map<String,RoomRow> out=new HashMap<>(); rows.forEach(r->out.put(r.locationId(),r)); return out;
    }

    public List<QueueRow> queue(String locationId) {
        return queue(locationId, false);
    }

    /** Queue work in a room is separated by the same formal/demo boundary as planning. */
    public List<QueueRow> queue(String locationId, boolean demoOnly) {
        String sourceFilter = demoOnly ? " AND t.source_system IN (" + DEMO_SOURCE_SQL + ")" :
                " AND t.source_system NOT IN (" + DEMO_SOURCE_SQL + ")";
        return jdbc.query("SELECT q.task_id,q.status,q.priority,q.joined_at_ms,q.service_started_at_ms, " +
                        "m.estimated_service_s AS service_seconds " +
                        "FROM ai_triage_exam_queue_entries q JOIN ai_triage_exam_tasks t ON t.task_id=q.task_id " +
                        "LEFT JOIN ai_triage_exam_item_locations m ON m.exam_item_id=t.exam_item_id AND m.location_id=q.location_id AND m.source_system=t.source_system " +
                        "WHERE q.location_id=? AND q.status IN ('WAITING','IN_SERVICE') AND t.status='PENDING'" + sourceFilter + " " +
                        "ORDER BY CASE WHEN q.status='IN_SERVICE' THEN 0 ELSE 1 END,q.priority DESC,q.joined_at_ms,q.queue_entry_id",
                (rs,n)->new QueueRow(rs.getString(1),rs.getString(2),rs.getInt(3),rs.getLong(4),
                        rs.getObject(5,Long.class),rs.getObject(6,Integer.class)), locationId);
    }

    public CostRow cost(String from, String to) {
        List<CostRow> rows=jdbc.query("SELECT distance_m,estimated_time_s,calculation_version FROM ai_triage_navigation_costs WHERE from_location_id=? AND to_location_id=?",
                (rs,n)->new CostRow(rs.getDouble(1),rs.getDouble(2),rs.getString(3)),from,to);
        return rows.isEmpty()?null:rows.get(0);
    }

    public String latestCostVersion() {
        List<String> v=jdbc.query("SELECT calculation_version FROM ai_triage_navigation_costs ORDER BY updated_at_ms DESC LIMIT 1",(rs,n)->rs.getString(1));
        if(v.isEmpty()) throw new IllegalStateException("导航成本表为空，请先导入 navigation 数据");
        return v.get(0);
    }

    public Optional<PlanHeader> activePlan(String patientId) {
        List<PlanHeader> rows=jdbc.query("SELECT plan_id,revision FROM ai_triage_exam_plans WHERE patient_id=? AND status='ACTIVE' FOR UPDATE",
                (rs,n)->new PlanHeader(rs.getString(1),rs.getInt(2)),patientId);
        return rows.stream().findFirst();
    }
    public record PlanHeader(String planId,int revision) {}
    public int nextRevision(String planId) {
        List<Integer> rows=jdbc.query("SELECT COALESCE(MAX(revision),0)+1 FROM ai_triage_exam_plans WHERE plan_id=?",
                (rs,n)->rs.getInt(1),planId);
        return rows.get(0);
    }
    public void supersedeActive(String patientId) {
        jdbc.update("UPDATE ai_triage_exam_plans SET status='SUPERSEDED' WHERE patient_id=? AND status='ACTIVE'",patientId);
    }
    public void insertPlan(String planId,int revision,String patientId,String start,String version,long now) {
        jdbc.update("INSERT INTO ai_triage_exam_plans(plan_id,revision,patient_id,start_location_id,status,generated_at_ms,navigation_cost_version) VALUES(?,?,?,?, 'ACTIVE',?,?)",
                planId,revision,patientId,start,now,version);
    }
    public void insertPlanItem(String planId,int revision,int order,String taskId,String locationId,long arrival,int wait) {
        jdbc.update("INSERT INTO ai_triage_exam_plan_items(plan_id,revision,order_index,task_id,location_id,estimated_arrival_at_ms,estimated_wait_s) VALUES(?,?,?,?,?,?,?)",
                planId,revision,order,taskId,locationId,arrival,wait);
    }
    public List<Map<String,Object>> planItems(String planId,int revision) {
        return planItems(planId, revision, false);
    }
    public List<Map<String,Object>> planItems(String planId,int revision,boolean demoEnabled) {
        return jdbc.queryForList("SELECT i.order_index,i.task_id,t.exam_item_id,i.location_id,i.estimated_arrival_at_ms,i.estimated_wait_s,i.arrived_at_ms,m.estimated_service_s " +
                "FROM ai_triage_exam_plan_items i JOIN ai_triage_exam_tasks t ON t.task_id=i.task_id " +
                "LEFT JOIN ai_triage_exam_item_locations m ON m.exam_item_id=t.exam_item_id AND m.location_id=i.location_id AND m.source_system=t.source_system " +
                "WHERE i.plan_id=? AND i.revision=? AND " + VISIBLE_TASK_SQL + " ORDER BY i.order_index",
                planId,revision,demoEnabled);
    }
    public Map<String,Object> planHeader(String planId,int revision,String patientId) {
        List<Map<String,Object>> rows=jdbc.queryForList("SELECT plan_id,revision,patient_id,start_location_id,navigation_cost_version,status,generated_at_ms FROM ai_triage_exam_plans WHERE plan_id=? AND revision=? AND patient_id=?",planId,revision,patientId);
        return rows.isEmpty()?null:rows.get(0);
    }
    public Long markArrived(String planId,int revision,String patientId,String taskId,long at) {
        return markArrived(planId, revision, patientId, taskId, at, false);
    }
    public Long markArrived(String planId,int revision,String patientId,String taskId,long at,boolean demoEnabled) {
        List<Long> existing=jdbc.query("SELECT i.arrived_at_ms FROM ai_triage_exam_plan_items i JOIN ai_triage_exam_plans p ON p.plan_id=i.plan_id AND p.revision=i.revision " +
                        "JOIN ai_triage_exam_tasks t ON t.task_id=i.task_id " +
                "WHERE i.plan_id=? AND i.revision=? AND i.task_id=? AND p.patient_id=? AND t.patient_id=p.patient_id " +
                        "AND p.status='ACTIVE' AND " + VISIBLE_TASK_SQL,
                (rs,n)->{long v=rs.getLong(1);return rs.wasNull()?null:v;},planId,revision,taskId,patientId,demoEnabled);
        if(existing.isEmpty())return null;
        if(existing.get(0)!=null)return existing.get(0);
        jdbc.update("UPDATE ai_triage_exam_plan_items SET arrived_at_ms=? WHERE plan_id=? AND revision=? AND task_id=? AND arrived_at_ms IS NULL",at,planId,revision,taskId);
        return at;
    }

    @Transactional
    public void syncTask(String sourceSystem, com.neu.hospital.scheduling.api.TaskSyncRequest.Task t, long syncedAt) {
        List<String> locked=jdbc.query("SELECT status FROM ai_triage_exam_tasks WHERE task_id=? FOR UPDATE",
                (rs,n)->rs.getString(1),t.task_id());
        String previous=locked.isEmpty()?null:locked.get(0);
        Long completedAt="COMPLETED".equals(t.status())?t.completed_at_ms():null;
        jdbc.update("INSERT INTO ai_triage_exam_tasks(task_id,patient_id,source_system,source_patient_id,source_order_id,source_order_item_id,source_registration_id,exam_item_id,status,ordered_at_ms,completed_at_ms,synced_at_ms) " +
                "VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE " +
                "patient_id=IF(status IN ('COMPLETED','CANCELLED'),patient_id,VALUES(patient_id)), " +
                "source_patient_id=IF(status IN ('COMPLETED','CANCELLED'),source_patient_id,VALUES(source_patient_id)), " +
                "source_order_id=IF(status IN ('COMPLETED','CANCELLED'),source_order_id,VALUES(source_order_id)), " +
                "source_order_item_id=IF(status IN ('COMPLETED','CANCELLED'),source_order_item_id,VALUES(source_order_item_id)), " +
                "source_registration_id=IF(status IN ('COMPLETED','CANCELLED'),source_registration_id,VALUES(source_registration_id)), " +
                "exam_item_id=IF(status IN ('COMPLETED','CANCELLED'),exam_item_id,VALUES(exam_item_id)), " +
                "ordered_at_ms=IF(status IN ('COMPLETED','CANCELLED'),ordered_at_ms,VALUES(ordered_at_ms)), " +
                "completed_at_ms=CASE WHEN status IN ('COMPLETED','CANCELLED') THEN completed_at_ms " +
                "WHEN VALUES(status)='COMPLETED' THEN VALUES(completed_at_ms) " +
                "WHEN VALUES(status)='CANCELLED' THEN NULL ELSE completed_at_ms END, " +
                "synced_at_ms=IF(status IN ('COMPLETED','CANCELLED'),synced_at_ms,VALUES(synced_at_ms)), " +
                "status=IF(status IN ('COMPLETED','CANCELLED'),status,VALUES(status))",
                t.task_id(),t.patient_id(),sourceSystem,t.source_patient_id(),t.source_order_id(),t.source_order_item_id(),t.source_registration_id(),t.exam_item_id(),t.status(),t.ordered_at_ms(),completedAt,syncedAt);
        // The task lock serializes this cancellation with every queue insert. All queue rows change
        // in the same transaction, including a WAITING row created after the patient arrived.
        if("CANCELLED".equals(t.status())&&!"COMPLETED".equals(previous)){
            jdbc.update("UPDATE ai_triage_exam_queue_entries SET status='CANCELLED', " +
                    "service_ended_at_ms=COALESCE(service_ended_at_ms,GREATEST(COALESCE(service_started_at_ms,joined_at_ms),?)) " +
                    "WHERE task_id=? AND status IN ('WAITING','IN_SERVICE')",syncedAt,t.task_id());
        }
    }

    /** The queue identity is shared by Journey arrivals and the internal queue update API. */
    public static String queueEntryId(String taskId) {
        return "JQ_" + UUID.nameUUIDFromBytes(taskId.getBytes(StandardCharsets.UTF_8)).toString().replace("-", "");
    }

    @Transactional
    public void upsertQueue(String suppliedQueueEntryId,String taskId,String locationId,String status,int priority,long joinedAt,Long startedAt,Long endedAt) {
        List<String> taskStatus=jdbc.query("SELECT status FROM ai_triage_exam_tasks WHERE task_id=? FOR UPDATE",
                (rs,n)->rs.getString(1),taskId);
        // The terminal task and queue events are delivered independently. A completed task may
        // still receive its matching queue completion, while cancelled tasks and stale active
        // queue snapshots must never create or revive an entry.
        if(taskStatus.isEmpty())return;
        String taskState=taskStatus.get(0);
        if(!"PENDING".equals(taskState)&&!("COMPLETED".equals(taskState)&&"COMPLETED".equals(status)))return;
        jdbc.update("INSERT INTO ai_triage_exam_queue_entries(queue_entry_id,task_id,location_id,status,priority,joined_at_ms,service_started_at_ms,service_ended_at_ms) VALUES(?,?,?,?,?,?,?,?) " +
                "ON DUPLICATE KEY UPDATE " +
                "priority=IF(status='WAITING',VALUES(priority),priority), " +
                "service_started_at_ms=CASE " +
                "WHEN status IN ('COMPLETED','CANCELLED') THEN service_started_at_ms " +
                "WHEN status='IN_SERVICE' THEN COALESCE(service_started_at_ms,VALUES(service_started_at_ms),joined_at_ms) " +
                "WHEN VALUES(status) IN ('IN_SERVICE','COMPLETED') THEN COALESCE(service_started_at_ms,VALUES(service_started_at_ms),joined_at_ms) " +
                "WHEN VALUES(status)='CANCELLED' THEN COALESCE(service_started_at_ms,VALUES(service_started_at_ms)) " +
                "ELSE service_started_at_ms END, " +
                "service_ended_at_ms=CASE " +
                "WHEN status IN ('COMPLETED','CANCELLED') THEN service_ended_at_ms " +
                "WHEN VALUES(status) IN ('COMPLETED','CANCELLED') THEN COALESCE(VALUES(service_ended_at_ms),VALUES(service_started_at_ms),service_started_at_ms,joined_at_ms) " +
                "ELSE service_ended_at_ms END, " +
                "status=CASE WHEN status IN ('COMPLETED','CANCELLED') THEN status " +
                "WHEN VALUES(status) IN ('COMPLETED','CANCELLED') THEN VALUES(status) " +
                "WHEN status='IN_SERVICE' THEN 'IN_SERVICE' " +
                "WHEN VALUES(status)='IN_SERVICE' THEN 'IN_SERVICE' ELSE 'WAITING' END",
                queueEntryId(taskId),taskId,locationId,status,priority,joinedAt,startedAt,endedAt);
    }
}
