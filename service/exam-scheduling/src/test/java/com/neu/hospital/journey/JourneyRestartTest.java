package com.neu.hospital.journey;

import com.neu.hospital.scheduling.service.ExamSchedulingService;
import org.junit.jupiter.api.Test;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.transaction.PlatformTransactionManager;
import org.springframework.transaction.support.SimpleTransactionStatus;
import java.util.List;
import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;
import static org.mockito.ArgumentMatchers.*;

class JourneyRestartTest {
    private final JdbcTemplate jdbc=mock(JdbcTemplate.class);
    private final ExamSchedulingService scheduler=mock(ExamSchedulingService.class);
    private final PlatformTransactionManager manager=mock(PlatformTransactionManager.class);
    private ExamJourneyService service(boolean enabled) {
        when(manager.getTransaction(any())).thenReturn(new SimpleTransactionStatus());
        return spy(new ExamJourneyService(jdbc,scheduler,manager,enabled));
    }
    @Test void disabledEnvironmentCannotRestart() {
        var service=service(false);
        assertFalse(service.canRestart("P"));
        assertThrows(org.springframework.web.server.ResponseStatusException.class,()->service.restart("P"));
        verifyNoInteractions(jdbc,scheduler);
    }
    @Test void mixedBusinessTasksCannotRestart() {
        var service=service(true);
        when(jdbc.queryForList(contains("SELECT source_system"),eq(String.class),eq("P"))).thenReturn(List.of("demo","clinic"));
        assertFalse(service.canRestart("P"));
        assertThrows(IllegalStateException.class,()->service.restart("P"));
        verify(jdbc,never()).update(anyString(),any(Object[].class));
        verify(manager).rollback(any());
    }
    @Test void eligibleTasksResetWithoutReoptimizingOrDeletingHistory() {
        var service=service(true);
        when(jdbc.queryForList(contains("SELECT source_system"),eq(String.class),eq("P"))).thenReturn(List.of("demo","demo"));
        var empty=new ExamJourneyService.Journey("EMPTY",null,null,null,List.of(),null);
        doReturn(empty).when(service).read("P");
        assertSame(empty,service.restart("P"));
        verify(jdbc).update(contains("status='SUPERSEDED'"),eq("P"));
        verify(jdbc).update(contains("status='PENDING',completed_at_ms=NULL"),anyLong(),eq("P"));
        verify(jdbc).update(contains("DELETE q FROM"),eq("P"));
        verifyNoInteractions(scheduler);
        verify(manager).commit(any());
    }
}
