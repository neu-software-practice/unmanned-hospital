#!/bin/sh
# Line-by-line KEY=VALUE exporter that preserves DSN characters such as parentheses.
# Usage: . deploy/load-env.sh && load_env_file "$env_file"
load_env_file() {
  file=$1
  if [ ! -f "$file" ]; then
    echo "missing env file: $file" >&2
    return 1
  fi
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
      ''|\#*) continue ;;
    esac
    key=${line%%=*}
    value=${line#*=}
    case "$key" in
      ''|*[!A-Za-z0-9_]*)
        echo "invalid env key in $file: $key" >&2
        return 1
        ;;
    esac
    export "$key=$value"
  done < "$file"
}
