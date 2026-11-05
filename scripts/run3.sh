#!/usr/bin/env bash
# Launch three instances on one machine for local testing.
set -euo pipefail
cd "$(dirname "$0")/.."

go build -o bin/chat ./cmd/chat

names=(Quan Minh Huy)
ports=(5001 5002 5003)
pids=()

cleanup() {
  for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done
}
trap cleanup EXIT INT TERM

for i in 0 1 2; do
  ./bin/chat --name "${names[$i]}" --port "${ports[$i]}" &
  pids+=($!)
done

wait
