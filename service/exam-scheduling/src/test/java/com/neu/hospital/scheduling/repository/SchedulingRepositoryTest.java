package com.neu.hospital.scheduling.repository;

import org.junit.jupiter.api.Test;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.jdbc.core.RowMapper;
import java.sql.ResultSet;
import java.util.List;
import java.util.Collections;
import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.*;
import static org.mockito.Mockito.*;

class SchedulingRepositoryTest {
    @Test void arrivalBindsPatientOwnershipAndWritesTheTimestamp() {
        JdbcTemplate jdbc=mock(JdbcTemplate.class);
        when(jdbc.query(anyString(),any(RowMapper.class),eq("PLAN"),eq(1),eq("TASK"),eq("P10001")))
                .thenReturn(Collections.singletonList(null));
        Long arrived=new SchedulingRepository(jdbc).markArrived("PLAN",1,"P10001","TASK",1790000000000L);
        assertEquals(1790000000000L,arrived);
        verify(jdbc).update(contains("arrived_at_ms=?"),eq(1790000000000L),eq("PLAN"),eq(1),eq("TASK"));
    }

    @Test void arrivalRetryKeepsTheOriginalTimestamp() {
        JdbcTemplate jdbc=mock(JdbcTemplate.class);
        when(jdbc.query(anyString(),any(RowMapper.class),eq("PLAN"),eq(1),eq("TASK"),eq("P10001")))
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
}
