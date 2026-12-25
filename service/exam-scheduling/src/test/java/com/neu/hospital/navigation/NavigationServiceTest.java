package com.neu.hospital.navigation;

import org.junit.jupiter.api.Test;
import java.util.*;
import static org.junit.jupiter.api.Assertions.*;

class NavigationServiceTest {
    private NavigationService.Snapshot graph(List<NavigationService.Edge> edges) {
        Map<String,NavigationService.Point> nodes=new LinkedHashMap<>();
        nodes.put("door-a",new NavigationService.Point("door-a",1,0,0));
        nodes.put("lift-2",new NavigationService.Point("lift-2",2,0,1));
        nodes.put("door-b",new NavigationService.Point("door-b",3,0,2));
        return new NavigationService.Snapshot(nodes,Map.of(
                "clinic",new NavigationService.Room("clinic","诊室","door-a"),
                "exam",new NavigationService.Room("exam","检查室","door-b")),edges,"handoff-v1");
    }
    private NavigationService.Edge edge(String from,String to,String type,double distance,double seconds,boolean enabled) {
        return new NavigationService.Edge(from,to,type,distance,seconds,enabled);
    }
    @Test void continuousElevatorAddsOneEntryPenaltyAndPreservesFloors() {
        var route=NavigationService.solve(graph(List.of(
                edge("door-a","lift-2","ELEVATOR",6,4,true),
                edge("lift-2","door-b","ELEVATOR",5,3.333333,true))),"clinic","exam");
        assertEquals(32.333333,route.estimated_time_s(),1e-6);
        assertEquals(11,route.distance_m());
        assertEquals(List.of(1,2,3),route.points().stream().map(NavigationService.Point::floor).toList());
        assertEquals("elevator",route.steps().get(0).kind());
        assertEquals("door-b",route.points().get(2).id());
    }
    @Test void choosesFastestEnabledRouteAndReportsThatRoutesDistance() {
        var route=NavigationService.solve(graph(List.of(
                edge("door-a","door-b","WALK",1,0.1,false),
                edge("door-a","door-b","STAIRS",2,40,true),
                edge("door-a","lift-2","WALK",10,8,true),
                edge("lift-2","door-b","WALK",10,8,true))),"clinic","exam");
        assertEquals(16,route.estimated_time_s());
        assertEquals(20,route.distance_m());
        assertEquals(20,route.walking());
    }
    @Test void disabledOnlyRouteIsUnreachable() {
        assertThrows(IllegalStateException.class,()->NavigationService.solve(graph(List.of(
                edge("door-a","door-b","WALK",1,1,false))),"clinic","exam"));
    }
    @Test void locationsResolveThroughNodeIdsAndUnknownLocationFails() {
        var graph=graph(List.of());
        assertThrows(IllegalArgumentException.class,()->NavigationService.solve(graph,"missing","exam"));
        var same=NavigationService.solve(graph,"clinic","clinic");
        assertEquals("door-a",same.points().get(0).id());
        assertEquals(0,same.distance_m());
        assertEquals(0,same.estimated_time_s());
    }
    @Test void leavingAndReenteringElevatorAddsSecondPenalty() {
        var snapshot=graph(List.of(
                edge("door-a","lift-2","ELEVATOR",6,4,true),
                edge("lift-2","mid","WALK",1,1,true),
                edge("mid","door-b","ELEVATOR",5,3,true)));
        var nodes=new LinkedHashMap<>(snapshot.nodes());
        nodes.put("mid",new NavigationService.Point("mid",2,1,1));
        var route=NavigationService.solve(new NavigationService.Snapshot(nodes,snapshot.rooms(),snapshot.edges(),snapshot.version()),"clinic","exam");
        assertEquals(58,route.estimated_time_s());
    }
    @Test void explicitTravelModeFiltersOtherCrossFloorTransport() {
        var snapshot=graph(List.of(
                edge("door-a","door-b","STAIRS",12,20,true),
                edge("door-a","lift-2","WALK",1,1,true),
                edge("lift-2","door-b","ELEVATOR",6,4,true)));
        assertEquals("stairs",NavigationService.solve(snapshot,"clinic","exam").steps().get(0).kind());
        var elevator=NavigationService.solve(snapshot,"clinic","exam","elevator");
        assertEquals(List.of("walk","elevator"),elevator.steps().stream().map(NavigationService.Step::kind).toList());
        assertEquals(30,elevator.estimated_time_s());
        assertEquals("stairs",NavigationService.solve(snapshot,"clinic","exam","stairs").steps().get(0).kind());
        assertThrows(IllegalArgumentException.class,()->NavigationService.solve(snapshot,"clinic","exam","invalid"));
        assertThrows(IllegalStateException.class,()->NavigationService.solve(graph(List.of(edge("door-a","door-b","STAIRS",12,20,true))),"clinic","exam","elevator"));
    }
}
