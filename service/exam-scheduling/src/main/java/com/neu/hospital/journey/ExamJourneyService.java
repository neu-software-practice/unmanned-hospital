package com.neu.hospital.journey;

import com.neu.hospital.scheduling.api.*;
import com.neu.hospital.scheduling.service.ExamSchedulingService;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.stereotype.Service;
import org.springframework.transaction.support.TransactionTemplate;
import org.springframework.transaction.PlatformTransactionManager;
import org.springframework.web.server.ResponseStatusException;
import org.springframework.http.HttpStatus;
import java.util.*;

/** Demo workflow is deliberately single-instance; durable state survives restarts. */
@Service
public class ExamJourneyService {
    private final JdbcTemplate jdbc;
    private final ExamSchedulingService scheduling;
    private final TransactionTemplate tx;
    private final boolean enabled;
    public ExamJourneyService(JdbcTemplate jdbc, ExamSchedulingService scheduling,
            PlatformTransactionManager transactions, @Value("${app.demo-enabled:false}") boolean enabled) {
        this.jdbc=jdbc; this.scheduling=scheduling; this.tx=new TransactionTemplate(transactions); this.enabled=enabled;
    }
    public record Step(String plan_id, int revision, String task_id) {}
    public record Journey(String status, String current_location, PlanDtos.Plan plan,
                          PlanDtos.PlanItem current_task, List<Map<String,Object>> tasks, Map<String,Object> queue) {}
    private void demo() {
        if(!enabled) throw new ResponseStatusException(HttpStatus.FORBIDDEN,"演示检查流程未开启");
    }
    public synchronized boolean canRestart(String patient) {
        if(!enabled) return false;
        var sources=jdbc.queryForList("SELECT source_system FROM ai_triage_exam_tasks WHERE patient_id=?",String.class,patient);
        return !sources.isEmpty() && sources.stream().allMatch("demo"::equals);
    }
    public synchronized Journey restart(String patient) {
        if(!enabled) throw new ResponseStatusException(HttpStatus.FORBIDDEN,"当前环境不支持重新开始");
        tx.executeWithoutResult(status->{
            jdbc.queryForList("SELECT task_id FROM ai_triage_exam_tasks WHERE patient_id=? ORDER BY task_id FOR UPDATE",patient);
            if(!canRestart(patient)) throw new IllegalStateException("当前检查任务不支持重新开始");
            jdbc.queryForList("SELECT plan_id FROM ai_triage_exam_plans WHERE patient_id=? ORDER BY plan_id,revision FOR UPDATE",patient);
            jdbc.update("DELETE q FROM ai_triage_exam_queue_entries q JOIN ai_triage_exam_tasks t ON t.task_id=q.task_id WHERE t.patient_id=? AND t.source_system='demo'",patient);
            jdbc.update("UPDATE ai_triage_exam_plans SET status='SUPERSEDED' WHERE patient_id=? AND status IN ('ACTIVE','COMPLETED')",patient);
            jdbc.update("UPDATE ai_triage_exam_tasks SET status='PENDING',completed_at_ms=NULL,synced_at_ms=? WHERE patient_id=? AND source_system='demo'",System.currentTimeMillis(),patient);
        });
        return read(patient);
    }
    public synchronized Journey read(String patient) {
        var tasks=jdbc.queryForList("SELECT task_id,exam_item_id,status FROM ai_triage_exam_tasks WHERE patient_id=? ORDER BY ordered_at_ms,task_id",patient);
        var headers=jdbc.queryForList("SELECT plan_id,revision,status,start_location_id FROM ai_triage_exam_plans WHERE patient_id=? ORDER BY (status='ACTIVE') DESC,generated_at_ms DESC,revision DESC LIMIT 1",patient);
        if(headers.isEmpty()) return new Journey("EMPTY",null,null,null,tasks,null);
        var header=headers.get(0);
        String location=(String)header.get("start_location_id");
        // A completed plan item preserves the last confirmed room across process restarts.
        var completed=jdbc.queryForList("SELECT i.location_id FROM ai_triage_exam_plan_items i JOIN ai_triage_exam_plans p ON p.plan_id=i.plan_id AND p.revision=i.revision JOIN ai_triage_exam_tasks t ON t.task_id=i.task_id WHERE p.patient_id=? AND t.patient_id=? AND p.plan_id=? AND p.revision=? AND t.status='COMPLETED' AND i.arrived_at_ms IS NOT NULL ORDER BY t.completed_at_ms DESC,i.order_index DESC LIMIT 1",patient,patient,header.get("plan_id"),header.get("revision"));
        if(!completed.isEmpty()) location=(String)completed.get(0).get("location_id");
        var pending=new HashSet<String>();
        tasks.stream().filter(t->"PENDING".equals(t.get("status"))).forEach(t->pending.add((String)t.get("task_id")));
        if(pending.isEmpty()) return new Journey("COMPLETED",location,null,null,tasks,null);
        if(!"ACTIVE".equals(header.get("status"))) return new Journey("EMPTY",null,null,null,tasks,null);
        var plan=scheduling.getActivePlan(patient,(String)header.get("plan_id"));
        boolean needsReplan=plan.exam_sequence().stream().anyMatch(t->!pending.contains(t.task_id()));
        if(needsReplan) return new Journey("REPLAN_REQUIRED",location,plan,null,tasks,null);
        var current=plan.exam_sequence().stream().findFirst().orElse(null);
        if(current!=null && current.arrived_at_ms()!=null) location=current.room_id();
        return new Journey("ACTIVE",location,plan,current,tasks,current==null?null:queue(patient,current.room_id()));
    }
    public synchronized Journey start(String patient,String location) {
        demo();
        if(location==null||location.isBlank()) throw new IllegalArgumentException("缺少起点");
        var old=read(patient);
        if(!"EMPTY".equals(old.status())) return old;
        if(old.tasks().stream().noneMatch(t->"PENDING".equals(t.get("status")))) throw new IllegalStateException("没有待检查任务");
        // Failed initial optimization creates no invented session state: retry with the chosen origin.
        scheduling.optimize(patient,new OptimizeRequest(location,null,List.of()));
        return read(patient);
    }
    public synchronized Journey replan(String patient) {
        demo(); var current=read(patient);
        if(!"REPLAN_REQUIRED".equals(current.status())) return current;
        // The old ACTIVE revision with completed items is the durable retry marker.
        scheduling.optimize(patient,new OptimizeRequest(current.current_location(),null,List.of()));
        return read(patient);
    }
    private PlanDtos.PlanItem requireCurrent(String patient,Step step) {
        if(step==null||step.task_id()==null||step.plan_id()==null) throw new IllegalArgumentException("缺少当前任务");
        var journey=read(patient);
        if(!"ACTIVE".equals(journey.status())||journey.current_task()==null||journey.plan()==null||!journey.plan().plan_id().equals(step.plan_id())||journey.plan().revision()!=step.revision()||!journey.current_task().task_id().equals(step.task_id())) throw new IllegalStateException("当前任务或方案版本已变化，请刷新");
        return journey.current_task();
    }
    public synchronized Journey arrive(String patient,Step step) {
        demo();
        tx.executeWithoutResult(s->{
            lock(patient); var item=requireCurrent(patient,step); long now=System.currentTimeMillis();
            scheduling.markArrived(patient,step.plan_id(),step.revision(),step.task_id());
            jdbc.update("INSERT INTO ai_triage_exam_queue_entries(queue_entry_id,task_id,location_id,status,priority,joined_at_ms) VALUES(?,?,?,'WAITING',0,?) ON DUPLICATE KEY UPDATE queue_entry_id=queue_entry_id", "JQ_"+UUID.nameUUIDFromBytes(step.task_id().getBytes(java.nio.charset.StandardCharsets.UTF_8)).toString().replace("-",""),step.task_id(),item.room_id(),now);
        });
        return read(patient);
    }
    private void lock(String patient) {
        jdbc.queryForList("SELECT task_id FROM ai_triage_exam_tasks WHERE patient_id=? ORDER BY task_id FOR UPDATE",patient);
        if(jdbc.queryForList("SELECT plan_id,revision FROM ai_triage_exam_plans WHERE patient_id=? ORDER BY plan_id,revision FOR UPDATE",patient).isEmpty()) throw new IllegalStateException("请先生成计划");
    }
    public synchronized Journey complete(String patient,Step step,String requestId) {
        demo();
        // Request ID is tracing only. Idempotence is the persisted task's terminal state.
        if(requestId==null||!requestId.matches("[A-Za-z0-9_-]{1,128}")) throw new IllegalArgumentException("X-Request-ID 必须为1至128位字母数字下划线或连字符");
        if(step==null||step.task_id()==null||step.plan_id()==null) throw new IllegalArgumentException("缺少当前任务");
        tx.executeWithoutResult(s->{
            lock(patient);
            var history=jdbc.queryForList("SELECT t.status,i.arrived_at_ms FROM ai_triage_exam_plan_items i JOIN ai_triage_exam_plans p ON p.plan_id=i.plan_id AND p.revision=i.revision JOIN ai_triage_exam_tasks t ON t.task_id=i.task_id WHERE p.patient_id=? AND t.patient_id=? AND i.plan_id=? AND i.revision=? AND i.task_id=?",patient,patient,step.plan_id(),step.revision(),step.task_id());
            if(history.isEmpty()) throw new IllegalStateException("方案或任务不属于当前患者");
            var item=history.get(0);
            if(item.get("arrived_at_ms")==null) throw new IllegalStateException("请先到达当前检查室");
            if("COMPLETED".equals(item.get("status"))) return;
            requireCurrent(patient,step);
            long now=System.currentTimeMillis();
            jdbc.update("UPDATE ai_triage_exam_tasks SET status='COMPLETED',completed_at_ms=?,synced_at_ms=? WHERE patient_id=? AND task_id=? AND status='PENDING'",now,now,patient,step.task_id());
            jdbc.update("UPDATE ai_triage_exam_queue_entries SET status='COMPLETED',service_started_at_ms=COALESCE(service_started_at_ms,?),service_ended_at_ms=? WHERE task_id=? AND status IN ('WAITING','IN_SERVICE')",now,now,step.task_id());
            int remaining=jdbc.queryForObject("SELECT COUNT(*) FROM ai_triage_exam_tasks WHERE patient_id=? AND status='PENDING'",Integer.class,patient);
            if(remaining==0) jdbc.update("UPDATE ai_triage_exam_plans SET status='COMPLETED' WHERE patient_id=? AND status='ACTIVE'",patient);
        });
        try { return replan(patient); } catch(IllegalStateException e) { return read(patient); }
    }
    public synchronized Map<String,Object> queue(String patient,String location) {
        var rows=jdbc.queryForList("SELECT q.queue_entry_id,q.status,t.patient_id FROM ai_triage_exam_queue_entries q JOIN ai_triage_exam_tasks t ON t.task_id=q.task_id WHERE q.location_id=? AND q.status IN ('WAITING','IN_SERVICE') ORDER BY CASE WHEN q.status='IN_SERVICE' THEN 0 ELSE 1 END,q.priority DESC,q.joined_at_ms,q.queue_entry_id",location);
        List<Map<String,Object>> entries=new ArrayList<>(); int waiting=0,serving=0,position=0; Integer mine=null;
        for(var r:rows) {
            boolean me=patient.equals(r.get("patient_id")); boolean waits="WAITING".equals(r.get("status"));
            if(waits) { waiting++; position++; if(me) mine=position; } else serving++;
            entries.add(Map.of("ticket",String.format("Q%03d",entries.size()+1),"status",r.get("status"),"is_me",me));
        }
        Map<String,Object> out=new LinkedHashMap<>(); out.put("location_id",location);out.put("waiting_count",waiting);out.put("in_service_count",serving);out.put("my_position",mine);out.put("entries",entries);out.put("updated_at_ms",System.currentTimeMillis());return out;
    }
}
