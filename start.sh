#!/bin/sh
# start.sh — load local config, build, and run api_collection with graceful restart.
# TERM/INT: stop the child gracefully and exit.
# HUP: stop the child gracefully and restart it (reload config).
set -euo pipefail

repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
cd "$repo_dir"

if [ -f "local/env" ]; then
    . ./local/env
fi

export SECRETS_FILE="${SECRETS_FILE:-./data/secrets.json}"
export SETTINGS_FILE="${SETTINGS_FILE:-./data/settings.json}"
export LISTEN_ADDR="${LISTEN_ADDR:-:8080}"
export APISIX_ADMIN_URL="${APISIX_ADMIN_URL:-http://192.168.100.227:9180/apisix/admin}"
export APISIX_UPSTREAM_ADDR="${APISIX_UPSTREAM_ADDR:-}"
export APISIX_UPSTREAM_ID="${APISIX_UPSTREAM_ID:-go-time-upstream}"
export APISIX_WEB_URL="${APISIX_WEB_URL:-http://localhost:8082/}"

export APISIX_API_KEY
export ALLDAY_ADMIN_TOKEN

BINARY="${API_COLLECTION_BINARY:-/tmp/api-collection}"
go build -o "$BINARY" ./cmd/api-collection

child_pid=""
should_restart=1

stop_child() {
    if [ -n "$child_pid" ] && kill -0 "$child_pid" 2>/dev/null; then
        kill -TERM "$child_pid" 2>/dev/null || true
        wait "$child_pid" 2>/dev/null || true
    fi
    child_pid=""
}

handle_term() {
    should_restart=0
    stop_child
}

handle_hup() {
    stop_child
}

trap handle_term TERM INT
trap handle_hup HUP

while [ "$should_restart" -eq 1 ]; do
    "$BINARY" &
    child_pid=$!
    wait "$child_pid"
    child_pid=""
    if [ "$should_restart" -eq 0 ]; then
        break
    fi
    sleep 1
done
