#!/usr/bin/env bash
set -euo pipefail
export MSYS_NO_PATHCONV=1

input="${1:-}"
target="${MEDICALRECORDASSISTANT_RESTORE_DB:-${CASEASSISTANT_RESTORE_DB:-}}"
if [ -z "$input" ] || [ -z "$target" ]; then
  echo "usage: MEDICALRECORDASSISTANT_RESTORE_DB=hospital_medicalrecordassistant_restore_* restore-medicalrecordassistant.sh <encrypted-backup>" >&2
  exit 2
fi
case "$target" in
  hospital_medicalrecordassistant_restore_*|\
  hospital_caseassistant_restore_*) ;;
  *)
    echo "refusing restore target outside medicalrecordassistant/caseassistant restore prefixes" >&2
    exit 2
    ;;
esac
backup_key="${MEDICALRECORDASSISTANT_BACKUP_KEY:-${CASEASSISTANT_BACKUP_KEY:-}}"
if [ -z "$backup_key" ]; then
  echo "MEDICALRECORDASSISTANT_BACKUP_KEY is required" >&2
  exit 2
fi
if [ ! -f "$input.sha256" ]; then
  echo "missing checksum file $input.sha256" >&2
  exit 2
fi

sha256sum -c "$input.sha256"
compose="${COMPOSE:-docker compose -f deploy/docker-compose.yml}"
restore_user="${MEDICALRECORDASSISTANT_RESTORE_USER:-${CASEASSISTANT_RESTORE_USER:-medicalrecordassistant}}"
restore_password="${MEDICALRECORDASSISTANT_RESTORE_PASSWORD:-${CASEASSISTANT_RESTORE_PASSWORD:-}}"
if [ -z "$restore_password" ]; then
  echo "MEDICALRECORDASSISTANT_RESTORE_PASSWORD is required" >&2
  exit 2
fi

$compose exec -T -e MYSQL_PWD="$restore_password" mysql \
  mysql -u"$restore_user" -e "CREATE DATABASE IF NOT EXISTS \`$target\` CHARACTER SET utf8mb4 COLLATE utf8mb4_bin"
$compose run --rm -T --no-deps --entrypoint /app/medicalrecordassistant \
  -e MEDICALRECORDASSISTANT_BACKUP_KEY="$backup_key" \
  medicalrecordassistant backup-decrypt < "$input" \
  | $compose exec -T -e MYSQL_PWD="$restore_password" mysql mysql -u"$restore_user" "$target"

integrity="$($compose exec -T -e MYSQL_PWD="$restore_password" mysql \
  mysql -N -u"$restore_user" -e "SELECT COUNT(*) FROM \`$target\`.case_archives WHERE BINARY SHA2(snapshot_json,256) <> BINARY snapshot_hash")"
if [ "$integrity" != "0" ]; then
  echo "archive hash verification failed: $integrity inconsistent rows" >&2
  exit 1
fi
echo "restore verified in $target"
