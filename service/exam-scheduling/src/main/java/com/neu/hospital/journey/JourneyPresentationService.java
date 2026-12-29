package com.neu.hospital.journey;

import com.fasterxml.jackson.core.type.TypeReference;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.neu.hospital.navigation.NavigationDirectory;
import com.neu.hospital.navigation.NavigationDirectory.Location;
import com.neu.hospital.scheduling.catalog.ExamItemCatalog;
import com.neu.hospital.scheduling.service.ExamTaskSources;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.stereotype.Service;
import java.util.*;

/** API display metadata belongs to the backend, not to a client-side ID dictionary. */
@Service
public class JourneyPresentationService {
    private final ExamJourneyService journeys;
    private final JdbcTemplate jdbc;
    private final ObjectMapper mapper;
    private final NavigationDirectory directory;
    private final ExamItemCatalog exams;
    public JourneyPresentationService(ExamJourneyService journeys, JdbcTemplate jdbc, ObjectMapper mapper, NavigationDirectory directory, ExamItemCatalog exams) {
        this.journeys=journeys; this.jdbc=jdbc; this.mapper=mapper; this.directory=directory; this.exams=exams;
    }
    public Map<String,Object> read(String patient) {
        var journey=journeys.read(patient);
        return present(patient, journey);
    }
    public Map<String,Object> read(String patient, String appointmentId) {
        var journey=journeys.readForAppointment(patient, appointmentId);
        return present(patient, journey);
    }
    private Map<String,Object> present(String patient, ExamJourneyService.Journey journey) {
        var directory=this.directory.locations();
        Map<String,Location> locations=new HashMap<>();
        directory.locations().forEach(l->locations.put(l.id(),l));
        var tasks=jdbc.queryForList("SELECT task_id,source_system,exam_item_id FROM ai_triage_exam_tasks WHERE patient_id=?",patient);
        Map<String,String> names=new HashMap<>();
        Map<String,String> sources=new HashMap<>();
        tasks.forEach(task->{
            String taskId=(String)task.get("task_id");
            names.put(taskId,exams.name((String)task.get("source_system"),(String)task.get("exam_item_id")));
            sources.put(taskId,(String)task.get("source_system"));
        });
        Map<String,Object> result=new LinkedHashMap<>();
        result.put("status",journey.status()); result.put("current_location",journey.current_location());
        result.put("can_restart",journeys.canRestart(patient));
        var current=locations.get(journey.current_location());
        result.put("current_location_name",current==null?null:current.name());
        result.put("locations",directory.locations());
        result.put("navigation_cost_version",directory.navigation_cost_version());
        result.put("plan",journey.plan());
        result.put("tasks",journey.tasks().stream().map(t->{
            var task=new LinkedHashMap<String,Object>(t);
            String taskId=(String)task.get("task_id");
            String source=sources.get(taskId);
            task.put("task_id",taskId);
            task.put("source_system",source);
            task.put("is_demo",ExamTaskSources.isDemo(source));
            task.put("is_formal",ExamTaskSources.isFormal(source));
            task.put("exam_name",names.getOrDefault(taskId,"未配置检查项目"));
            return task;
        }).toList());
        String currentTaskId=journey.current_task()==null?null:journey.current_task().task_id();
        String currentSource=currentTaskId==null?null:sources.get(currentTaskId);
        result.put("task_id",currentTaskId);
        result.put("source_system",currentSource);
        result.put("is_demo",ExamTaskSources.isDemo(currentSource));
        result.put("is_formal",ExamTaskSources.isFormal(currentSource));
        if(journey.current_task()==null) result.put("current_task",null);
        else {
            Map<String,Object> task=mapper.convertValue(journey.current_task(),new TypeReference<LinkedHashMap<String,Object>>() {});
            var room=locations.get(journey.current_task().room_id());
            task.put("task_id",journey.current_task().task_id());
            task.put("source_system",currentSource);
            task.put("is_demo",ExamTaskSources.isDemo(currentSource));
            task.put("is_formal",ExamTaskSources.isFormal(currentSource));
            task.put("exam_name",names.getOrDefault(journey.current_task().task_id(),"未配置检查项目"));
            task.put("room_name",room==null?"未配置检查室":room.name());
            task.put("floor",room==null?null:room.floor());
            result.put("current_task",task);
        }
        if(journey.queue()==null) result.put("queue",null);
        else {
            var queue=new LinkedHashMap<String,Object>(journey.queue());
            var room=locations.get((String)queue.get("location_id"));
            queue.put("location_name",room==null?"未配置检查室":room.name());
            result.put("queue",queue);
        }
        return result;
    }
}
