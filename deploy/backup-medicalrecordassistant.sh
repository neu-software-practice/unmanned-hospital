#!/usr/bin/env bash
set -euo pipefail
export MSYS_NO_PATHCONV=1

output="${1:-}"
if [ -z "$output" ]; then
  echo "usage: backup-medicalrecordassistant.sh <encrypted-output-file>" >&2
  exit 2
fi
backup_key="${MEDICALRECORDASSISTANT_BACKUP_KEY:-${CASEASSISTANT_BACKUP_KEY:-}}"
if [ -z "$backup_key" ]; then
  echo "MEDICALRECORDASSISTANT_BACKUP_KEY is required" >&2
  exit 2
fi

db_name="${MEDICALRECORDASSISTANT_DB_NAME:-${CASEASSISTANT_DB_NAME:-hospital_medicalrecordassistant}}"
db_user="${MEDICALRECORDASSISTANT_DB_USER:-${CASEASSISTANT_DB_USER:-medicalrecordassistant}}"
db_password="${MEDICALRECORDASSISTANT_DB_PASSWORD:-${CASEASSISTANT_DB_PASSWORD:-}}"
if [ -z "$db_password" ]; then
  echo "MEDICALRECORDASSISTANT_DB_PASSWORD is required" >&2
  exit 2
fi
compose="${COMPOSE:-docker compose -f deploy/docker-compose.yml}"
mkdir -p "$(dirname "$output")"
umask 077

$compose exec -T -e MYSQL_PWD="$db_password" mysql \
  mysqldump --single-transaction --routines --triggers --set-gtid-purged=OFF \
  --no-tablespaces -u"$db_user" "$db_name" \
  | $compose run --rm -T --no-deps --entrypoint /app/medicalrecordassistant \
    -e MEDICALRECORDASSISTANT_BACKUP_KEY="$backup_key" \
    medicalrecordassistant backup-encrypt > "$output"
sha256sum "$output" > "$output.sha256"
chmod 600 "$output" "$output.sha256"
echo "encrypted backup written to $output"
