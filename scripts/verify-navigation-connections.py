"""Verify published door connectors against model geometry and SQL edges."""
import argparse
import json
import math
from pathlib import Path

from importlib.util import module_from_spec, spec_from_file_location
from shapely.geometry import LineString, Point, box
from shapely.ops import unary_union

spec = spec_from_file_location('connections', Path(__file__).with_name('generate-navigation-connections.py'))
source = module_from_spec(spec)
spec.loader.exec_module(source)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--frontend-root', type=Path, required=True)
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    resource = root / 'service/exam-scheduling/src/main/resources'
    base = args.frontend_root / 'src/features/indoor-navigation'
    model = json.loads((base / 'hospital-floors.json').read_text(encoding='utf-8'))
    original = json.loads((base / 'mock/room-connections.json').read_text(encoding='utf-8'))
    anchors = json.loads((base / 'mock/room-anchors.json').read_text(encoding='utf-8'))
    paths = json.loads((resource / 'navigation/model-connections.json').read_text(encoding='utf-8'))
    sql = (resource / 'db/handoff/navigation-demo-data.sql').read_text(encoding='utf-8')
    assert sql == (root / 'service/ai-triage/src/main/resources/navigation-demo-data.sql').read_text(encoding='utf-8')
    nodes = {r[0]: (float(r[2]), float(r[4])) for r in source.rows(sql, 'ai_triage_navigation_nodes')}
    locations = {r[0]: r[6] for r in source.rows(sql, 'ai_triage_navigation_locations')}
    edges = {(r[1], r[2]): r for r in source.rows(sql, 'ai_triage_navigation_edges')}
    catalog = json.loads((resource / 'navigation/locations.json').read_text(encoding='utf-8'))
    costs = {(r[0], r[1]): r for r in source.rows(sql, 'ai_triage_navigation_costs')}
    # Regression for the photographed service-point -> thoracic-clinic detour.
    hall_edge = edges[('@link:demo-1-50:0', 'demo-1-51-0')]
    assert hall_edge[5:] == ['WALK', '0'], 'Old shortcut through the central stair must remain disabled'
    assert ('demo-1-51-0', '@link:demo-1-50:0') in edges
    assert float(costs[('demo-1-50', 'demo-1-51')][2]) == 24.32
    hall = box(2.4, 9, 17.8, 42.9)
    geometry = model['1']['full']
    obstacles = unary_union([source.polygon(p) for kind in ('walls', 'windows', 'columns', 'stairs') for p in geometry[kind]])
    floor_nodes = {r[0] for r in source.rows(sql, 'ai_triage_navigation_nodes') if r[1] == '1'}
    for (a, b), edge in edges.items():
        if a not in floor_nodes or b not in floor_nodes or edge[5:] != ['WALK', '1']:
            continue
        segment = LineString([nodes[a], nodes[b]])
        if segment.length and hall.covers(segment):
            assert not obstacles.intersects(segment), ('hall obstacle', a, b)
            assert math.isclose(float(edge[3]), segment.length, abs_tol=1e-8)
    for name, column in (('distance', 2), ('time', 3)):
        matrix = json.loads((resource / f'navigation/{name}_matrix.json').read_text(encoding='utf-8'))
        assert matrix['locationIds'] == [p['id'] for p in catalog]
        assert len(matrix['matrix']) == len(catalog)
        for i, origin in enumerate(catalog):
            assert len(matrix['matrix'][i]) == len(catalog)
            for j, target in enumerate(catalog):
                row = costs[(origin['id'], target['id'])]
                assert matrix['matrix'][i][j] == float(row[column])
                assert row[4] == matrix['calculationVersion']
    checked = 0
    for floor, connectors in paths.items():
        geometry = model[floor]['full']
        obstacles = unary_union([source.polygon(p) for kind in ('walls', 'windows', 'columns') for p in geometry[kind]])
        doors = [source.polygon(p).centroid for p in geometry['doors']]
        for index, path in connectors.items():
            identity = f'demo-{floor}-{int(index)+1:02}'
            position_type = path.get('positionType', 'ifc_door_center')
            endpoint_node = f'@{"door" if position_type == "ifc_door_center" else "point"}:{identity}'
            link_nodes = [f'@link:{identity}:{count}' for count in range(len(path['points'])-1)]
            if endpoint_node not in nodes or any(node not in nodes for node in link_nodes):
                continue
            previous = path['entry']
            for count, point in enumerate(path['points']):
                position_type = path.get('positionType', 'ifc_door_center')
                node = f'@{"door" if position_type == "ifc_door_center" else "point"}:{identity}' if count == len(path['points'])-1 else f'@link:{identity}:{count}'
                assert nodes[node] == tuple(point)
                segment = LineString([nodes[previous], point])
                assert not obstacles.intersects(segment), (identity, previous, node)
                assert obstacles.distance(segment) >= .059, (identity, 'clearance')
                for a, b in ((previous, node), (node, previous)):
                    edge = edges[(a, b)]
                    assert edge[5:] == ['WALK', '1']
                    assert math.isclose(float(edge[3]), segment.length, abs_tol=1e-8)
                previous = node
            assert locations[identity] == previous
            endpoint = Point(path['points'][-1])
            if path.get('positionType', 'ifc_door_center') == 'ifc_door_center':
                assert min(endpoint.distance(door) for door in doors) < 1e-5
            elif path['positionType'] == 'routed_approach':
                shape = source.footprint(anchors[floor][int(index)])
                assert not shape.covers(endpoint)
                assert abs(shape.distance(endpoint)-.4) < .001
            checked += 1
    assert checked == 45
    assert locations['demo-1-69'] == '@door:demo-1-69'
    assert locations['demo-1-86'] == '@door:demo-1-86'
    assert locations['demo-1-07'] == '@point:demo-1-07'
    print(f'Verified {checked} connectors: doorways/public approaches, wall clearance, SQL edge lengths and both directions.')


if __name__ == '__main__':
    main()
