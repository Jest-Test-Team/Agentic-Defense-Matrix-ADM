#!/usr/bin/env bash
# Runs a command against a gateway built from this checkout, backed by a stub
# model. Usage: with-gateway.sh <command> [args...]
set -euo pipefail

work="$(mktemp -d)"
pids=()
cleanup() {
  status=$?
  if ((${#pids[@]})); then kill "${pids[@]}" 2>/dev/null || true; fi
  if ((status != 0)) && [[ -f "$work/gateway.log" ]]; then
    echo "--- last gateway log lines"
    tail -n 40 "$work/gateway.log"
  fi
  rm -rf "$work"
  exit "$status"
}
trap cleanup EXIT

# Something else on the port would be tested instead of this checkout.
if curl -s -o /dev/null --max-time 2 http://127.0.0.1:8080/v1/health; then
  echo "port 8080 is already in use" >&2
  exit 1
fi

go build -o "$work/gateway" ./cmd/gateway
go build -o "$work/stubllm" ./tests/redteam/stubllm

STUBLLM_ADDR=127.0.0.1:11435 "$work/stubllm" >"$work/stubllm.log" 2>&1 &
pids+=($!)

# The token exists only for this run; without one the admin routes are off.
ADM_ADMIN_TOKEN="$(openssl rand -hex 32)" \
ADM_PORT=8080 \
ADM_LLM_MODE=ollama \
ADM_LLM_BASE_URL=http://127.0.0.1:11435 \
  "$work/gateway" >"$work/gateway.log" 2>&1 &
pids+=($!)

healthy=""
for _ in $(seq 1 30); do
  if curl -s --max-time 2 http://127.0.0.1:8080/v1/health | grep -q '"healthy":true'; then
    healthy=yes
    break
  fi
  sleep 1
done
if [[ -z "$healthy" ]]; then
  echo "the gateway did not become healthy" >&2
  exit 1
fi

ADM_GATEWAY_URL=http://127.0.0.1:8080 "$@"
