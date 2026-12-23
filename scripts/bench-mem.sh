#!/usr/bin/env bash
# Start the gateway, wait for /healthz, report idle RSS (MB). Usage: scripts/bench-mem.sh [binary]
set -euo pipefail
BIN=${1:-./bin/gateway}
DIR=$(mktemp -d)
PORT=${PORT:-29128}
GATEWAY_ADDR=127.0.0.1:$PORT GATEWAY_DATA_DIR=$DIR "$BIN" 2>/dev/null &
PID=$!
trap 'kill $PID 2>/dev/null || true; rm -rf "$DIR"' EXIT
for _ in $(seq 50); do curl -fs "127.0.0.1:$PORT/healthz" >/dev/null && break; sleep 0.1; done
sleep 2
awk '/VmRSS/ {printf "idle RSS: %.1f MB\n", $2/1024}' /proc/$PID/status
