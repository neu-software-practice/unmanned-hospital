#!/usr/bin/env bash
set -euo pipefail
export MSYS_NO_PATHCONV=1

output="${1:-}"
if [ -z "$output" ]; then
  echo "usage: backup-caseassistant.sh <encrypted-output-file>" >&2
  exit 2
fi
if [ -z "${CASEASSISTANT_BACKUP_KEY:-}" ]; then
  echo "CASEASSISTANT_BACKUP_KEY is required" >&2
  exit 2
fi

db_user="${CASEASSISTANT_DB_USER:-caseassistant}"
db_password="${CASEASSISTANT_DB_PASSWORD:-}"
if [ -z "$db_password" ]; then
  echo "CASEASSISTANT_DB_PASSWORD is required" >&2
  exit 2
fi
compose="${COMPOSE:-docker compose -f deploy/docker-compose.yml}"
mkdir -p "$(dirname "$output")"
umask 077

$compose exec -T -e MYSQL_PWD="$db_password" mysql \
  mysqldump --single-transaction --routines --triggers --set-gtid-purged=OFF \
  --no-tablespaces -u"$db_user" hospital_caseassistant \
  | $compose run --rm -T --no-deps --entrypoint /app/caseassistant \
    -e CASEASSISTANT_BACKUP_KEY="$CASEASSISTANT_BACKUP_KEY" \
    caseassistant backup-encrypt > "$output"
sha256sum "$output" > "$output.sha256"
chmod 600 "$output" "$output.sha256"
echo "encrypted backup written to $output"
