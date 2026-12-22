#!/usr/bin/env python3
"""Scrape hospital service /metrics endpoints and report HTTP/RPC P50/P99 latencies, cache, and DLQ stats."""
import math
import re
import sys
import urllib.request
from collections import defaultdict

ENDPOINTS = [
    ("gateway", "http://127.0.0.1:6060/metrics"),
    ("consult", "http://127.0.0.1:6061/metrics"),
    ("pharmacy", "http://127.0.0.1:6062/metrics"),
    ("billing", "http://127.0.0.1:6063/metrics"),
    ("record", "http://127.0.0.1:6064/metrics"),
]

HIST_RE = re.compile(
    r'^(hospital_(?:http_request|rpc)_duration_seconds)_(bucket|sum|count)\{([^}]*)\}\s+([0-9eE+\-.]+)$'
)
SIMPLE_RE = re.compile(
    r'^(hospital_(?:pharmacy_cache_queries_total|pharmacy_warmup_total|pharmacy_cache_breaker_open|ratelimit_rejected_total|kafka_dlq_total))(?:\{([^}]*)\})?\s+([0-9eE+\-.]+)$'
)


def parse_labels(raw):
    out = {}
    for part in raw.split(","):
        part = part.strip()
        if "=" in part:
            k, v = part.split("=", 1)
            out[k.strip()] = v.strip().strip('"')
    return out


def hist_quantile(buckets, q):
    if not buckets:
        return 0.0
    sorted_b = sorted(buckets.items(), key=lambda x: float("inf") if x[0] == "+Inf" else float(x[0]))
    total = sorted_b[-1][1]
    if total <= 0:
        return 0.0
    target = total * q
    prev_bound = 0.0
    prev_cnt = 0.0
    for bound_str, cnt in sorted_b:
        bound = float("inf") if bound_str == "+Inf" else float(bound_str)
        if cnt >= target:
            if math.isinf(bound):
                return prev_bound * 1000.0
            span = cnt - prev_cnt
            if span <= 0:
                return bound * 1000.0
            return (prev_bound + ((target - prev_cnt) / span) * (bound - prev_bound)) * 1000.0
        prev_bound = bound
        prev_cnt = cnt
    return prev_bound * 1000.0


def main():
    buckets = defaultdict(lambda: defaultdict(float))
    sums = defaultdict(float)
    counts = defaultdict(float)
    counters = []

    for svc, url in ENDPOINTS:
        try:
            with urllib.request.urlopen(url, timeout=5) as resp:
                text = resp.read().decode("utf-8", errors="replace")
        except Exception as exc:
            print(f"[WARN] fetch {svc} {url} failed: {exc}", file=sys.stderr)
            continue

        for line in text.splitlines():
            line = line.strip()
            if not line or line.startswith("#"):
                continue
            m = HIST_RE.match(line)
            if m:
                metric, kind, raw_lbl, val = m.group(1), m.group(2), m.group(3), float(m.group(4))
                lbl = parse_labels(raw_lbl)
                if metric == "hospital_http_request_duration_seconds":
                    key = (metric, f"{lbl.get('route', '')} [{lbl.get('code', '')}]")
                else:
                    key = (metric, f"{lbl.get('service', '')}.{lbl.get('method', '')} [code={lbl.get('biz_code', '')}]")
                if kind == "bucket":
                    buckets[key][lbl.get("le", "+Inf")] += val
                elif kind == "sum":
                    sums[key] += val
                elif kind == "count":
                    counts[key] += val
                continue
            m = SIMPLE_RE.match(line)
            if m:
                counters.append((svc, m.group(1), m.group(2) or "", float(m.group(3))))

    for metric in ("hospital_http_request_duration_seconds", "hospital_rpc_duration_seconds"):
        print(f"=== {metric} ===")
        print(f"{'target':<48} {'count':>8} {'p50_ms':>9} {'p99_ms':>9} {'avg_ms':>9}")
        for (m_name, target), cnt in sorted(counts.items()):
            if m_name != metric or cnt <= 0:
                continue
            p50 = hist_quantile(buckets[(m_name, target)], 0.50)
            p99 = hist_quantile(buckets[(m_name, target)], 0.99)
            avg = (sums[(m_name, target)] / cnt) * 1000.0
            print(f"{target:<48} {int(cnt):>8d} {p50:>9.2f} {p99:>9.2f} {avg:>9.2f}")
        print()

    if counters:
        print("=== Hospital Counters & Gauges ===")
        for svc, name, lbl, val in sorted(counters):
            suffix = f"{{{lbl}}}" if lbl else ""
            print(f"[{svc}] {name}{suffix} = {val:g}")


if __name__ == "__main__":
    main()
