package com.neu.hospital.scheduling.repository;

import org.junit.jupiter.api.Test;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.jdbc.core.RowMapper;
import java.sql.ResultSet;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.Collections;
import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.*;
import static org.mockito.Mockito.*;

class SchedulingRepositoryTest {
    @Test void arrivalBindsPatientOwnershipAndWritesTheTimestamp() {
        JdbcTemplate jdbc=mock(JdbcTemplate.class);
        when(jdbc.query(anyString(),any(RowMapper.class),eq("PLAN"),eq(1),eq("TASK"),eq("P10001"),eq(false)))
                .thenReturn(Collections.singletonList(null));
        Long arrived=new SchedulingRepository(jdbc).markArrived("PLAN",1,"P10001","TASK",1790000000000L);
        assertEquals(1790000000000L,arrived);
        verify(jdbc).update(contains("arrived_at_ms=?"),eq(1790000000000L),eq("PLAN"),eq(1),eq("TASK"));
    }

    @Test void arrivalRetryKeepsTheOriginalTimestamp() {
        JdbcTemplate jdbc=mock(JdbcTemplate.class);
        when(jdbc.query(anyString(),any(RowMapper.class),eq("PLAN"),eq(1),eq("TASK"),eq("P10001"),eq(false)))
                .thenReturn(List.of(1790000000000L));
        Long arrived=new SchedulingRepository(jdbc).markArrived("PLAN",1,"P10001","TASK",1790000100000L);
        assertEquals(1790000000000L,arrived);
        verify(jdbc,never()).update(anyString(),any(Object[].class));
    }

    @Test void unsignedServiceSecondsAreReadWithoutCastingDriverLongToInteger() throws Exception {
        JdbcTemplate jdbc=mock(JdbcTemplate.class);
        ResultSet row=mock(ResultSet.class);
        when(row.getString(1)).thenReturn("QUEUE_CT_1");
        when(row.getString(2)).thenReturn("WAITING");
        when(row.getObject(6)).thenReturn(600L); // MySQL INT UNSIGNED's getObject representation.
        when(row.getObject(6,Integer.class)).thenReturn(600);
        when(jdbc.query(anyString(),any(RowMapper.class),eq("ct"))).thenAnswer(call -> {
            RowMapper<SchedulingRepository.QueueRow> mapper=call.getArgument(1);
            return List.of(mapper.mapRow(row,0));
        });
        var queue=new SchedulingRepository(jdbc).queue("ct");
        assertEquals(600,queue.get(0).serviceSeconds());
        assertNull(queue.get(0).serviceStartedAtMs());
    }

    @Test void missingServiceMappingRemainsNullForSchedulingValidation() throws Exception {
        JdbcTemplate jdbc=mock(JdbcTemplate.class);
        ResultSet row=mock(ResultSet.class);
        when(row.getObject(5,Long.class)).thenReturn(1790000000000L);
        when(jdbc.query(anyString(),any(RowMapper.class),eq("ct"))).thenAnswer(call -> {
            RowMapper<SchedulingRepository.QueueRow> mapper=call.getArgument(1);
            return List.of(mapper.mapRow(row,0));
        });
        var queue=new SchedulingRepository(jdbc).queue("ct");
        assertEquals(1790000000000L,queue.get(0).serviceStartedAtMs());
        assertNull(queue.get(0).serviceSeconds());
    }

    @Test void taskSyncUpsertNeverRegressesTerminalState() {
        JdbcTemplate jdbc=mock(JdbcTemplate.class);
        var task=new com.neu.hospital.scheduling.api.TaskSyncRequest.Task(
                "EXAM_1","P_RAW","P_RAW","ENC_1","EXAM_1","APPT_1","CBC","COMPLETED",100L,200L);
        new SchedulingRepository(jdbc).syncTask("outpatient",task,300L);
        verify(jdbc).update(contains("completed_at_ms=CASE WHEN status IN ('COMPLETED','CANCELLED')"),
                eq("EXAM_1"),eq("P_RAW"),eq("outpatient"),eq("P_RAW"),eq("ENC_1"),eq("EXAM_1"),
                eq("APPT_1"),eq("CBC"),eq("COMPLETED"),eq(100L),eq(200L),eq(300L));
    }

