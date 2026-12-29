"""Connect model doorways to the seeded graph; requires numpy/scipy/shapely.

Run with --frontend-root pointing at patient-frontend. No database writes.
Only publish paths inside the model room/route envelope, clear of walls,
windows and columns. A missing connection remains a location-only preview.
"""
import argparse
import csv
import io
import json
import math
import re
from pathlib import Path

import numpy as np
import shapely
from scipy.sparse import coo_matrix
from scipy.sparse.csgraph import dijkstra
from shapely.geometry import LineString, Point, Polygon
from shapely.ops import unary_union


def rows(sql, table):
    result = []
    for block in re.findall(r'INSERT INTO ' + table + r' \([^;]+?\) VALUES(.*?)AS incoming', sql, re.S):
        for line in block.strip().splitlines():
            result.append(next(csv.reader(io.StringIO(line.strip().rstrip(',')[1:-1]), delimiter=',', quotechar="'", skipinitialspace=True)))
    return result


def polygon(points):
    return Polygon(list(zip(points[::2], points[1::2]))).buffer(0)


def footprint(room):
    return polygon(room['outline']) if 'outline' in room else Point(room['x'], room['z']).buffer(1)


def connections(model, rooms, nodes, edges):
    # The envelope excludes open exterior space; obstacles retain all door gaps.
    barriers = unary_union([polygon(p) for key in ('walls', 'columns', 'windows', 'stairs') for p in model[key]]).buffer(.06)
    # Only 1F has this public hall; do not project its footprint onto other floors.
    halls = [Polygon([(2.4, 9), (17.8, 9), (17.8, 42.9), (2.4, 42.9)])] if any(p[0] == 1 for p in nodes.values()) else []
    envelope = unary_union([footprint(r) for r in rooms] + halls +
                          [LineString([nodes[e[1]][1:], nodes[e[2]][1:]]) for e in edges
                           if nodes[e[1]][0] == nodes[e[2]][0] and e[5] == 'WALK']).buffer(1.8)
    def clear(a, b):
        line = LineString([a, b])
        return not barriers.intersects(line) and envelope.covers(line)

    step = .18
    xmin, zmin, xmax, zmax = envelope.bounds
    xs, zs = np.arange(xmin, xmax, step), np.arange(zmin, zmax, step)
    xx, zz = np.meshgrid(xs, zs)
    mask = shapely.contains_xy(envelope, xx, zz) & ~shapely.intersects_xy(barriers, xx, zz)
    cells = np.argwhere(mask)
    xy = np.column_stack((xs[cells[:, 1]], zs[cells[:, 0]]))
    lookup = np.full(mask.shape, -1, dtype=int)
    lookup[cells[:, 0], cells[:, 1]] = np.arange(len(cells))
    aa, bb, weights = [], [], []
    for dz, dx in ((0, 1), (1, 0), (1, 1), (1, -1)):
        target = cells + [dz, dx]
        valid = (target[:, 0] < len(zs)) & (target[:, 1] >= 0) & (target[:, 1] < len(xs))
        src = np.flatnonzero(valid)
        dst = lookup[target[valid, 0], target[valid, 1]]
        valid = dst >= 0
        src, dst = src[valid], dst[valid]
        lines = shapely.linestrings(np.stack([xy[src], xy[dst]], axis=1))
        valid = ~shapely.intersects(barriers, lines) & shapely.covers(envelope, lines)
        src, dst = src[valid], dst[valid]
        aa.extend(src); bb.extend(dst); weights.extend([step * math.hypot(dx, dz)] * len(src))
        aa.extend(dst); bb.extend(src); weights.extend([step * math.hypot(dx, dz)] * len(src))

    def nearby(point):
        col, row = round((point[0] - xmin) / step), round((point[1] - zmin) / step)
        for r in range(max(0, row-4), min(len(zs), row+5)):
            for c in range(max(0, col-4), min(len(xs), col+5)):
                index = lookup[r, c]
                if index >= 0 and clear(point, xy[index]):
                    yield index, math.dist(point, xy[index])

    roots = {}
    supernode = len(xy)
    for name, (_, x, z) in nodes.items():
        for index, distance in nearby((x, z)):
            if index not in roots or distance < roots[index][1]:
                roots[index] = (name, distance)
    for index, (_, distance) in roots.items():
        aa.append(supernode); bb.append(index); weights.append(distance + 1e-9)
    graph = coo_matrix((weights, (aa, bb)), shape=(supernode+1, supernode+1)).tocsr()
    costs, previous = dijkstra(graph, indices=supernode, return_predecessors=True)
    doors = [polygon(p).centroid for p in model['doors']]
    result = {}
    for index, room in enumerate(rooms):
        shape = footprint(room)
        candidates = []
        for door in doors:
            if shape.distance(door) > .35 or shape.boundary.distance(door) > .5:
                continue
            endpoint = (round(door.x, 5), round(door.y, 5))
            for cell, distance in nearby(endpoint):
                if math.isfinite(costs[cell]):
                    candidates.append((costs[cell] + distance, cell, endpoint))
        position_type = 'ifc_door_center'
        public_point = room['zone'] == 'service' and re.search(r'台$|服务点$|借用处$|候诊区$|休息区$', room['name'])
        if not candidates and public_point:
            # Public counters need an approach on the corridor side, rather
            # than a route into their enclosed staff-side footprint.
            endpoint = (room['x'], room['z'])
            for cell, distance in nearby(endpoint):
                if math.isfinite(costs[cell]):
                    candidates.append((costs[cell] + distance, cell, endpoint))
            position_type = 'navigation_point'
            if not candidates:
                boundary = shape.buffer(.4).exterior
                for distance in np.arange(0, boundary.length, .4):
                    point = boundary.interpolate(distance)
                    endpoint = (round(point.x, 5), round(point.y, 5))
                    for cell, offset in nearby(endpoint):
                        if math.isfinite(costs[cell]) and not shape.covers(Point(xy[cell])):
                            candidates.append((costs[cell] + offset, cell, endpoint))
                position_type = 'routed_approach'
        if not candidates:
            continue
        _, cell, endpoint = min(candidates)
        chain = [endpoint]
        while previous[cell] != supernode:
            chain.append(tuple(xy[cell])); cell = previous[cell]
        chain.append(tuple(xy[cell]))
        entry = roots[cell][0]
        chain.append(nodes[entry][1:]); chain.reverse()
        # Line-of-sight simplification is checked against the original geometry.
        path, start = [chain[0]], 0
        while start < len(chain)-1:
            end = len(chain)-1
            while not clear(chain[start], chain[end]):
                end -= 1
            path.append(chain[end]); start = end
        points = [[round(float(x), 5), round(float(z), 5)] for x, z in path[1:]]
        assert all(clear(a, b) for a, b in zip([nodes[entry][1:]] + points, points))
        result[str(index)] = {'entry': entry, 'points': points, 'positionType': position_type}
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--frontend-root', type=Path, required=True)
    parser.add_argument('--output', type=Path, required=True)
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    base = args.frontend_root / 'src/features/indoor-navigation'
    model = json.loads((base / 'hospital-floors.json').read_text(encoding='utf-8'))
    rooms = json.loads((base / 'mock/room-anchors.json').read_text(encoding='utf-8'))
    published = root / 'service/exam-scheduling/src/main/resources/navigation/model-connections.json'
    existing = json.loads((published if published.exists() else base / 'mock/room-connections.json').read_text(encoding='utf-8'))
    sql = (root / 'service/exam-scheduling/src/main/resources/db/handoff/navigation-demo-data.sql').read_text(encoding='utf-8')
    nodes = {r[0]: (int(r[1]), float(r[2]), float(r[4])) for r in rows(sql, 'ai_triage_navigation_nodes')}
    edges = rows(sql, 'ai_triage_navigation_edges')
    for floor in rooms:
        floor_nodes = {key: p for key, p in nodes.items() if p[0] == int(floor) and not key.startswith(('@door:', '@point:', '@link:'))}
        floor_edges = [e for e in edges if e[1] in floor_nodes and e[2] in floor_nodes]
        found = connections(model[floor]['full'], rooms[floor], floor_nodes, floor_edges)
        added = {k: v for k, v in found.items() if k not in existing[floor]}
        print(f'{floor}F: {len(added)} additional location connections', flush=True)
        print(', '.join(rooms[floor][int(k)]['name'] for k in added), flush=True)
        existing[floor].update(added)
    args.output.write_text(json.dumps(existing, ensure_ascii=False, separators=(',', ':')) + '\n', encoding='utf-8')


if __name__ == '__main__':
    main()
