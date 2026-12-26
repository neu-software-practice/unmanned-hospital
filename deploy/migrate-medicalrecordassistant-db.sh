#!/usr/bin/env bash
set -euo pipefail

source_db="${CASEASSISTANT_LEGACY_DB:-hospital_caseassistant}"
target_db="${MEDICALRECORDASSISTANT_DB:-hospital_medicalrecordassistant}"
for database in "$source_db" "$target_db"; do
  case "$database" in
    ''|*[!A-Za-z0-9_]*)
      echo "database name contains unsupported characters: $database" >&2
      exit 2
      ;;
  esac
done

compose="${COMPOSE:-docker compose -f deploy/docker-compose.yml}"
mysql_root() {
  $compose exec -T mysql sh -ec \
    'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot -Nse "$1"' sh "$1"
}

table_count() {
  mysql_root "SELECT COUNT(*) FROM information_schema.tables
WHERE table_schema='$1' AND table_type='BASE TABLE'"
}

source_tables="$(table_count "$source_db")"
if [ "$source_tables" = "0" ]; then
  exit 0
fi
target_exists="$(mysql_root "SELECT COUNT(*) FROM information_schema.schemata
WHERE schema_name='$target_db'")"
if [ "$target_exists" = "0" ]; then
  echo "target database $target_db does not exist; run deploy/init.sql first" >&2
  exit 1
fi
target_tables="$(table_count "$target_db")"
if [ "$target_tables" != "0" ]; then
  echo "refusing to merge $source_db into non-empty $target_db" >&2
  echo "inspect and reconcile both databases before running migrate again" >&2
  exit 1
fi

rename_list="$(mysql_root "SET SESSION group_concat_max_len=1048576;
SELECT GROUP_CONCAT(
  CONCAT(CHAR(96),'$source_db',CHAR(96),'.',CHAR(96),table_name,CHAR(96),
    ' TO ',CHAR(96),'$target_db',CHAR(96),'.',CHAR(96),table_name,CHAR(96))
  ORDER BY table_name SEPARATOR ', ')
FROM information_schema.tables
WHERE table_schema='$source_db' AND table_type='BASE TABLE'")"
if [ -z "$rename_list" ]; then
  echo "legacy database $source_db contains no tables to migrate" >&2
  exit 1
fi

mysql_root "RENAME TABLE $rename_list"
echo "migrated $source_tables tables from $source_db to $target_db"
