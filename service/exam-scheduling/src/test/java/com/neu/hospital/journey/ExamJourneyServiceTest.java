package com.neu.hospital.journey;

import com.neu.hospital.scheduling.api.PlanDtos;
import com.neu.hospital.scheduling.service.ExamSchedulingService;
import org.junit.jupiter.api.Test;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.transaction.PlatformTransactionManager;
import org.springframework.transaction.support.SimpleTransactionStatus;
import java.util.*;
import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;
import static org.mockito.ArgumentMatchers.*;

class ExamJourneyServiceTest {
    private final JdbcTemplate jdbc=mock(JdbcTemplate.class);
    private final ExamSchedulingService scheduling=mock(ExamSchedulingService.class);
    private final PlatformTransactionManager manager=mock(PlatformTransactionManager.class);
    private ExamJourneyService service() {
        return service(true);
    }
    private ExamJourneyService service(boolean enabled) {
        when(manager.getTransaction(any())).thenReturn(new SimpleTransactionStatus());
        return spy(new ExamJourneyService(jdbc,scheduling,manager,enabled));
    }
    private PlanDtos.Plan stalePlan(Long arrived) {
        when(jdbc.queryForList(startsWith("SELECT task_id,exam_item_id,status,source_system"),eq("P")))
                .thenReturn(List.of(Map.of("task_id","TASK","exam_item_id","CT","status","PENDING","source_system","demo")));
        when(jdbc.queryForList(startsWith("SELECT plan_id,revision,status,start_location_id"),eq("P")))
                .thenReturn(List.of(Map.of("plan_id","PLAN","revision",1,"status","ACTIVE","start_location_id","lobby")));
        var item=new PlanDtos.PlanItem(1,"TASK","CT","ct",0,0,10,null,null,arrived);
        var plan=new PlanDtos.Plan("PLAN",1,"P","lobby","v1","ACTIVE",0,null,null,null,null,List.of(item));
        when(scheduling.getActivePlan("P","PLAN")).thenReturn(plan);
        when(jdbc.queryForList("SELECT DISTINCT calculation_version FROM ai_triage_navigation_costs",String.class)).thenReturn(List.of("v3"));
        return plan;
    }
    @Test void staleUnarrivedPlanRequiresExplicitReplanningWithTheCurrentSnapshot() {
        var plan=stalePlan(null);
        var service=service();
        assertEquals("REPLAN_REQUIRED",service.read("P").status());
        verify(scheduling,never()).optimize(anyString(),any());
        var updated=new PlanDtos.Plan("PLAN",2,"P","lobby","v3","ACTIVE",0,null,null,null,null,plan.exam_sequence());
        when(scheduling.optimize(eq("P"),any())).thenAnswer(call->{when(scheduling.getActivePlan("P","PLAN")).thenReturn(updated);return updated;});
        var journey=service.replan("P");
        assertEquals("ACTIVE",journey.status());
        assertEquals("v3",journey.plan().navigation_cost_version());
        assertEquals(2,journey.plan().revision());
    }
    @Test void mapPublicationPreservesAnExistingArrivalAndQueue() {
        stalePlan(100L);
        when(jdbc.queryForList(startsWith("SELECT q.queue_entry_id,q.status,t.patient_id"),eq("ct"),eq(true),eq(true)))
                .thenReturn(List.of(Map.of("queue_entry_id","Q","status","WAITING","patient_id","P")));
        var journey=service().read("P");
        assertEquals("ACTIVE",journey.status());
        assertEquals("ct",journey.current_location());
        assertEquals(100L,journey.current_task().arrived_at_ms());
        assertEquals(1,journey.queue().get("my_position"));
        assertEquals("v1",journey.plan().navigation_cost_version());
        verify(scheduling,never()).optimize(anyString(),any());
    }
    @Test void demoWritesAreDisabledByDefaultConfiguration() {
        var service=new ExamJourneyService(jdbc,scheduling,manager,false);
        assertThrows(org.springframework.web.server.ResponseStatusException.class,()->service.start("P","blood"));
        verify(jdbc).queryForList(contains("SELECT source_system"),eq(String.class),eq("P"));
        verifyNoInteractions(scheduling);
    }
    @Test void completionRequiresArrivalAndDoesNotReoptimize() {
        var service=service();
        when(jdbc.queryForList(contains("FOR UPDATE"),eq("P"))).thenReturn(List.of(Map.of("task_id","TASK","plan_id","PLAN","revision",1)));
        when(jdbc.queryForList(startsWith("SELECT t.status,t.source_system,i.arrived_at_ms"),eq("P"),eq("P"),eq("PLAN"),eq(1),eq("TASK"))).thenReturn(List.of(Map.of("status","PENDING","source_system","demo")));
        var item=new PlanDtos.PlanItem(1,"TASK","ITEM","blood",0,0,10,null,null,null);
        var plan=new PlanDtos.Plan("PLAN",1,"P","lobby","v1","ACTIVE",0,null,null,null,null,List.of(item));
        doReturn(new ExamJourneyService.Journey("ACTIVE","lobby",plan,item,List.of(),null)).when(service).read("P");
        assertThrows(IllegalStateException.class,()->service.complete("P",new ExamJourneyService.Step("PLAN",1,"TASK"),"request-1"));
        verifyNoInteractions(scheduling);
        verify(manager).rollback(any());
    }
    @Test void changedRevisionCannotAdvance() {
        var service=service();
        when(jdbc.queryForList(contains("FOR UPDATE"),eq("P"))).thenReturn(List.of(Map.of("task_id","TASK","plan_id","PLAN","revision",1)));
        doReturn(new ExamJourneyService.Journey("REPLAN_REQUIRED","blood",null,null,List.of(),null)).when(service).read("P");
        assertThrows(IllegalStateException.class,()->service.arrive("P",new ExamJourneyService.Step("OLD",1,"TASK")));
        verifyNoInteractions(scheduling);
    }
    @Test void completedJourneyDoesNotOptimizeZeroTasks() {
        var service=service();
        var done=new ExamJourneyService.Journey("COMPLETED","blood",null,null,List.of(),null);
        doReturn(done).when(service).read("P");
        assertSame(done,service.replan("P"));
        verifyNoInteractions(scheduling);
    }
    @Test void completionCommitsBeforeOptimization() {
        var service=service();
        when(jdbc.queryForList(contains("FOR UPDATE"),eq("P"))).thenReturn(List.of(Map.of("task_id","TASK","plan_id","PLAN","revision",1)));
        when(jdbc.queryForObject(contains("COUNT(*)"),eq(Integer.class),eq("P"))).thenReturn(1);
        when(jdbc.queryForList(startsWith("SELECT t.status,t.source_system,i.arrived_at_ms"),eq("P"),eq("P"),eq("PLAN"),eq(1),eq("TASK"))).thenReturn(List.of(Map.of("status","PENDING","source_system","demo","arrived_at_ms",1L)));
        var item=new PlanDtos.PlanItem(1,"TASK","ITEM","blood",0,0,10,null,null,1L);
        var plan=new PlanDtos.Plan("PLAN",1,"P","lobby","v1","ACTIVE",0,null,null,null,null,List.of(item));
        var active=new ExamJourneyService.Journey("ACTIVE","blood",plan,item,List.of(),null);
        var pending=new ExamJourneyService.Journey("REPLAN_REQUIRED","blood",null,null,List.of(),null);
        doReturn(active,pending,pending).when(service).read("P");
        service.complete("P",new ExamJourneyService.Step("PLAN",1,"TASK"),"request-1");
        var order=inOrder(manager,scheduling);
        order.verify(manager).getTransaction(any());
        order.verify(manager).commit(any());
        order.verify(scheduling).optimize(eq("P"),any());
    }
    @Test void completedHistoricalItemRetryDoesNotAdvanceNextTask() {
        var service=service();
        when(jdbc.queryForList(contains("FOR UPDATE"),eq("P"))).thenReturn(List.of(Map.of("task_id","TASK","plan_id","PLAN","revision",1)));
        when(jdbc.queryForList(startsWith("SELECT t.status,t.source_system,i.arrived_at_ms"),eq("P"),eq("P"),eq("PLAN"),eq(1),eq("TASK"))).thenReturn(List.of(Map.of("status","COMPLETED","source_system","demo","arrived_at_ms",1L)));
        doReturn(new ExamJourneyService.Journey("COMPLETED","blood",null,null,List.of(),null)).when(service).read("P");
        service.complete("P",new ExamJourneyService.Step("PLAN",1,"TASK"),"request-1");
        verify(jdbc,never()).update(contains("UPDATE ai_triage_exam_tasks"),any(),any(),any(),any());
        verifyNoInteractions(scheduling);
    }

