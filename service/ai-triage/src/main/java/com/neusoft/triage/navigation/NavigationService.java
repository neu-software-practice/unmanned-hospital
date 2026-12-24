package com.neusoft.triage.navigation;

import com.neusoft.triage.ApiException;
import java.util.ArrayDeque;
import java.util.Comparator;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.PriorityQueue;
import java.util.function.Function;
import java.util.regex.Pattern;
import java.util.stream.Collectors;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.PlatformTransactionManager;
import org.springframework.transaction.TransactionDefinition;
import org.springframework.transaction.support.TransactionTemplate;

@Service
class NavigationService {
    private static final Pattern LOCATION_ID = Pattern.compile("[!-~]{1,64}");
    private static final double ELEVATOR_ENTRY_SECONDS = 25;
    private static final String COST_COLUMNS = """
            SELECT from_location_id, to_location_id, distance_m, estimated_time_s, calculation_version, updated_at_ms
              FROM ai_triage_navigation_costs
            """;

    enum Objective { DISTANCE, TIME }

    record Position(double x, double y, double z) {}
    record Location(String locationId, String name, int floor, Position position, String positionType, String zoneCode,
                    String locationType, String nodeId, String department) {}
    record TravelCost(String fromLocationId, String toLocationId, double distanceM, double estimatedTimeS,
                      String calculationVersion) {}
    record CostMatrix(List<String> locationIds, Double[][] distanceM, Double[][] estimatedTimeS,
                      String calculationVersion, long updatedAtMs) {}
    record PathPoint(String nodeId, int floor, double x, double y, double z) {}
    record PathResult(String fromLocationId, String toLocationId, Objective objective, double distanceM,
                      double estimatedTimeS, List<PathPoint> path) {}

    private record CostRow(String from, String to, double distance, double seconds, String version, long updatedAtMs) {}
    private record CostSnapshot(List<String> ids, List<CostRow> rows) {}
    private record Edge(String from, String to, double distance, double seconds, boolean elevator) {}
    private record Graph(String start, String destination, List<PathPoint> nodes, List<Edge> edges) {}
    private record State(String nodeId, boolean ridingElevator) {}
    private record Route(State state, double distance, double seconds, Route previous) {}

    private final JdbcClient database;
    private final TransactionTemplate readSnapshot;

    NavigationService(JdbcClient database, PlatformTransactionManager transactions) {
        this.database = database;
        readSnapshot = new TransactionTemplate(transactions);
        readSnapshot.setReadOnly(true);
        readSnapshot.setIsolationLevel(TransactionDefinition.ISOLATION_REPEATABLE_READ);
    }

    List<Location> locations() {
        return database.sql("""
                SELECT l.location_id, l.name, n.floor, n.x, n.y, n.z, l.position_type, l.zone_code,
                       l.location_type, l.node_id, l.department
                  FROM ai_triage_navigation_locations l
                  JOIN ai_triage_navigation_nodes n ON n.node_id = l.node_id
                 ORDER BY l.location_id
                """).query(LocationRow.class).list().stream().map(LocationRow::location).toList();
    }

    private record LocationRow(String locationId, String name, int floor, double x, double y, double z,
                               String positionType, String zoneCode, String locationType, String nodeId,
                               String department) {
        Location location() {
            return new Location(locationId, name, floor, new Position(x, y, z), positionType, zoneCode,
                    locationType, nodeId, department);
        }
    }

    TravelCost travelCost(String from, String to) {
        validateLocations(from, to);
        CostRow cost = database.sql(COST_COLUMNS + " WHERE from_location_id = :from AND to_location_id = :to")
                .param("from", from).param("to", to).query(NavigationService::costRow)
                .optional().orElseThrow(NavigationService::unavailableRoute);
        return new TravelCost(cost.from(), cost.to(), cost.distance(), cost.seconds(), cost.version());
    }

    CostMatrix costMatrix() {
        CostSnapshot snapshot = Objects.requireNonNull(readSnapshot.execute(status -> new CostSnapshot(
                database.sql("SELECT location_id FROM ai_triage_navigation_locations ORDER BY location_id")
                        .query(String.class).list(),
                database.sql(COST_COLUMNS).query(NavigationService::costRow).list())));
        CostRow first = snapshot.rows().stream().findFirst()
                .orElseThrow(() -> new ApiException(50301, "导航成本暂未初始化"));
        Map<String, Integer> indexes = new HashMap<>();
        for (int i = 0; i < snapshot.ids().size(); i++) {
            indexes.put(snapshot.ids().get(i), i);
        }
        var distances = new Double[indexes.size()][indexes.size()];
        var times = new Double[indexes.size()][indexes.size()];
        long updatedAtMs = first.updatedAtMs();
        for (CostRow cost : snapshot.rows()) {
            if (!first.version().equals(cost.version())) {
                throw new ApiException(50301, "导航成本版本正在更新，请稍后再试");
            }
            int from = indexes.get(cost.from());
            int to = indexes.get(cost.to());
            distances[from][to] = cost.distance();
            times[from][to] = cost.seconds();
            updatedAtMs = Math.max(updatedAtMs, cost.updatedAtMs());
        }
        return new CostMatrix(snapshot.ids(), distances, times, first.version(), updatedAtMs);
    }

