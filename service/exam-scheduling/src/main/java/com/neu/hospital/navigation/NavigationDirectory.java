package com.neu.hospital.navigation;

import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.stereotype.Service;
import java.util.*;

/** Public navigation locations; independent of examination tasks and journeys. */
@Service
public class NavigationDirectory {
    private final JdbcTemplate jdbc;
    private final NavigationAliases aliases;
    public NavigationDirectory(JdbcTemplate jdbc, NavigationAliases aliases) { this.jdbc=jdbc; this.aliases=aliases; }
    public record Location(String id, String name, int floor, double x, double z, List<String> aliases, List<String> corrections) {
        public Location(String id, String name, int floor, double x, double z) { this(id,name,floor,x,z,List.of(),List.of()); }
    }
    public record Directory(List<Location> locations, String navigation_cost_version) {}
    public Directory locations() {
        var locations=jdbc.queryForList("SELECT l.location_id AS id,l.name,n.floor,n.x,n.z FROM ai_triage_navigation_locations l JOIN ai_triage_navigation_nodes n ON n.node_id=l.node_id ORDER BY n.floor,l.name,l.location_id").stream()
                .map(r->new Location((String)r.get("id"),(String)r.get("name"),((Number)r.get("floor")).intValue(),((Number)r.get("x")).doubleValue(),((Number)r.get("z")).doubleValue(),aliases.forLocation((String)r.get("id")),aliases.correctionsForLocation((String)r.get("id")))).toList();
        var versions=jdbc.queryForList("SELECT DISTINCT calculation_version FROM ai_triage_navigation_costs",String.class);
        if(versions.size()>1) throw new IllegalStateException("导航成本包含混合版本，请发布完整快照");
        return new Directory(locations,versions.isEmpty()?null:versions.get(0));
    }
}
