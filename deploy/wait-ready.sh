#!/bin/sh
# Poll Docker Compose until all listed services report healthy.
# Usage: wait-ready.sh SECONDS service...
set -eu

timeout=${1:?timeout seconds}
shift
if [ "$#" -eq 0 ]; then
  echo "usage: wait-ready.sh SECONDS service..." >&2
  exit 1
fi

script_dir=$(CDPATH='' cd -- "$(dirname "$0")" && pwd)
deadline=$(( $(date +%s) + timeout ))

compose() {
  docker compose -f "$script_dir/docker-compose.yml" "$@"
}

while :; do
  now=$(date +%s)
  if [ "$now" -ge "$deadline" ]; then
    echo "timed out waiting ${timeout}s for services: $*" >&2
    compose ps -a || true
    compose logs --tail 60 || true
    exit 1
  fi

  ps=$(compose ps -a --format '{{.Service}}|{{.State}}|{{.Health}}|{{.ExitCode}}')
  ready=1
  for svc in "$@"; do
    line=$(printf '%s\n' "$ps" | awk -F'|' -v s="$svc" '$1 == s { print; exit }')
    health=$(printf '%s\n' "$line" | awk -F'|' '{ print $3 }')
    if [ "$health" != "healthy" ]; then
      ready=0
      break
    fi
  done

  if [ "$ready" -eq 1 ]; then
    exit 0
  fi
  sleep 2
done
