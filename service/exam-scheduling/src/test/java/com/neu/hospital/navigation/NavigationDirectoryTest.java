package com.neu.hospital.navigation;

import org.junit.jupiter.api.Test;
import org.springframework.jdbc.core.JdbcTemplate;
import java.util.*;
import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;
import static org.mockito.ArgumentMatchers.*;

class NavigationDirectoryTest {
    private final JdbcTemplate jdbc=mock(JdbcTemplate.class);
    private final NavigationDirectory directory=new NavigationDirectory(jdbc);
    @Test void directoryWorksWithoutExaminationTasks() {
        when(jdbc.queryForList(contains("AS id"))).thenReturn(List.of(Map.of("id","new-room","name","服务台","floor",2,"x",1,"z",3)));
        when(jdbc.queryForList(anyString(),eq(String.class))).thenReturn(List.of("v1"));
        var result=directory.locations();
        assertEquals("服务台",result.locations().get(0).name());
        assertEquals(2,result.locations().get(0).floor());
        assertEquals("v1",result.navigation_cost_version());
    }
    @Test void rejectsMixedNavigationVersions() {
        when(jdbc.queryForList(anyString(),eq(String.class))).thenReturn(List.of("old","new"));
        assertThrows(IllegalStateException.class,directory::locations);
    }
    @Test void locationsEndpointRequiresTrustedGateway() {
        var controller=new NavigationController(mock(NavigationService.class),directory,"server-token");
        assertThrows(org.springframework.web.server.ResponseStatusException.class,()->controller.locations("P","forged",null));
        verifyNoInteractions(jdbc);
    }
}
