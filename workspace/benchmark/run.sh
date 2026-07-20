#!/usr/bin/env bash
set -euo pipefail

root_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
candidate_log="${TMPDIR:-/tmp}/train-ticket-stateful-benchmark.log"
state_dir="$(mktemp -d "${TMPDIR:-/tmp}/train-ticket-stateful-benchmark.XXXXXX")"
candidate_pid=""

cleanup() {
  if [[ -n "${candidate_pid}" ]]; then
    kill "${candidate_pid}" 2>/dev/null || true
    wait "${candidate_pid}" 2>/dev/null || true
  fi
  rm -rf -- "${state_dir}"
}
trap cleanup EXIT INT TERM

export TRAIN_TICKET_DATA_DIR="${state_dir}"
cd "${root_dir}"
./run.sh >"${candidate_log}" 2>&1 &
candidate_pid=$!

ready=0
for _ in $(seq 1 150); do
  if curl -fsS http://127.0.0.1:18080/api/v1/configservice/welcome >/dev/null 2>&1; then
    ready=1
    break
  fi
  if ! kill -0 "${candidate_pid}" 2>/dev/null; then
    break
  fi
  sleep 0.1
done
if [[ "${ready}" != 1 ]]; then
  echo "candidate did not become ready on port 18080" >&2
  sed -n '1,200p' "${candidate_log}" >&2 || true
  exit 1
fi

if command -v go >/dev/null 2>&1; then
  go_cmd=(go)
elif [[ -x /usr/local/go/bin/go ]]; then
  go_cmd=(/usr/local/go/bin/go)
else
  echo "go executable not found" >&2
  exit 127
fi

"${go_cmd[@]}" -C _evaluator/train_ticket_stateful run ./cmd/statebench \
  --base-url http://127.0.0.1:18080 \
  --rate 0 \
  --duration 5 \
  --warmup 1 \
  --concurrency 256 \
  --records 32 \
  --timeout 3 \
  "$@"
