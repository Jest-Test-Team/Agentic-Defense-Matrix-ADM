#!/usr/bin/env bash
# Runs a command against a gateway, SIEM and executor built from this checkout,
# backed by a stub model and a stub Docker API that starts nothing. Usage: with-gateway.sh <command> [args...]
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

# Something else on a port would be tested instead of this checkout.
for port in 8080 9091 9082 11435 11436; do
  if curl -s -o /dev/null --max-time 2 "http://127.0.0.1:$port/"; then
    echo "port $port is already in use" >&2
    exit 1
  fi
done

go build -o "$work/gateway" ./cmd/gateway
go build -o "$work/stubllm" ./tests/redteam/stubllm
go build -o "$work/siem" ./cmd/siem_engine
go build -o "$work/executor" ./cmd/agent/executor

STUBLLM_ADDR=127.0.0.1:11435 STUBDOCKER_ADDR=127.0.0.1:11436 "$work/stubllm" >"$work/stubllm.log" 2>&1 &
pids+=($!)

ADM_PORT=9091 "$work/siem" >"$work/siem.log" 2>&1 &
pids+=($!)

# Tokens exist only for this run.
executor_token="$(openssl rand -hex 32)"
ADM_EXECUTOR_TOKEN="$executor_token" \
ADM_GRPC_PORT=9082 \
DOCKER_HOST=tcp://127.0.0.1:11436 \
DOCKER_API_VERSION=1.44 \
  "$work/executor" >"$work/executor.log" 2>&1 &
pids+=($!)

ADM_ADMIN_TOKEN="$(openssl rand -hex 32)" \
ADM_PORT=8080 \
ADM_SIEM_URL=http://127.0.0.1:9091 \
ADM_TRUSTED_PROXY=127.0.0.1 \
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
for url in http://127.0.0.1:9091/health http://127.0.0.1:9082/health; do
  curl -sf -o /dev/null --retry 30 --retry-delay 1 --retry-connrefused "$url"
done

ADM_GATEWAY_URL=http://127.0.0.1:8080 \
ADM_SIEM_URL=http://127.0.0.1:9091 \
ADM_EXECUTOR_URL=http://127.0.0.1:9082 \
ADM_EXECUTOR_TOKEN="$executor_token" \
ADM_SANDBOX_RECORD_URL=http://127.0.0.1:11436/last-create \
  "$@"
