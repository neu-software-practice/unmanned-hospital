"""Write graph seeds and complete cost snapshots for verified model connections.

Consumes generate-navigation-connections.py output. Does not access a database.
"""
import argparse
import hashlib
import heapq
import json
import math
from pathlib import Path
from itertools import combinations

from shapely.geometry import LineString, box
from shapely.ops import unary_union

from importlib.util import spec_from_file_location, module_from_spec

spec = spec_from_file_location('connections', Path(__file__).with_name('generate-navigation-connections.py'))
source = module_from_spec(spec)
spec.loader.exec_module(source)


def shortest(nodes, edges, origin, timed):
    graph = {}
    for edge in edges:
        if edge[6] == '1':
            graph.setdefault(edge[1], []).append(edge)
    costs, pending = {(origin, False): 0}, [(0, origin, False)]
    while pending:
        cost, node, riding = heapq.heappop(pending)
        if cost != costs[(node, riding)]:
            continue
        for edge in graph.get(node, []):
            elevator = edge[5] == 'ELEVATOR'
            state = (edge[2], elevator)
            value = cost + float(edge[4] if timed else edge[3]) + (25 if timed and elevator and not riding else 0)
            if value < costs.get(state, math.inf):
                costs[state] = value
                heapq.heappush(pending, (value, *state))
    return {node: min(costs.get((node, False), math.inf), costs.get((node, True), math.inf)) for node in nodes}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--frontend-root', type=Path, required=True)
    parser.add_argument('--connections', type=Path, required=True)
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    base = args.frontend_root / 'src/features/indoor-navigation'
    resource = root / 'service/exam-scheduling/src/main/resources'
    seed = resource / 'db/handoff/navigation-demo-data.sql'
    sql = seed.read_text(encoding='utf-8')
    tables = {name: source.rows(sql, 'ai_triage_navigation_' + name) for name in ('nodes', 'locations', 'edges')}
    nodes = {r[0]: r for r in tables['nodes']}
    # Coincident doorway approach nodes describe the same traversable point.
    # Join each coordinate group so shared hall approaches are mutually reachable.
    groups = {}
    for node, row in nodes.items():
        groups.setdefault((row[1], float(row[2]), float(row[4])), []).append(node)
    existing = {(edge[1], edge[2]) for edge in tables['edges']}
    for group in groups.values():
        for first, second in zip(group, group[1:]):
            if (first, second) in existing:
                continue
            distance = math.hypot(float(nodes[first][2])-float(nodes[second][2]),
                                  float(nodes[first][4])-float(nodes[second][4]))
            if distance == 0:
                distance = 1e-9
            for a, b in ((first, second), (second, first)):
                tables['edges'].append([
                    hashlib.sha256(f'{a}|{b}'.encode()).hexdigest(), a, b,
                    str(distance), str(distance/1.2), 'WALK', '1'])
    locations = json.loads((resource / 'navigation/locations.json').read_text(encoding='utf-8'))
    ids = {p['id'] for p in locations}
    rooms = json.loads((base / 'mock/room-anchors.json').read_text(encoding='utf-8'))
    connections = json.loads(args.connections.read_text(encoding='utf-8'))
    for floor, paths in connections.items():
        for index, path in paths.items():
            identity = f'demo-{floor}-{int(index)+1:02}'
            if identity in ids:
                continue
            room = rooms[floor][int(index)]
            previous = path['entry']
            for count, (x, z) in enumerate(path['points']):
                node = f'@{"point" if path.get("positionType", "ifc_door_center") != "ifc_door_center" else "door"}:{identity}' if count == len(path['points'])-1 else f'@link:{identity}:{count}'
                nodes[node] = [node, floor, str(x), str({1: 0, 2: 6, 3: 11}[int(floor)]), str(z), 'CORRIDOR']
                distance = math.hypot(x-float(nodes[previous][2]), z-float(nodes[previous][4]))
                for a, b in ((previous, node), (node, previous)):
                    tables['edges'].append([hashlib.sha256(f'{a}|{b}'.encode()).hexdigest(), a, b, str(distance), str(distance/1.2), 'WALK', '1'])
                previous = node
            x, z = path['points'][-1]
            position_type = path.get('positionType', 'ifc_door_center')
            tables['locations'].append([identity, room['name'], 'NULL', room['zone'], 'SERVICE_POINT', position_type, previous])
            locations.append({'id': identity, 'name': room['name'], 'floor': int(floor),
                              'position': {'x': x, 'y': int(nodes[previous][3]), 'z': z},
                              'positionType': position_type, 'code': f'{floor}-{int(index)+1:02}',
                              'zone': room['zone'], 'aliases': [],
                              'projectTargetPosition': {'x': room['x'], 'y': int(nodes[previous][3]), 'z': room['z']}})
    # The long 1F public hall extends beyond the small 'lobby' label bounds.
    # Connect all visible graph approaches inside it, preserving walls, windows
    # and columns. Room entrances keep their existing doorway approach paths.
    geometry = json.loads((base / 'hospital-floors.json').read_text(encoding='utf-8'))['1']['full']
    obstacles = unary_union([source.polygon(p) for kind in ('walls', 'windows', 'columns')
                             for p in geometry[kind]]).buffer(.06)
    hall = box(2.4, 9, 17.8, 42.9)
    # Stair solids are visible in the renderer and block same-floor walking.
    # The central semicircular stair was missing from the visibility check.
    stair_solids = [(index, source.polygon(p)) for index, p in enumerate(geometry['stairs'])
                    if hall.intersects(source.polygon(p))]
    stair_obstacles = unary_union([shape for _, shape in stair_solids]).buffer(.25)
    obstacles = unary_union([obstacles, stair_obstacles])
    for index, shape in stair_solids:
        left, back, right, front = shape.buffer(.4).bounds
        for corner, (x, z) in enumerate(((left, back), (right, back), (right, front), (left, front))):
            node = f'@hall:stair:{index}:{corner}'
            nodes[node] = [node, '1', str(x), '0', str(z), 'CORRIDOR']
    # Keep disabled rows in the seed so importing it also fences off the old
    # shortcuts in databases that have already loaded the preceding snapshot.
    for edge in tables['edges']:
        a, b = nodes[edge[1]], nodes[edge[2]]
        if a[1] == b[1] == '1' and edge[5] == 'WALK':
            segment = LineString([(float(a[2]), float(a[4])), (float(b[2]), float(b[4]))])
            if stair_obstacles.intersects(segment):
                edge[6] = '0'
    approaches = {node: (float(row[2]), float(row[4])) for node, row in nodes.items()
                  if row[1] == '1' and hall.covers(source.Point(float(row[2]), float(row[4])))}
    existing = {(edge[1], edge[2]) for edge in tables['edges']}
    for first, second in combinations(approaches, 2):
        segment = LineString([approaches[first], approaches[second]])
        if segment.length == 0 or obstacles.intersects(segment):
            continue
        for a, b in ((first, second), (second, first)):
            if (a, b) not in existing:
                tables['edges'].append([hashlib.sha256(f'{a}|{b}'.encode()).hexdigest(), a, b,
                                        str(segment.length), str(segment.length/1.2), 'WALK', '1'])
                existing.add((a, b))
    tables['nodes'] = list(nodes.values())
    mapping = {r[0]: r[6] for r in tables['locations']}
    costs = []
    distance_matrix, time_matrix = [], []
    version = 'west-riverside-demo-v5-hall-obstacles'
    for place in locations:
        distance = shortest(nodes, tables['edges'], mapping[place['id']], False)
        time = shortest(nodes, tables['edges'], mapping[place['id']], True)
        ds = [round(distance[mapping[p['id']]], 2) for p in locations]
        ts = [round(time[mapping[p['id']]], 2) for p in locations]
        assert all(math.isfinite(v) for v in ds+ts), 'Disconnected navigation graph'
        distance_matrix.append(ds); time_matrix.append(ts)
        costs.extend([[place['id'], target['id'], str(d), str(t), version, '1798500000000'] for target, d, t in zip(locations, ds, ts)])
    tables['costs'] = costs
    definitions = {
        'nodes': ('node_id, floor, x, y, z, node_type', {1, 2, 3, 4}),
        'locations': ('location_id, name, department, zone_code, location_type, position_type, node_id', set()),
        'edges': ('edge_id, from_node_id, to_node_id, distance_m, base_time_s, edge_type, enabled', {3, 4, 6}),
        'costs': ('from_location_id, to_location_id, distance_m, estimated_time_s, calculation_version, updated_at_ms', {2, 3, 5}),
    }
    output = ['-- Demonstration seed only. Upserts matching demo IDs and enables demo edges.', 'SET NAMES utf8mb4;', 'START TRANSACTION;']
    for name, (columns, numeric) in definitions.items():
        fields = columns.split(', ')
        for offset in range(0, len(tables[name]), 250):
            batch = tables[name][offset:offset+250]
            def literal(value, index):
                return value if index in numeric or value == 'NULL' else "'"+value.replace("'", "''")+"'"
            output.append(f'\nINSERT INTO ai_triage_navigation_{name} ({columns}) VALUES\n' +
                          ',\n'.join('    ('+', '.join(literal(value, i) for i, value in enumerate(row))+')' for row in batch) +
                          '\nAS incoming ON DUPLICATE KEY UPDATE ' + ', '.join(f'{field} = incoming.{field}' for field in fields[(2 if name == 'costs' else 1):]) + ';')
    output.append('\nCOMMIT;\n')
    seed.write_text('\n'.join(output), encoding='utf-8')
    (root / 'service/ai-triage/src/main/resources/navigation-demo-data.sql').write_text('\n'.join(output), encoding='utf-8')
    (resource / 'navigation/locations.json').write_text(json.dumps(locations, ensure_ascii=False, indent=2)+'\n', encoding='utf-8')
    for name, values in [('distance', distance_matrix), ('time', time_matrix)]:
        path = resource / f'navigation/{name}_matrix.json'
        data = json.loads(path.read_text(encoding='utf-8'))
        data['locationIds'] = [p['id'] for p in locations]
        data['calculationVersion'] = version
        data['matrix'] = values
        remaining = [{'id': f'demo-{f}-{i+1:02}', 'name': r['name'], 'floor': int(f)}
                     for f, rs in rooms.items() for i, r in enumerate(rs) if f'demo-{f}-{i+1:02}' not in mapping]
        if 'mapOnlyLocations' in data:
            data['mapOnlyLocations']['count'] = len(remaining)
            data['mapOnlyLocations']['locations'] = remaining
        # Keep one matrix row per line, matching the existing handoff format.
        header = json.dumps({k: v for k, v in data.items() if k != 'matrix'}, ensure_ascii=False, indent=2)
        path.write_text(header[:-2]+',\n  "matrix": [\n    '+',\n    '.join(json.dumps(row) for row in values)+'\n  ]\n}\n', encoding='utf-8')
    # The historical frontend routing fixture has a different set of node IDs.
    # Live navigation consumes the database graph, never that fixture.
    (resource / 'navigation/model-connections.json').write_text(json.dumps(connections, separators=(',', ':'))+'\n', encoding='utf-8')
    print({key: len(value) for key, value in tables.items()})


if __name__ == '__main__':
    main()
