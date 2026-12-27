package com.neu.hospital.journey;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.neu.hospital.navigation.NavigationDirectory;
import com.neu.hospital.scheduling.api.PlanDtos;
import com.neu.hospital.scheduling.catalog.ExamItemCatalog;
import org.junit.jupiter.api.Test;
import org.springframework.jdbc.core.JdbcTemplate;
import java.util.*;
import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;
import static org.mockito.ArgumentMatchers.*;

class JourneyPresentationServiceTest {
    private final ExamJourneyService journeys=mock(ExamJourneyService.class);
    private final JdbcTemplate jdbc=mock(JdbcTemplate.class);
    private final NavigationDirectory directory=mock(NavigationDirectory.class);
    private final ExamItemCatalog exams=new ExamItemCatalog();
    private final JourneyPresentationService service=new JourneyPresentationService(journeys,jdbc,new ObjectMapper(),directory,exams);
    private void directory(String name) {
        when(directory.locations()).thenReturn(new NavigationDirectory.Directory(List.of(new NavigationDirectory.Location("new-room",name,7,12.5,20)),"version-7"));
    }
    @Test void roomRenameDoesNotRenameExaminationAndSourceScopesNames() {
        directory("新检查中心");
        exams.setItems(List.of(new ExamItemCatalog.Item("source-a","UNSEEN_ITEM","血液检验"),new ExamItemCatalog.Item("source-b","UNSEEN_ITEM","其他项目"),new ExamItemCatalog.Item("triage-demo","CT_DEMO","CT检查（演示）")));
        when(jdbc.queryForList(anyString(),eq("PATIENT"))).thenReturn(List.of(Map.of("task_id","T","source_system","source-a","exam_item_id","UNSEEN_ITEM")));
        var item=new PlanDtos.PlanItem(1,"T","UNSEEN_ITEM","new-room",0,3,6,null,null,null);
        var plan=new PlanDtos.Plan("P",1,"PATIENT","new-room","version-7","ACTIVE",0,null,null,null,null,List.of(item));
        when(journeys.read("PATIENT")).thenReturn(new ExamJourneyService.Journey("ACTIVE","new-room",plan,item,List.of(Map.of("task_id","T","exam_item_id","UNSEEN_ITEM","status","PENDING")),Map.of("location_id","new-room","waiting_count",30)));
        var view=service.read("PATIENT");
        var current=(Map<?,?>)view.get("current_task");
        assertEquals("新检查中心",current.get("room_name"));
        assertEquals("血液检验",current.get("exam_name"));
        assertEquals(7,current.get("floor"));
        assertEquals("新检查中心",view.get("current_location_name"));
        assertEquals("新检查中心",((Map<?,?>)view.get("queue")).get("location_name"));
        assertEquals("血液检验",((Map<?,?>)((List<?>)view.get("tasks")).get(0)).get("exam_name"));
        assertEquals("T",view.get("task_id"));
        assertEquals("source-a",view.get("source_system"));
        assertTrue((Boolean)view.get("is_formal"));
        assertEquals("T",current.get("task_id"));
        assertEquals("source-a",current.get("source_system"));
        assertEquals("T",((Map<?,?>)((List<?>)view.get("tasks")).get(0)).get("task_id"));
        directory("调整后的检查室名称");
        current=(Map<?,?>)service.read("PATIENT").get("current_task");
        assertEquals("调整后的检查室名称",current.get("room_name"));
        assertEquals("血液检验",current.get("exam_name"));
        assertEquals("其他项目",exams.name("source-b","UNSEEN_ITEM"));
        assertEquals("CT检查（演示）",exams.name("triage-demo","CT_DEMO"));
        assertEquals("未配置检查项目",exams.name("unknown","UNSEEN_ITEM"));
    }
    @Test void emptyJourneyStillProvidesLocationPickerAndExplicitUnconfiguredName() {
        directory("可选择起点");
        when(journeys.read("P")).thenReturn(new ExamJourneyService.Journey("EMPTY",null,null,null,List.of(Map.of("task_id","unmapped","exam_item_id","unknown","status","PENDING")),null));
        when(jdbc.queryForList(anyString(),eq("P"))).thenReturn(List.of(Map.of("task_id","unmapped","source_system","unknown","exam_item_id","unknown")));
        var view=service.read("P");
        assertNull(view.get("current_task"));
        assertNull(view.get("task_id"));
        assertEquals(1,((List<?>)view.get("locations")).size());
        assertEquals("未配置检查项目",((Map<?,?>)((List<?>)view.get("tasks")).get(0)).get("exam_name"));
    }
}
