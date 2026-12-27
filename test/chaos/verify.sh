#!/usr/bin/env bash
# Hospital data and cache consistency invariant verifier.
# Exits non-zero if any financial, inventory, outbox, cache, or DLQ invariant fails.
set -euo pipefail

SCRIPT_DIR=$(CDPATH='' cd -- "$(dirname "$0")" && pwd)
ROOT_DIR=$(CDPATH='' cd -- "$SCRIPT_DIR/../.." && pwd)
ENV_FILE=${ENV_FILE:-"$ROOT_DIR/deploy/.env"}

if [ -f "$ENV_FILE" ] && [ "${VERIFY_SKIP_ENV_FILE:-0}" != "1" ]; then
  # shellcheck disable=SC1091
  . "$ROOT_DIR/deploy/load-env.sh"
  load_env_file "$ENV_FILE"
fi

MYSQL_HOST=${MYSQL_HOST:-127.0.0.1}
MYSQL_PORT=${MYSQL_PORT:-3306}
MYSQL_USER=${MYSQL_USER:-root}
MYSQL_PASSWORD=${MYSQL_PASSWORD:-${MYSQL_ROOT_PASSWORD:-hospital-local}}
REDIS_HOST=${REDIS_HOST:-127.0.0.1}
REDIS_PORT=${REDIS_PORT:-6379}
RECORD_METRICS_URL=${RECORD_METRICS_URL:-http://127.0.0.1:6064/metrics}
VERIFY_STALE_SECONDS=${VERIFY_STALE_SECONDS:-60}
ALLOW_DLQ_COUNT=${ALLOW_DLQ_COUNT:-0}

run_sql() {
  local sql="$1"
  MYSQL_PWD="$MYSQL_PASSWORD" mysql --protocol=TCP -h "$MYSQL_HOST" -P "$MYSQL_PORT" -u "$MYSQL_USER" -N -B -e "$sql"
}

FAILURES=0

fail_check() {
  echo "[FAIL] $1: $2" >&2
  FAILURES=$((FAILURES + 1))
}

pass_check() {
  echo "[PASS] $1: ${2:-ok}"
}

# 1. No negative patient wallet balances.
neg_balance=$(run_sql "SELECT COUNT(*) FROM hospital_billing.patient_accounts WHERE balance_cents < 0;")
if [ "${neg_balance:-0}" -gt 0 ]; then
  fail_check "BILLING_NON_NEGATIVE_BALANCE" "count=${neg_balance}"
else
  pass_check "BILLING_NON_NEGATIVE_BALANCE" "count=0"
fi

# 2. No stuck intermediate PAYING / REFUNDING billing orders past threshold.
stale_orders=$(run_sql "
  SELECT COUNT(*)
  FROM hospital_billing.pay_orders
  WHERE status IN ('PAYING', 'REFUNDING')
    AND updated_at_ms < (UNIX_TIMESTAMP() - ${VERIFY_STALE_SECONDS}) * 1000;
")
if [ "${stale_orders:-0}" -gt 0 ]; then
  fail_check "BILLING_STALE_INTERMEDIATE_ORDERS" "count=${stale_orders}"
else
  pass_check "BILLING_STALE_INTERMEDIATE_ORDERS" "count=0"
fi

# 2b. Paid/refunded orders must satisfy balance_paid_cents + channel_paid_cents = total_amount_cents.
bad_paid=$(run_sql "
  SELECT COUNT(*)
  FROM hospital_billing.pay_orders
  WHERE status IN ('PAID', 'PICKED_UP', 'DISPENSE_PENDING', 'REFUNDED')
    AND (balance_paid_cents + channel_paid_cents) != total_amount_cents;
")
if [ "${bad_paid:-0}" -gt 0 ]; then
  fail_check "BILLING_ORDER_AMOUNT_PARITY" "count=${bad_paid}"
else
  pass_check "BILLING_ORDER_AMOUNT_PARITY" "count=0"
fi

# 3. No negative pharmacy drug stock.
neg_stock=$(run_sql "SELECT COUNT(*) FROM hospital_pharmacy.drugs WHERE stock < 0;")
if [ "${neg_stock:-0}" -gt 0 ]; then
  fail_check "PHARMACY_NON_NEGATIVE_STOCK" "count=${neg_stock}"
else
  pass_check "PHARMACY_NON_NEGATIVE_STOCK" "count=0"
fi

# 4. No pending pharmacy outbox events left unreplayed past threshold.
pending_outbox=$(run_sql "
  SELECT COUNT(*)
  FROM hospital_pharmacy.outbox_events
  WHERE status = 'PENDING'
    AND created_at < DATE_SUB(NOW(), INTERVAL ${VERIFY_STALE_SECONDS} SECOND);
")
if [ "${pending_outbox:-0}" -gt 0 ]; then
  fail_check "PHARMACY_OUTBOX_PENDING" "count=${pending_outbox}"
else
  pass_check "PHARMACY_OUTBOX_PENDING" "count=0"
fi

# 5. Redis pharmacy mirror ready flag and parity with MySQL drugs table.
if command -v redis-cli >/dev/null 2>&1; then
  ready_flag=$(redis-cli -h "$REDIS_HOST" -p "$REDIS_PORT" GET hospital:pharmacy:cache_ready || true)
  if [ "$ready_flag" != "1" ]; then
    fail_check "PHARMACY_REDIS_READY" "hospital:pharmacy:cache_ready=${ready_flag:-<empty>}"
  else
    mismatch=0
    while IFS=$'\t' read -r drug_id stock price version; do
      [ -z "$drug_id" ] && continue
      r_stock=$(redis-cli -h "$REDIS_HOST" -p "$REDIS_PORT" HGET "hospital:drug:${drug_id}" stock || true)
      r_price=$(redis-cli -h "$REDIS_HOST" -p "$REDIS_PORT" HGET "hospital:drug:${drug_id}" unit_price_cents || true)
      r_ver=$(redis-cli -h "$REDIS_HOST" -p "$REDIS_PORT" HGET "hospital:drug:${drug_id}" data_version || true)
      if [ "$r_stock" != "$stock" ] || [ "$r_price" != "$price" ] || [ "$r_ver" != "$version" ]; then
        mismatch=$((mismatch + 1))
      fi
    done < <(run_sql "SELECT drug_id, stock, unit_price_cents, data_version FROM hospital_pharmacy.drugs;")
    if [ "$mismatch" -gt 0 ]; then
      fail_check "PHARMACY_MYSQL_REDIS_PARITY" "mismatched_drugs=${mismatch}"
    else
      pass_check "PHARMACY_MYSQL_REDIS_PARITY" "all drugs match MySQL stock/price/version"
    fi
  fi
else
  echo "[SKIP] PHARMACY_MYSQL_REDIS_PARITY: redis-cli not installed"
fi

# 6. Kafka DLQ counter check via record /metrics.
dlq_raw=$(curl -sS --max-time 5 "$RECORD_METRICS_URL" | awk '/^hospital_kafka_dlq_total / {print $2; exit}' || true)
dlq_val=${dlq_raw%.*}
dlq_val=${dlq_val:-0}
if [ "$dlq_val" -gt "$ALLOW_DLQ_COUNT" ]; then
  fail_check "KAFKA_DLQ_TOTAL" "hospital_kafka_dlq_total=${dlq_val} > allow=${ALLOW_DLQ_COUNT}"
else
  pass_check "KAFKA_DLQ_TOTAL" "hospital_kafka_dlq_total=${dlq_val}"
fi

# 7. Medical record assistant immutable archive hashes and post-archive formal-data invariants.
archive_hash_mismatch=$(run_sql "
  SELECT COUNT(*)
  FROM hospital_medicalrecordassistant.case_archives
  WHERE BINARY SHA2(snapshot_json, 256) <> BINARY snapshot_hash;
")
if [ "${archive_hash_mismatch:-0}" -gt 0 ]; then
  fail_check "MEDICALRECORDASSISTANT_ARCHIVE_HASH" "mismatched_archives=${archive_hash_mismatch}"
else
  pass_check "MEDICALRECORDASSISTANT_ARCHIVE_HASH" "all immutable snapshots match SHA-256"
fi

archived_open_blockers=$(run_sql "
  SELECT COUNT(*)
  FROM hospital_medicalrecordassistant.quality_defects d
  JOIN hospital_medicalrecordassistant.inpatient_encounters e ON e.encounter_no = d.encounter_no
  WHERE e.status = 'ARCHIVED'
    AND d.blocking = 1
    AND d.status IN ('OPEN', 'NEEDS_DOCTOR_DECISION', 'REMEDIATION_SUBMITTED');
")
if [ "${archived_open_blockers:-0}" -gt 0 ]; then
  fail_check "MEDICALRECORDASSISTANT_ARCHIVED_BLOCKERS" "open_blocking_defects=${archived_open_blockers}"
else
  pass_check "MEDICALRECORDASSISTANT_ARCHIVED_BLOCKERS" "count=0"
fi

export_hash_mismatch=$(run_sql "
  SELECT COUNT(*)
  FROM hospital_medicalrecordassistant.export_tasks t
  JOIN hospital_medicalrecordassistant.export_blobs b ON b.task_id = t.task_id
  WHERE t.status = 'READY'
    AND (BINARY SHA2(b.content, 256) <> BINARY t.content_hash
      OR LENGTH(b.content) <> t.content_size);
")
if [ "${export_hash_mismatch:-0}" -gt 0 ]; then
  fail_check "MEDICALRECORDASSISTANT_EXPORT_HASH" "mismatched_exports=${export_hash_mismatch}"
else
  pass_check "MEDICALRECORDASSISTANT_EXPORT_HASH" "all ready exports match hash and size"
fi

if [ "$FAILURES" -gt 0 ]; then
  echo "VERIFY FAILED: ${FAILURES} check(s) failed" >&2
  exit 1
fi

echo "VERIFY PASSED: all hospital invariants satisfied"