    PathResult path(String from, String to, Objective requestedObjective) {
        validateLocations(from, to);
        Objective objective = requestedObjective == null ? Objective.TIME : requestedObjective;
        Graph graph = Objects.requireNonNull(readSnapshot.execute(status -> loadGraph(from, to)));
        Route route = shortestRoute(graph, objective);
        Map<String, PathPoint> nodes = graph.nodes().stream()
                .collect(Collectors.toMap(PathPoint::nodeId, Function.identity()));
        var points = new ArrayDeque<PathPoint>();
        for (Route part = route; part != null; part = part.previous()) {
            points.addFirst(nodes.get(part.state().nodeId()));
        }
        return new PathResult(from, to, objective, route.distance(), route.seconds(), List.copyOf(points));
    }

    private Graph loadGraph(String from, String to) {
        var locations = database.sql("""
                SELECT location_id, node_id FROM ai_triage_navigation_locations
                 WHERE location_id IN (:from, :to)
                """).param("from", from).param("to", to)
                .query((row, index) -> Map.entry(row.getString(1), row.getString(2))).list().stream()
                .collect(Collectors.toMap(Map.Entry::getKey, Map.Entry::getValue));
        if (!locations.containsKey(from) || !locations.containsKey(to)) {
            throw unavailableRoute();
        }
        var nodes = database.sql("SELECT node_id, floor, x, y, z FROM ai_triage_navigation_nodes")
                .query(PathPoint.class).list();
        var edges = database.sql("""
                SELECT from_node_id, to_node_id, distance_m, base_time_s, edge_type
                  FROM ai_triage_navigation_edges WHERE enabled = TRUE ORDER BY edge_id
                """).query((row, index) -> new Edge(row.getString("from_node_id"), row.getString("to_node_id"),
                        row.getDouble("distance_m"), row.getDouble("base_time_s"),
                        "ELEVATOR".equals(row.getString("edge_type")))).list();
        return new Graph(locations.get(from), locations.get(to), nodes, edges);
    }

    private static Route shortestRoute(Graph graph, Objective objective) {
        Map<String, List<Edge>> outgoing = graph.edges().stream().collect(Collectors.groupingBy(Edge::from));
        Comparator<Route> costOrder = objective == Objective.DISTANCE
                ? Comparator.comparingDouble(Route::distance).thenComparingDouble(Route::seconds)
                : Comparator.comparingDouble(Route::seconds).thenComparingDouble(Route::distance);
        var frontier = new PriorityQueue<>(costOrder.thenComparing(route -> route.state().nodeId())
                .thenComparing(route -> route.state().ridingElevator()));
        var start = new Route(new State(graph.start(), false), 0, 0, null);
        var best = new HashMap<State, Route>();
        best.put(start.state(), start);
        frontier.add(start);
        while (!frontier.isEmpty()) {
            Route current = frontier.remove();
            if (best.get(current.state()) != current) {
                continue;
            }
            if (current.state().nodeId().equals(graph.destination())) {
                return current;
            }
            for (Edge edge : outgoing.getOrDefault(current.state().nodeId(), List.of())) {
                // Riding state avoids charging another wait while the patient stays in the elevator across floors.
                double wait = edge.elevator() && !current.state().ridingElevator() ? ELEVATOR_ENTRY_SECONDS : 0;
                var next = new Route(new State(edge.to(), edge.elevator()), current.distance() + edge.distance(),
                        current.seconds() + edge.seconds() + wait, current);
                Route prior = best.get(next.state());
                if (prior == null || costOrder.compare(next, prior) < 0) {
                    best.put(next.state(), next);
                    frontier.add(next);
                }
            }
        }
        throw unavailableRoute();
    }

    private static CostRow costRow(java.sql.ResultSet row, int index) throws java.sql.SQLException {
        return new CostRow(row.getString("from_location_id"), row.getString("to_location_id"),
                row.getDouble("distance_m"), row.getDouble("estimated_time_s"),
                row.getString("calculation_version"), row.getLong("updated_at_ms"));
    }

    private static void validateLocations(String from, String to) {
        if (from == null || to == null || !LOCATION_ID.matcher(from).matches() || !LOCATION_ID.matcher(to).matches()) {
            throw new ApiException(40001, "请选择有效的导航起点和终点");
        }
    }

    private static ApiException unavailableRoute() {
        return new ApiException(40401, "未找到场所或可通行路线");
    }
}
