package com.neu.hospital.navigation;

import org.junit.jupiter.api.Test;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.beans.factory.config.YamlPropertiesFactoryBean;
import org.springframework.boot.context.properties.bind.Bindable;
import org.springframework.boot.context.properties.bind.Binder;
import org.springframework.boot.context.properties.source.MapConfigurationPropertySource;
import org.springframework.core.io.ClassPathResource;
import java.util.*;
import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;
import static org.mockito.ArgumentMatchers.*;

class NavigationDirectoryTest {
    private final JdbcTemplate jdbc=mock(JdbcTemplate.class);
    private final NavigationAliases aliases=new NavigationAliases();
    private final NavigationDirectory directory=new NavigationDirectory(jdbc,aliases);
    @Test void directoryWorksWithoutExaminationTasks() {
        when(jdbc.queryForList(contains("AS id"))).thenReturn(List.of(Map.of("id","new-room","name","服务台","floor",2,"x",1,"z",3)));
        when(jdbc.queryForList(anyString(),eq(String.class))).thenReturn(List.of("v1"));
        var result=directory.locations();
        assertEquals("服务台",result.locations().get(0).name());
        assertEquals(2,result.locations().get(0).floor());
        assertEquals("v1",result.navigation_cost_version());
        assertTrue(result.locations().get(0).aliases().isEmpty());
        assertTrue(result.locations().get(0).corrections().isEmpty());
    }
    @Test void aliasesAttachOnlyToReturnedLocationIds() {
        aliases.setAliases(Map.of("blood",List.of(" 抽血 ","验血","抽血",""),"unknown",List.of("不存在的地点")));
        aliases.setCorrections(Map.of("blood",List.of(" 裁许处 ","裁许处",""),"unknown",List.of("不存在的地点")));
        when(jdbc.queryForList(contains("AS id"))).thenReturn(List.of(Map.of("id","blood","name","采血处","floor",1,"x",1,"z",3)));
        when(jdbc.queryForList(anyString(),eq(String.class))).thenReturn(List.of("v1"));
        var result=directory.locations();
        assertEquals(1,result.locations().size());
        assertEquals(List.of("抽血","验血"),result.locations().get(0).aliases());
        assertEquals(List.of("裁许处"),result.locations().get(0).corrections());
    }
    @Test void rejectsMixedNavigationVersions() {
        when(jdbc.queryForList(anyString(),eq(String.class))).thenReturn(List.of("old","new"));
        assertThrows(IllegalStateException.class,directory::locations);
    }
    @Test void demoAliasesBindFromTheNavigationConfiguration() {
        var yaml=new YamlPropertiesFactoryBean();
        yaml.setResources(new ClassPathResource("application.yml"));
        var source=new MapConfigurationPropertySource(Objects.requireNonNull(yaml.getObject()));
        var configured=new Binder(source).bind("navigation-voice",Bindable.of(NavigationAliases.class)).get();
        assertTrue(configured.forLocation("ct").contains("CT室"));
        assertTrue(configured.forLocation("blood").contains("抽血"));
        assertTrue(configured.forLocation("demo-1-20").contains("厕所"));
        assertTrue(configured.forLocation("demo-3-12").contains("厕所"));
        assertTrue(configured.forLocation("unknown").isEmpty());
        assertEquals(List.of("裁许处"),configured.correctionsForLocation("blood"));
        assertTrue(configured.correctionsForLocation("unknown").isEmpty());
    }
    @Test void locationsEndpointRequiresTrustedGateway() {
        var controller=new NavigationController(mock(NavigationService.class),directory,"server-token");
        assertThrows(org.springframework.web.server.ResponseStatusException.class,()->controller.locations("P","forged",null));
        verifyNoInteractions(jdbc);
    }
}
