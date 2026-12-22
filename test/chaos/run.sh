#!/usr/bin/env bash
# C-02 / C-03 Chaos drill: Redis pause (circuit breaker fail-fast 50301) and FLUSHDB self-healing warmup.
set -euo pipefail

SCRIPT_DIR=$(CDPATH='' cd -- "$(dirname "$0")" && pwd)
ROOT_DIR=$(CDPATH='' cd -- "$SCRIPT_DIR/../.." && pwd)
COMPOSE="docker compose -f $ROOT_DIR/deploy/docker-compose.yml"
GATEWAY_URL=${GATEWAY_URL:-http://127.0.0.1:8080}
DOCTOR_USERNAME=${DOCTOR_USERNAME:-doc_internal_1}
DOCTOR_PASSWORD=${DOCTOR_PASSWORD:-doctor123}

cleanup() {
  $COMPOSE unpause redis >/dev/null 2>&1 || true
}
trap cleanup EXIT

echo "=== Logging in doctor for chaos probe ==="
token=$(curl -sS -X POST "${GATEWAY_URL}/v1/auth/doctor/login" \
  -H "Content-Type: application/json" \
  -d "{\"username\":\"${DOCTOR_USERNAME}\",\"password\":\"${DOCTOR_PASSWORD}\"}" | python3 -c 'import json,sys; print(json.load(sys.stdin)["data"]["doctor_token"])')

query_specs() {
  curl -sS -w "\n%{http_code}" "${GATEWAY_URL}/v1/doctor/drugs/specs?names=%E5%B8%83%E6%B4%9B%E8%8A%AC%E7%BC%93%E9%87%8A%E8%83%B6%E5%9B%8A" \
    -H "Authorization: Bearer ${token}"
}

echo "=== Baseline spec query (expect HTTP 200) ==="
baseline_code=$(query_specs | tail -n1)
if [ "$baseline_code" != "200" ]; then
  echo "[FAIL] baseline spec query returned HTTP ${baseline_code}" >&2
  exit 1
fi
echo "[PASS] baseline spec query returned HTTP 200"

echo "=== C-02: Pausing Redis to verify circuit breaker 503 / 50301 fail-fast ==="
$COMPOSE pause redis
sleep 1
fail_code=$(query_specs | tail -n1)
if [ "$fail_code" != "503" ]; then
  echo "[FAIL] expected HTTP 503 during Redis pause, got ${fail_code}" >&2
  exit 1
fi
echo "[PASS] C-02 fail-fast HTTP 503 verified"

echo "=== Resuming Redis and waiting for breaker half-open recovery ==="
$COMPOSE unpause redis
sleep 12

echo "=== C-03: Flushing Redis DB to verify automatic mirror warmup self-healing ==="
$COMPOSE exec -T redis redis-cli FLUSHDB >/dev/null
# First request triggers asynchronous warmup; poll until healed.
healed=0
for _ in $(seq 1 20); do
  code=$(query_specs | tail -n1)
  if [ "$code" = "200" ]; then
    healed=1
    break
  fi
  sleep 1
done
if [ "$healed" -ne 1 ]; then
  echo "[FAIL] C-03 pharmacy mirror did not self-heal within 20s after FLUSHDB" >&2
  exit 1
fi
echo "[PASS] C-03 pharmacy mirror self-healed after FLUSHDB"

echo "=== Running post-chaos invariant verifier ==="
bash "$SCRIPT_DIR/verify.sh"
