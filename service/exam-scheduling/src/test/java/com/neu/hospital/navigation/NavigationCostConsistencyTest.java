package com.neu.hospital.navigation;

import org.junit.jupiter.api.Test;
import org.springframework.core.io.ClassPathResource;
import java.nio.charset.StandardCharsets;
import java.util.*;
import java.util.regex.Pattern;
import static org.junit.jupiter.api.Assertions.*;

/** Checks the exact cost fixture read by A against B's production path solver. */
class NavigationCostConsistencyTest {
    private List<String[]> rows(String sql,String table) {
        List<String[]> rows=new ArrayList<>();
        var blocks=Pattern.compile("INSERT INTO "+table+" \\([^;]+?\\) VALUES(.*?)AS incoming",Pattern.DOTALL).matcher(sql);
        while(blocks.find()) {
            var tuples=Pattern.compile("\\(([^()]+)\\)").matcher(blocks.group(1));
            while(tuples.find()) rows.add(Arrays.stream(tuples.group(1).split(", ")).map(v->v.trim().replaceAll("^'|'$", "")).toArray(String[]::new));
        }
        return rows;
    }
    @Test void allSeededAutoTimesMatchPathsAndBaseSpeeds() throws Exception {
        String sql=new ClassPathResource("db/handoff/navigation-demo-data.sql").getContentAsString(StandardCharsets.UTF_8);
        Map<String,NavigationService.Point> nodes=new HashMap<>();
        for(var r:rows(sql,"ai_triage_navigation_nodes")) nodes.put(r[0],new NavigationService.Point(r[0],Integer.parseInt(r[1]),Double.parseDouble(r[2]),Double.parseDouble(r[4])));
        Map<String,NavigationService.Room> rooms=new HashMap<>();
        for(var r:rows(sql,"ai_triage_navigation_locations")) rooms.put(r[0],new NavigationService.Room(r[0],r[1],r[6]));
        List<NavigationService.Edge> edges=new ArrayList<>();
        for(var r:rows(sql,"ai_triage_navigation_edges")) {
            double distance=Double.parseDouble(r[3]),time=Double.parseDouble(r[4]);
            double speed=switch(r[5]) {case "ELEVATOR"->1.5;case "STAIRS"->0.65;default->1.2;};
            assertEquals(distance/speed,time,1e-8,"base speed "+r[0]);
            edges.add(new NavigationService.Edge(r[1],r[2],r[5],distance,time,r[6].equals("1")));
        }
        var costs=rows(sql,"ai_triage_navigation_costs");
        assertEquals(77,rooms.size());assertEquals(354,nodes.size());assertEquals(710,edges.size());assertEquals(5929,costs.size());
        var graph=new NavigationService.Snapshot(nodes,rooms,edges,costs.get(0)[4]);
        for(var r:costs) {
            assertEquals(graph.version(),r[4]);
            var route=NavigationService.solve(graph,r[0],r[1]);
            assertEquals(Double.parseDouble(r[3]),route.estimated_time_s(),0.006,r[0]+" -> "+r[1]);
        }
    }
}
