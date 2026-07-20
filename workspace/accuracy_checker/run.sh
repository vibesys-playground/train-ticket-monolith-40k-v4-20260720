#!/usr/bin/env bash
set -euo pipefail

root_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
candidate_pid=""
candidate_log="${TMPDIR:-/tmp}/train-ticket-candidate-accuracy.log"

cleanup() {
  if [[ -n "${candidate_pid}" ]]; then
    kill "${candidate_pid}" 2>/dev/null || true
    wait "${candidate_pid}" 2>/dev/null || true
  fi
}
trap cleanup EXIT INT TERM

if ! curl -fsS http://localhost:18080/api/v1/configservice/welcome >/dev/null 2>&1; then
  "${root_dir}/run.sh" >"${candidate_log}" 2>&1 &
  candidate_pid=$!
  ready=0
  for _ in $(seq 1 50); do
    if curl -fsS http://localhost:18080/api/v1/configservice/welcome >/dev/null 2>&1; then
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
fi

cd "${root_dir}"
if command -v uv >/dev/null 2>&1; then
  uv run python accuracy_checker/checker.py --base-url http://localhost:18080 "$@"
else
  python3 accuracy_checker/checker.py --base-url http://localhost:18080 "$@"
fi