    @Test void queueUpdateUsesJourneyIdentityAndTerminalMonotonicSql() {
        JdbcTemplate jdbc=mock(JdbcTemplate.class);
        when(jdbc.query(contains("SELECT status FROM ai_triage_exam_tasks"),any(RowMapper.class),eq("EXAM_1")))
                .thenReturn(List.of("PENDING"));
        String expected="JQ_"+java.util.UUID.nameUUIDFromBytes("EXAM_1".getBytes(StandardCharsets.UTF_8))
                .toString().replace("-","");
        new SchedulingRepository(jdbc).upsertQueue("client-supplied","EXAM_1","blood","WAITING",0,100L,null,null);
        assertEquals(expected,SchedulingRepository.queueEntryId("EXAM_1"));
        verify(jdbc).update(contains("WHEN status IN ('COMPLETED','CANCELLED') THEN status"),
                eq(expected),eq("EXAM_1"),eq("blood"),eq("WAITING"),eq(0),eq(100L),isNull(),isNull());
    }

    @Test void queueCompletionIsAcceptedAfterTaskAlreadyCompleted() {
        JdbcTemplate jdbc=mock(JdbcTemplate.class);
        when(jdbc.query(contains("SELECT status FROM ai_triage_exam_tasks"),any(RowMapper.class),eq("EXAM_1")))
                .thenReturn(List.of("COMPLETED"));
        new SchedulingRepository(jdbc).upsertQueue("ignored","EXAM_1","blood","COMPLETED",0,
                100L,150L,200L);
        verify(jdbc).update(contains("WHEN status IN ('COMPLETED','CANCELLED') THEN status"),
                eq(SchedulingRepository.queueEntryId("EXAM_1")),eq("EXAM_1"),eq("blood"),eq("COMPLETED"),
                eq(0),eq(100L),eq(150L),eq(200L));
    }

    @Test void completedTaskRejectsStaleActiveQueueUpdates() {
        JdbcTemplate jdbc=mock(JdbcTemplate.class);
        when(jdbc.query(contains("SELECT status FROM ai_triage_exam_tasks"),any(RowMapper.class),eq("EXAM_1")))
                .thenReturn(List.of("COMPLETED"));
        new SchedulingRepository(jdbc).upsertQueue("ignored","EXAM_1","blood","IN_SERVICE",0,
                100L,150L,null);
        verify(jdbc,never()).update(anyString(),any(Object[].class));
    }

    @Test void queueUpdateCannotRecreateAnEntryAfterTaskCancellation() {
        JdbcTemplate jdbc=mock(JdbcTemplate.class);
        when(jdbc.query(contains("SELECT status FROM ai_triage_exam_tasks"),any(RowMapper.class),eq("EXAM_1")))
                .thenReturn(List.of("CANCELLED"));
        var repository=new SchedulingRepository(jdbc);
        repository.upsertQueue("ignored","EXAM_1","blood","WAITING",0,100L,null,null);
        repository.upsertQueue("ignored","EXAM_1","blood","COMPLETED",0,100L,150L,200L);
        verify(jdbc,never()).update(anyString(),any(Object[].class));
    }

    @Test void cancellationUpdatesAllActiveQueuesWithTheTask() {
        JdbcTemplate jdbc=mock(JdbcTemplate.class);
        when(jdbc.query(contains("SELECT status FROM ai_triage_exam_tasks"),any(RowMapper.class),eq("EXAM_1")))
                .thenReturn(List.of("PENDING"));
        var task=new com.neu.hospital.scheduling.api.TaskSyncRequest.Task(
                "EXAM_1","P_RAW","P_RAW","ENC_1","EXAM_1","APPT_1","CBC","CANCELLED",100L,200L);
        new SchedulingRepository(jdbc).syncTask("outpatient",task,300L);
        verify(jdbc).update(contains("completed_at_ms=CASE WHEN status IN ('COMPLETED','CANCELLED')"),
                eq("EXAM_1"),eq("P_RAW"),eq("outpatient"),eq("P_RAW"),eq("ENC_1"),eq("EXAM_1"),
                eq("APPT_1"),eq("CBC"),eq("CANCELLED"),eq(100L),isNull(),eq(300L));
        verify(jdbc).update(contains("WHERE task_id=? AND status IN ('WAITING','IN_SERVICE')"),eq(300L),eq("EXAM_1"));
    }
}
