package com.neu.hospital.journey;

import com.neu.hospital.scheduling.api.*;
import com.neu.hospital.scheduling.repository.SchedulingRepository;
import com.neu.hospital.scheduling.service.ExamSchedulingService;
import com.neu.hospital.scheduling.service.ExamTaskSources;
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
    private void requireTaskWriteEnabled(String patient) {
        if(!enabled && !hasFormalBusiness(patient)) demo();
    }
    private boolean hasFormalBusiness(String patient) {
        return jdbc.queryForList("SELECT source_system FROM ai_triage_exam_tasks WHERE patient_id=?",String.class,patient)
                .stream().anyMatch(ExamTaskSources::isFormal);
    }
    private List<Map<String,Object>> visibleTasks(String patient) {
        var all=jdbc.queryForList("SELECT task_id,exam_item_id,status,source_system,source_registration_id,source_order_id,ordered_at_ms FROM ai_triage_exam_tasks WHERE patient_id=? ORDER BY ordered_at_ms,task_id",patient);
        boolean hasFormal=all.stream().map(row->(String)row.get("source_system")).anyMatch(ExamTaskSources::isFormal);
        return all.stream().filter(row->ExamTaskSources.isVisible((String)row.get("source_system"),enabled,hasFormal)).toList();
    }
    public synchronized Journey readForAppointment(String patient, String appointmentId) {
        if (appointmentId == null || appointmentId.isBlank()) {
            return new Journey("EMPTY", null, null, null, List.of(), null);
        }
        var tasks = jdbc.queryForList("SELECT task_id,exam_item_id,status,source_system,source_registration_id,source_order_id,ordered_at_ms " +
                "FROM ai_triage_exam_tasks WHERE patient_id=? AND source_registration_id=? AND status IN ('PENDING','COMPLETED') " +
                "ORDER BY ordered_at_ms,task_id", patient, appointmentId);
        boolean hasFormal = tasks.stream().map(row -> (String) row.get("source_system")).anyMatch(ExamTaskSources::isFormal);
        tasks = tasks.stream()
                .filter(row -> ExamTaskSources.isVisible((String) row.get("source_system"), enabled, hasFormal))
                .toList();
        return read(patient, tasks, appointmentId);
    }
    public synchronized boolean canRestart(String patient) {
        if(!enabled) return false;
        var sources=jdbc.queryForList("SELECT source_system FROM ai_triage_exam_tasks WHERE patient_id=?",String.class,patient);
        return !sources.isEmpty() && sources.stream().allMatch(ExamTaskSources::isDemo);
    }
    public synchronized Journey restart(String patient) {
        if(!enabled) throw new ResponseStatusException(HttpStatus.FORBIDDEN,"当前环境不支持重新开始");
        tx.executeWithoutResult(status->{
            jdbc.queryForList("SELECT task_id FROM ai_triage_exam_tasks WHERE patient_id=? ORDER BY task_id FOR UPDATE",patient);
            if(!canRestart(patient)) throw new IllegalStateException("当前检查任务不支持重新开始");
            jdbc.queryForList("SELECT plan_id FROM ai_triage_exam_plans WHERE patient_id=? ORDER BY plan_id,revision FOR UPDATE",patient);
            jdbc.update("DELETE q FROM ai_triage_exam_queue_entries q JOIN ai_triage_exam_tasks t ON t.task_id=q.task_id WHERE t.patient_id=? AND t.source_system IN ('demo','triage-demo')",patient);
            jdbc.update("UPDATE ai_triage_exam_plans SET status='SUPERSEDED' WHERE patient_id=? AND status IN ('ACTIVE','COMPLETED')",patient);
            jdbc.update("UPDATE ai_triage_exam_tasks SET status='PENDING',completed_at_ms=NULL,synced_at_ms=? WHERE patient_id=? AND source_system IN ('demo','triage-demo')",System.currentTimeMillis(),patient);
        });
        return read(patient);
    }
    public synchronized Journey read(String patient) {
        return read(patient, visibleTasks(patient));
    }
    private Journey read(String patient, List<Map<String,Object>> tasks) {
        return read(patient, tasks, null);
    }
    private Journey read(String patient, List<Map<String,Object>> tasks, String appointmentId) {
        if(tasks.isEmpty()) return new Journey("EMPTY",null,null,null,tasks,null);
        var headers=appointmentId==null
                ? jdbc.queryForList("SELECT plan_id,revision,status,start_location_id FROM ai_triage_exam_plans WHERE patient_id=? ORDER BY (status='ACTIVE') DESC,generated_at_ms DESC,revision DESC LIMIT 1",patient)
                : jdbc.queryForList("SELECT p.plan_id,p.revision,p.status,p.start_location_id FROM ai_triage_exam_plans p WHERE p.patient_id=? " +
                    "AND EXISTS (SELECT 1 FROM ai_triage_exam_plan_items i JOIN ai_triage_exam_tasks t ON t.task_id=i.task_id " +
                    "WHERE i.plan_id=p.plan_id AND i.revision=p.revision AND t.patient_id=? AND t.source_registration_id=? AND t.status IN ('PENDING','COMPLETED')) " +
                    "ORDER BY (p.status='ACTIVE') DESC,p.generated_at_ms DESC,p.revision DESC LIMIT 1",patient,patient,appointmentId);
        var pending=new HashSet<String>();
        tasks.stream().filter(t->"PENDING".equals(t.get("status"))).forEach(t->pending.add((String)t.get("task_id")));
        if(headers.isEmpty()) return new Journey(pending.isEmpty()?"COMPLETED":"EMPTY",null,null,null,tasks,null);
        var header=headers.get(0); var scopedIds=new HashSet<String>();
        tasks.forEach(t->scopedIds.add((String)t.get("task_id")));
        String location=pending.isEmpty()?null:(String)header.get("start_location_id");
        // A terminal plan item preserves the last confirmed room across cancellation and restarts.
        var completed=jdbc.queryForList("SELECT i.location_id,i.task_id FROM ai_triage_exam_plan_items i JOIN ai_triage_exam_plans p ON p.plan_id=i.plan_id AND p.revision=i.revision JOIN ai_triage_exam_tasks t ON t.task_id=i.task_id WHERE p.patient_id=? AND t.patient_id=? AND p.plan_id=? AND p.revision=? AND t.status IN ('COMPLETED','CANCELLED') AND i.arrived_at_ms IS NOT NULL ORDER BY COALESCE(t.completed_at_ms,i.arrived_at_ms) DESC,i.order_index DESC",patient,patient,header.get("plan_id"),header.get("revision"));
        var completedLocation=completed.stream().filter(row->row.get("task_id")==null||scopedIds.contains(row.get("task_id")))
                .map(row->(String)row.get("location_id")).findFirst();
        if(completedLocation.isPresent()) location=completedLocation.get();
        if(pending.isEmpty()) return new Journey("COMPLETED",location,null,null,tasks,null);
        if(!"ACTIVE".equals(header.get("status"))) return new Journey("EMPTY",null,null,null,tasks,null);
        PlanDtos.Plan plan;
        try {
            plan=scheduling.getActivePlan(patient,(String)header.get("plan_id"));
        } catch(NoSuchElementException hiddenPlan) {
            return new Journey("EMPTY",null,null,null,tasks,null);
        }
        plan=new PlanDtos.Plan(plan.plan_id(),plan.revision(),plan.patient_id(),plan.current_location(),
                plan.navigation_cost_version(),plan.status(),plan.generated_at_ms(),plan.total_wait_s(),
                plan.total_walk_s(),plan.total_exam_s(),plan.objective_value(),
                plan.exam_sequence().stream().filter(item->scopedIds.contains(item.task_id())).toList());
        var planned=plan.exam_sequence().stream().map(PlanDtos.PlanItem::task_id).collect(java.util.stream.Collectors.toSet());
        boolean needsReplan=planned.stream().anyMatch(t->!pending.contains(t))||pending.stream().anyMatch(t->!planned.contains(t));
        var current=plan.exam_sequence().stream().findFirst().orElse(null);
        // A map update can invalidate an unstarted plan, but must not reset an
        // arrival or remove the patient's current queue while they are waiting.
        if(current!=null && current.arrived_at_ms()==null) {
            var versions=jdbc.queryForList("SELECT DISTINCT calculation_version FROM ai_triage_navigation_costs",String.class);
            needsReplan=needsReplan || (versions.size()==1 && !Objects.equals(plan.navigation_cost_version(),versions.get(0)));
        }
        if(needsReplan) return new Journey("REPLAN_REQUIRED",location,plan,null,tasks,null);
        if(current!=null && current.arrived_at_ms()!=null) location=current.room_id();
        return new Journey("ACTIVE",location,plan,current,tasks,current==null?null:queue(patient,current.room_id()));
    }
    public synchronized Journey start(String patient,String location) {
        requireTaskWriteEnabled(patient);
        if(location==null||location.isBlank()) throw new IllegalArgumentException("缺少起点");
        var old=read(patient);
        if(!"EMPTY".equals(old.status())) return old;
        if(old.tasks().stream().noneMatch(t->"PENDING".equals(t.get("status")))) throw new IllegalStateException("没有待检查任务");
        // Failed initial optimization creates no invented session state: retry with the chosen origin.
        scheduling.optimize(patient,new OptimizeRequest(location,null,List.of()));
        return read(patient);
    }
    public synchronized Journey replan(String patient) {
        requireTaskWriteEnabled(patient); var current=read(patient);
        if(!"REPLAN_REQUIRED".equals(current.status())) return current;
        // The old ACTIVE revision with completed items is the durable retry marker.
        scheduling.optimize(patient,new OptimizeRequest(current.current_location(),null,List.of()));
        return read(patient);
    }
    /** Runs after internal task sync commits; retries are safe because an up-to-date route is left unchanged. */
    public synchronized Journey advanceAfterTaskSync(String patient) {
        var current=read(patient);
        if("COMPLETED".equals(current.status())) {
            jdbc.update("UPDATE ai_triage_exam_plans SET status='COMPLETED' WHERE patient_id=? AND status='ACTIVE'",patient);
            return current;
        }
        if(!"REPLAN_REQUIRED".equals(current.status())) return current;
        try {
            scheduling.optimize(patient,new OptimizeRequest(current.current_location(),null,List.of()));
        } catch(IllegalArgumentException | IllegalStateException ignored) {
            // The completed task remains durable and Journey stays REPLAN_REQUIRED for a later retry.
        }
        return read(patient);
    }
    private PlanDtos.PlanItem requireCurrent(String patient,Step step) {
        if(step==null||step.task_id()==null||step.plan_id()==null) throw new IllegalArgumentException("缺少当前任务");
        var journey=read(patient);
        if(!"ACTIVE".equals(journey.status())||journey.current_task()==null||journey.plan()==null||!journey.plan().plan_id().equals(step.plan_id())||journey.plan().revision()!=step.revision()||!journey.current_task().task_id().equals(step.task_id())) throw new IllegalStateException("当前任务或方案版本已变化，请刷新");
        return journey.current_task();
    }
    public synchronized Journey arrive(String patient,Step step) {
        requireTaskWriteEnabled(patient);
        tx.executeWithoutResult(s->{
            lock(patient); var item=requireCurrent(patient,step); long now=System.currentTimeMillis();
            scheduling.markArrived(patient,step.plan_id(),step.revision(),step.task_id());
            jdbc.update("INSERT INTO ai_triage_exam_queue_entries(queue_entry_id,task_id,location_id,status,priority,joined_at_ms) VALUES(?,?,?,'WAITING',0,?) ON DUPLICATE KEY UPDATE queue_entry_id=queue_entry_id", SchedulingRepository.queueEntryId(step.task_id()),step.task_id(),item.room_id(),now);
        });
        return read(patient);
    }
    private void lock(String patient) {
        jdbc.queryForList("SELECT task_id FROM ai_triage_exam_tasks WHERE patient_id=? ORDER BY task_id FOR UPDATE",patient);
        if(jdbc.queryForList("SELECT plan_id,revision FROM ai_triage_exam_plans WHERE patient_id=? ORDER BY plan_id,revision FOR UPDATE",patient).isEmpty()) throw new IllegalStateException("请先生成计划");
    }
    public synchronized Journey complete(String patient,Step step,String requestId) {
        // Request ID is tracing only. Idempotence is the persisted task's terminal state.
        if(requestId==null||!requestId.matches("[A-Za-z0-9_-]{1,128}")) throw new IllegalArgumentException("X-Request-ID 必须为1至128位字母数字下划线或连字符");
        if(step==null||step.task_id()==null||step.plan_id()==null) throw new IllegalArgumentException("缺少当前任务");
        tx.executeWithoutResult(s->{
            lock(patient);
            var history=jdbc.queryForList("SELECT t.status,t.source_system,i.arrived_at_ms FROM ai_triage_exam_plan_items i JOIN ai_triage_exam_plans p ON p.plan_id=i.plan_id AND p.revision=i.revision JOIN ai_triage_exam_tasks t ON t.task_id=i.task_id WHERE p.patient_id=? AND t.patient_id=? AND i.plan_id=? AND i.revision=? AND i.task_id=?",patient,patient,step.plan_id(),step.revision(),step.task_id());
            if(history.isEmpty()) throw new IllegalStateException("方案或任务不属于当前患者");
            var item=history.get(0);
            if(!ExamTaskSources.isDemo((String)item.get("source_system"))) throw new IllegalStateException("正式检查任务由检验科完成采样后结束，患者不能自行确认完成");
            if(!enabled||hasFormalBusiness(patient)) demo();
            if(item.get("arrived_at_ms")==null) throw new IllegalStateException("请先到达当前检查室");
            if("COMPLETED".equals(item.get("status"))) return;
            requireCurrent(patient,step);
            long now=System.currentTimeMillis();
            jdbc.update("UPDATE ai_triage_exam_tasks SET status='COMPLETED',completed_at_ms=?,synced_at_ms=? WHERE patient_id=? AND task_id=? AND status='PENDING'",now,now,patient,step.task_id());
            jdbc.update("UPDATE ai_triage_exam_queue_entries SET status='COMPLETED',service_started_at_ms=COALESCE(service_started_at_ms,?),service_ended_at_ms=? WHERE task_id=? AND status IN ('WAITING','IN_SERVICE')",now,now,step.task_id());
            int remaining=(int)visibleTasks(patient).stream().filter(t->"PENDING".equals(t.get("status"))).count();
            if(remaining==0) jdbc.update("UPDATE ai_triage_exam_plans SET status='COMPLETED' WHERE patient_id=? AND status='ACTIVE'",patient);
        });
        try { return replan(patient); } catch(IllegalStateException e) { return read(patient); }
    }
    public synchronized Map<String,Object> queue(String patient,String location) {
        var pending=visibleTasks(patient).stream().filter(t->"PENDING".equals(t.get("status"))).toList();
        boolean demoOnly=!pending.isEmpty()&&pending.stream()
                .allMatch(t->ExamTaskSources.isDemo((String)t.get("source_system")));
        var rows=jdbc.queryForList("SELECT q.queue_entry_id,q.status,t.patient_id FROM ai_triage_exam_queue_entries q JOIN ai_triage_exam_tasks t ON t.task_id=q.task_id WHERE q.location_id=? AND q.status IN ('WAITING','IN_SERVICE') AND t.status='PENDING' AND ((?=TRUE AND t.source_system IN ('demo','triage-demo')) OR (?=FALSE AND t.source_system NOT IN ('demo','triage-demo'))) ORDER BY CASE WHEN q.status='IN_SERVICE' THEN 0 ELSE 1 END,q.priority DESC,q.joined_at_ms,q.queue_entry_id",location,demoOnly,demoOnly);
        List<Map<String,Object>> entries=new ArrayList<>(); int waiting=0,serving=0,position=0; Integer mine=null;
        for(var r:rows) {
            boolean me=patient.equals(r.get("patient_id")); boolean waits="WAITING".equals(r.get("status"));
            if(waits) { waiting++; position++; if(me) mine=position; } else serving++;
            entries.add(Map.of("ticket",String.format("Q%03d",entries.size()+1),"status",r.get("status"),"is_me",me));
        }
        Map<String,Object> out=new LinkedHashMap<>(); out.put("location_id",location);out.put("waiting_count",waiting);out.put("in_service_count",serving);out.put("my_position",mine);out.put("entries",entries);out.put("updated_at_ms",System.currentTimeMillis());return out;
    }
}
