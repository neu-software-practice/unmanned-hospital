#!/usr/bin/env bash
# Hospital high-concurrency load-test runner (C01 pharmacy, C04 wallet, C05 mixed, C06 medicalrecordassistant).
set -euo pipefail

SCRIPT_DIR=$(CDPATH='' cd -- "$(dirname "$0")" && pwd)
ROOT_DIR=$(CDPATH='' cd -- "$SCRIPT_DIR/../.." && pwd)
ENV_FILE=${ENV_FILE:-"$ROOT_DIR/deploy/.env"}
RESULTS_DIR=${RESULTS_DIR:-"$ROOT_DIR/test/load/results"}

if [ -f "$ENV_FILE" ]; then
  # shellcheck disable=SC1091
  . "$ROOT_DIR/deploy/load-env.sh"
  load_env_file "$ENV_FILE"
fi

GATEWAY_URL=${GATEWAY_URL:-http://127.0.0.1:8080}
SCENARIOS=${SCENARIOS:-"C01 C04 C05 C06"}
WARMUP_DURATION=${WARMUP_DURATION:-15s}
STEADY_DURATION=${STEADY_DURATION:-60s}
K6_IMAGE=${K6_IMAGE:-grafana/k6:latest}
MYSQL_HOST=${MYSQL_HOST:-127.0.0.1}
MYSQL_PORT=${MYSQL_PORT:-3306}
MYSQL_USER=${MYSQL_USER:-root}
MYSQL_PASSWORD=${MYSQL_PASSWORD:-${MYSQL_ROOT_PASSWORD:-hospital-local}}
SKIP_VERIFY=${SKIP_VERIFY:-0}

mkdir -p "$RESULTS_DIR"

run_sql() {
  local sql="$1"
  MYSQL_PWD="$MYSQL_PASSWORD" mysql --protocol=TCP -h "$MYSQL_HOST" -P "$MYSQL_PORT" -u "$MYSQL_USER" -N -B -e "$sql"
}

echo "=== Checking service /readyz ==="
for port in 6060 6061 6062 6063 6064 6065; do
  code=$(curl -s -o /dev/null -w "%{http_code}" "http://127.0.0.1:${port}/readyz" || true)
  if [ "$code" != "200" ]; then
    echo "service :${port} /readyz failed (HTTP ${code})" >&2
    exit 1
  fi
done
echo "All 6 services ready."

for sc in $SCENARIOS; do
  echo ""
  echo "========================================"
  echo "=== Scenario ${sc} (warmup=${WARMUP_DURATION}, steady=${STEADY_DURATION}) ==="
  echo "========================================"
  run_id=$(date +%Y%m%d%H%M%S)
  slow_before=$(run_sql "SHOW GLOBAL STATUS LIKE 'Slow_queries';" | awk '{print $2}')
  lock_wait_before=$(run_sql "SHOW GLOBAL STATUS LIKE 'Innodb_row_lock_waits';" | awk '{print $2}')
  drugs_read_before=$(run_sql "SELECT COALESCE(SUM(COUNT_READ),0) FROM performance_schema.table_io_waits_summary_by_table WHERE OBJECT_SCHEMA='hospital_pharmacy' AND OBJECT_NAME='drugs';")

  docker run --rm --network host \
    -v "$SCRIPT_DIR:/scripts:ro" \
    -v "$RESULTS_DIR:/results" \
    -e "GATEWAY_URL=$GATEWAY_URL" \
    -e "SCENARIO=$sc" \
    -e "WARMUP_DURATION=$WARMUP_DURATION" \
    -e "STEADY_DURATION=$STEADY_DURATION" \
    -e "RUN_ID=$run_id" \
    "$K6_IMAGE" run \
    --summary-export="/results/${sc}.summary.json" \
    /scripts/scenarios.js | tee "$RESULTS_DIR/${sc}.k6.log"

  slow_after=$(run_sql "SHOW GLOBAL STATUS LIKE 'Slow_queries';" | awk '{print $2}')
  lock_wait_after=$(run_sql "SHOW GLOBAL STATUS LIKE 'Innodb_row_lock_waits';" | awk '{print $2}')
  drugs_read_after=$(run_sql "SELECT COALESCE(SUM(COUNT_READ),0) FROM performance_schema.table_io_waits_summary_by_table WHERE OBJECT_SCHEMA='hospital_pharmacy' AND OBJECT_NAME='drugs';")
  drugs_read_delta=$((drugs_read_after - drugs_read_before))

  {
    echo "--- Scenario ${sc} Snapshot ---"
    echo "slow_queries_delta=$((slow_after - slow_before))"
    echo "innodb_row_lock_waits_delta=$((lock_wait_after - lock_wait_before))"
    echo "pharmacy_drugs_mysql_reads_delta=${drugs_read_delta}"
  } | tee "$RESULTS_DIR/${sc}.sys.txt"

  if [ "$sc" = "C01" ] && [ "$drugs_read_delta" -gt 0 ]; then
    echo "[FAIL] C01 pharmacy mirror leaked ${drugs_read_delta} MySQL reads on hospital_pharmacy.drugs" >&2
    exit 1
  fi

  if [ "$SKIP_VERIFY" != "1" ]; then
    ENV_FILE="$ENV_FILE" bash "$ROOT_DIR/test/chaos/verify.sh" | tee "$RESULTS_DIR/${sc}.verify.log"
  fi
done

echo ""
echo "=== Collecting Prometheus Latency & Cache Summary ==="
python3 "$SCRIPT_DIR/collect_metrics.py" | tee "$RESULTS_DIR/metrics_summary.txt"
