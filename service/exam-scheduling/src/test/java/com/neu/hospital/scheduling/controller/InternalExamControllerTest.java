package com.neu.hospital.scheduling.controller;

import com.neu.hospital.journey.ExamJourneyService;
import com.neu.hospital.scheduling.api.TaskSyncRequest;
import com.neu.hospital.scheduling.repository.SchedulingRepository;
import org.junit.jupiter.api.Test;
import org.springframework.jdbc.core.JdbcTemplate;
import java.util.ArrayList;
import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

class InternalExamControllerTest {
    private final RecordingRepository repo=new RecordingRepository();
    private final RecordingJourney journeys=new RecordingJourney();
    private final JdbcTemplate jdbc=new JdbcTemplate();
    private final InternalExamController controller=new InternalExamController(repo,jdbc,journeys,"secret");

    @Test void taskSyncCommitsThenAdvancesEachPatientOnlyOnce() {
        var pending=task("EXAM_1","P","PENDING");
        var completed=task("EXAM_2","P","COMPLETED");
        var response=controller.syncTasks("secret","request-1",
                new TaskSyncRequest("outpatient",List.of(pending,completed)));

        assertEquals(0,response.code());
        assertEquals(List.of(pending,completed),repo.synced);
        assertEquals(List.of("P"),journeys.advanced);
    }

    @Test void invalidTaskStatusDoesNotPartiallySyncTheBatch() {
        var invalid=task("EXAM_1","P","PUBLISHED");
        assertThrows(IllegalArgumentException.class,()->controller.syncTasks("secret","request-2",
                new TaskSyncRequest("outpatient",List.of(invalid))));
        assertEquals(List.of(),repo.synced);
        assertEquals(List.of(),journeys.advanced);
    }

    private static TaskSyncRequest.Task task(String id,String patient,String status) {
        return new TaskSyncRequest.Task(id,patient,patient,"ENC_1",id,"APPT_1","CBC",status,100L,
                "COMPLETED".equals(status)?200L:null);
    }

    private static final class RecordingRepository extends SchedulingRepository {
        private final List<TaskSyncRequest.Task> synced=new ArrayList<>();
        private RecordingRepository(){super(new JdbcTemplate());}

        @Override public void syncTask(String sourceSystem,TaskSyncRequest.Task task,long syncedAt) {
            synced.add(task);
        }
    }

    private static final class RecordingJourney extends ExamJourneyService {
        private final List<String> advanced=new ArrayList<>();
        private RecordingJourney(){super(new JdbcTemplate(),null,null,false);}

        @Override public ExamJourneyService.Journey advanceAfterTaskSync(String patient) {
            advanced.add(patient);
            return null;
        }
    }
}
