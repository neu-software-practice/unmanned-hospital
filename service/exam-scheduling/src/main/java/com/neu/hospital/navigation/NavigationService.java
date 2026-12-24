package com.neu.hospital.navigation;

import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.stereotype.Service;
import org.springframework.transaction.PlatformTransactionManager;
import org.springframework.transaction.support.TransactionTemplate;
import java.util.*;

/** Routes against the four navigation tables defined in the handoff contract. */
@Service
public class NavigationService {
    public record Point(String id, int floor, double x, double z) {}
    public record Room(String id, String name, String node) {}
    public record Edge(String from, String to, String kind, double distance, double seconds, boolean enabled) {}
    record Snapshot(Map<String, Point> nodes, Map<String, Room> rooms, List<Edge> edges, String version) {}
    public record Step(String kind, int from, int to, String name, double distance, int endIndex) {}
    public record Route(List<Point> points, List<Step> steps, double walking, double distance_m,
                        double estimated_time_s, String navigation_cost_version) {}
    private record State(String node, boolean inElevator) {}
    private record Link(State previous, Edge edge) {}
    private record Visit(State state, double seconds) {}
    private final JdbcTemplate jdbc;
    private final TransactionTemplate read;

    public NavigationService(JdbcTemplate jdbc, PlatformTransactionManager transactions) {
        this.jdbc = jdbc;
        this.read = new TransactionTemplate(transactions);
        this.read.setReadOnly(true);
        this.read.setIsolationLevel(org.springframework.transaction.TransactionDefinition.ISOLATION_REPEATABLE_READ);
    }

    public Route path(String from, String to) { return path(from, to, null); }
    public Route path(String from, String to, String expectedVersion) {
        return path(from, to, expectedVersion, "auto");
    }
    public Route path(String from, String to, String expectedVersion, String travelMode) {
        validateMode(travelMode);
        Snapshot graph = read.execute(status -> load());
        if (expectedVersion != null && !expectedVersion.equals(graph.version()))
            throw new IllegalStateException("导航成本版本已变更，请重新生成检查计划");
        return solve(graph, from, to, travelMode);
    }

    private Snapshot load() {
        var versions = jdbc.queryForList("SELECT DISTINCT calculation_version FROM ai_triage_navigation_costs", String.class);
        if (versions.size() != 1) throw new IllegalStateException("导航成本为空或包含混合版本，请发布完整快照");
        Map<String, Point> nodes = new LinkedHashMap<>();
        jdbc.query("SELECT node_id,floor,x,z FROM ai_triage_navigation_nodes", rs -> {
            Point p = new Point(rs.getString(1), rs.getInt(2), rs.getDouble(3), rs.getDouble(4));
            nodes.put(p.id(), p);
        });
        Map<String, Room> rooms = new LinkedHashMap<>();
        jdbc.query("SELECT location_id,name,node_id FROM ai_triage_navigation_locations", rs -> {
            Room room = new Room(rs.getString(1), rs.getString(2), rs.getString(3));
            rooms.put(room.id(), room);
        });
        List<Edge> edges = jdbc.query("SELECT from_node_id,to_node_id,edge_type,distance_m,base_time_s,enabled FROM ai_triage_navigation_edges ORDER BY edge_id",
                (rs,n) -> new Edge(rs.getString(1), rs.getString(2), rs.getString(3), rs.getDouble(4), rs.getDouble(5), rs.getBoolean(6)));
        return new Snapshot(nodes, rooms, edges, versions.get(0));
    }

    static Route solve(Snapshot graph, String from, String to) {
        return solve(graph, from, to, "auto");
    }
    private static void validateMode(String travelMode) {
        if (!Set.of("auto", "elevator", "stairs").contains(travelMode))
            throw new IllegalArgumentException("travel_mode 仅支持 auto/elevator/stairs");
    }
    static Route solve(Snapshot graph, String from, String to, String travelMode) {
        validateMode(travelMode);
        Room origin = graph.rooms().get(from), target = graph.rooms().get(to);
        if (origin == null || target == null) throw new IllegalArgumentException("未知导航场所");
        Map<String, List<Edge>> adjacency = new HashMap<>();
        graph.edges().stream().filter(Edge::enabled)
                .filter(edge -> !(travelMode.equals("elevator") && edge.kind().equals("STAIRS")))
                .filter(edge -> !(travelMode.equals("stairs") && edge.kind().equals("ELEVATOR")))
                .forEach(edge -> adjacency.computeIfAbsent(edge.from(), key -> new ArrayList<>()).add(edge));
        State start = new State(origin.node(), false), finish = null;
        Map<State, Double> costs = new HashMap<>();
        Map<State, Link> previous = new HashMap<>();
        PriorityQueue<Visit> pending = new PriorityQueue<>(Comparator.comparingDouble(Visit::seconds));
        costs.put(start, 0.0); pending.add(new Visit(start, 0));
        while (!pending.isEmpty()) {
            Visit visit = pending.remove();
            if (visit.seconds() > costs.getOrDefault(visit.state(), Double.POSITIVE_INFINITY)) continue;
            if (visit.state().node().equals(target.node())) { finish = visit.state(); break; }
            for (Edge edge : adjacency.getOrDefault(visit.state().node(), List.of())) {
                boolean elevator = edge.kind().equals("ELEVATOR");
                State next = new State(edge.to(), elevator);
                double time = visit.seconds() + edge.seconds() + (elevator && !visit.state().inElevator() ? 25 : 0);
                if (time < costs.getOrDefault(next, Double.POSITIVE_INFINITY)) {
                    costs.put(next, time); previous.put(next, new Link(visit.state(), edge)); pending.add(new Visit(next, time));
                }
            }
        }
        if (finish == null) throw new IllegalStateException("当前场所之间没有可行路径");
        LinkedList<Edge> selected = new LinkedList<>();
        for (State cursor = finish; !cursor.equals(start);) {
            Link link = previous.get(cursor); selected.addFirst(link.edge()); cursor = link.previous();
        }
        List<Point> points = new ArrayList<>(); List<Step> steps = new ArrayList<>();
        points.add(graph.nodes().get(origin.node()));
        double walking = 0, distance = 0;
        for (Edge edge : selected) {
            Point a = graph.nodes().get(edge.from()), b = graph.nodes().get(edge.to());
            String kind = switch (edge.kind()) { case "ELEVATOR" -> "elevator"; case "STAIRS" -> "stairs"; default -> "walk"; };
            Step last = steps.isEmpty() ? null : steps.get(steps.size()-1);
            if (last != null && last.kind().equals(kind)) {
                steps.set(steps.size()-1, new Step(kind,last.from(),b.floor(),target.name(),last.distance()+edge.distance(),points.size()));
            } else steps.add(new Step(kind,a.floor(),b.floor(),target.name(),edge.distance(),points.size()));
            if (kind.equals("walk")) walking += edge.distance();
            distance += edge.distance(); points.add(b);
        }
        return new Route(points,steps,walking,distance,costs.get(finish),graph.version());
    }
}