    @Test void forgedHistoricalPlanCannotCompleteAnOwnedTask() {
        var service=service();
        when(jdbc.queryForList(contains("FOR UPDATE"),eq("P"))).thenReturn(List.of(Map.of("plan_id","PLAN","revision",1)));
        assertThrows(IllegalStateException.class,()->service.complete("P",new ExamJourneyService.Step("OTHER",1,"TASK"),"request-2"));
        verify(jdbc,never()).update(contains("UPDATE ai_triage_exam_tasks"),any(),any(),any(),any());
        verify(manager).rollback(any());
    }
    @Test void completedHistoricalItemStillRequiresArrival() {
        var service=service();
        when(jdbc.queryForList(contains("FOR UPDATE"),eq("P"))).thenReturn(List.of(Map.of("plan_id","PLAN","revision",1)));
        when(jdbc.queryForList(startsWith("SELECT t.status,t.source_system,i.arrived_at_ms"),eq("P"),eq("P"),eq("PLAN"),eq(1),eq("TASK"))).thenReturn(List.of(Map.of("status","COMPLETED","source_system","demo")));
        assertThrows(IllegalStateException.class,()->service.complete("P",new ExamJourneyService.Step("PLAN",1,"TASK"),"request-3"));
        verifyNoInteractions(scheduling);
    }
    @Test void formalTaskCannotBeCompletedByPatient() {
        var service=service(false);
        when(jdbc.queryForList(contains("FOR UPDATE"),eq("P"))).thenReturn(List.of(Map.of("task_id","TASK","plan_id","PLAN","revision",1)));
        when(jdbc.queryForList(startsWith("SELECT t.status,t.source_system,i.arrived_at_ms"),eq("P"),eq("P"),eq("PLAN"),eq(1),eq("TASK")))
                .thenReturn(List.of(Map.of("status","PENDING","source_system","outpatient","arrived_at_ms",1L)));
        assertThrows(IllegalStateException.class,()->service.complete("P",new ExamJourneyService.Step("PLAN",1,"TASK"),"request-4"));
        verify(jdbc,never()).update(contains("UPDATE ai_triage_exam_tasks"),any(),any(),any(),any());
        verify(manager).rollback(any());
    }
    @Test void formalReplanDoesNotDependOnDemoSwitch() {
        var service=service(false);
        when(jdbc.queryForList(contains("SELECT source_system"),eq(String.class),eq("P"))).thenReturn(List.of("outpatient"));
        var waiting=new ExamJourneyService.Journey("REPLAN_REQUIRED","blood",null,null,List.of(),null);
        var active=new ExamJourneyService.Journey("ACTIVE","blood",null,null,List.of(),null);
        doReturn(waiting,active).when(service).read("P");
        assertSame(active,service.replan("P"));
        verify(scheduling).optimize(eq("P"),argThat(request->"blood".equals(request.current_location())));
    }
    @Test void syncCompletionAutomaticallyBuildsTheRemainingRoute() {
        var service=service(false);
        var waiting=new ExamJourneyService.Journey("REPLAN_REQUIRED","blood",null,null,List.of(),null);
        var active=new ExamJourneyService.Journey("ACTIVE","blood",null,null,List.of(),null);
        doReturn(waiting,active).when(service).read("P");
        assertSame(active,service.advanceAfterTaskSync("P"));
        verify(scheduling).optimize(eq("P"),argThat(request->"blood".equals(request.current_location())));
    }
    @Test void syncRetryDoesNotReplanAnAlreadyCurrentRoute() {
        var service=service(false);
        var active=new ExamJourneyService.Journey("ACTIVE","blood",null,null,List.of(),null);
        doReturn(active).when(service).read("P");
        assertSame(active,service.advanceAfterTaskSync("P"));
        verifyNoInteractions(scheduling);
    }
    @Test void restartDerivesReplanRequiredFromCompletedTaskInActivePlan() {
        var service=new ExamJourneyService(jdbc,scheduling,manager,true);
        when(jdbc.queryForList(startsWith("SELECT task_id,exam_item_id,status"),eq("P"))).thenReturn(List.of(Map.of("task_id","DONE","status","COMPLETED"),Map.of("task_id","NEXT","status","PENDING")));
        when(jdbc.queryForList(startsWith("SELECT plan_id,revision,status,start_location_id"),eq("P"))).thenReturn(List.of(Map.of("plan_id","PLAN","revision",1,"status","ACTIVE","start_location_id","lobby")));
        when(jdbc.queryForList(startsWith("SELECT i.location_id"),eq("P"),eq("P"),eq("PLAN"),eq(1))).thenReturn(List.of(Map.of("location_id","blood")));
        var done=new PlanDtos.PlanItem(1,"DONE","ITEM","blood",0,0,10,null,null,1L);
        var next=new PlanDtos.PlanItem(2,"NEXT","ITEM2","ct",0,0,10,null,null,null);
        when(scheduling.getActivePlan("P","PLAN")).thenReturn(new PlanDtos.Plan("PLAN",1,"P","lobby","v1","ACTIVE",0,null,null,null,null,List.of(done,next)));
        var recovered=service.read("P");
        assertEquals("REPLAN_REQUIRED",recovered.status());
        assertEquals("blood",recovered.current_location());
        assertNull(recovered.current_task());
    }
    @Test void newlyAddedTaskMakesAnExistingPlanInsufficient() {
        var service=new ExamJourneyService(jdbc,scheduling,manager,true);
        when(jdbc.queryForList(startsWith("SELECT task_id,exam_item_id,status"),eq("P")))
                .thenReturn(List.of(Map.of("task_id","PLANNED","status","PENDING"),Map.of("task_id","NEW","status","PENDING")));
        when(jdbc.queryForList(startsWith("SELECT plan_id,revision,status,start_location_id"),eq("P")))
                .thenReturn(List.of(Map.of("plan_id","PLAN","revision",1,"status","ACTIVE","start_location_id","lobby")));
        when(jdbc.queryForList(startsWith("SELECT i.location_id"),eq("P"),eq("P"),eq("PLAN"),eq(1))).thenReturn(List.of());
        var planned=new PlanDtos.PlanItem(1,"PLANNED","CBC","blood",0,0,10,null,null,null);
        when(scheduling.getActivePlan("P","PLAN")).thenReturn(new PlanDtos.Plan("PLAN",1,"P","lobby","v1","ACTIVE",0,null,null,null,null,List.of(planned)));
        assertEquals("REPLAN_REQUIRED",service.read("P").status());
    }
    @Test void restartDerivesCompletedWithoutSessionOrLedger() {
        var service=new ExamJourneyService(jdbc,scheduling,manager,true);
        when(jdbc.queryForList(startsWith("SELECT task_id,exam_item_id,status"),eq("P"))).thenReturn(List.of(Map.of("task_id","DONE","status","COMPLETED")));
        when(jdbc.queryForList(startsWith("SELECT plan_id,revision,status,start_location_id"),eq("P"))).thenReturn(List.of(Map.of("plan_id","PLAN","revision",1,"status","COMPLETED","start_location_id","lobby")));
        when(jdbc.queryForList(startsWith("SELECT i.location_id"),eq("P"),eq("P"),eq("PLAN"),eq(1))).thenReturn(List.of(Map.of("location_id","ct")));
        var recovered=service.read("P");
        assertEquals("COMPLETED",recovered.status());
        assertEquals("ct",recovered.current_location());
        verifyNoInteractions(scheduling);
    }
}
