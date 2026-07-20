#!/usr/bin/env bash
set -euo pipefail

root_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
candidate_pid=""
candidate_log="${TMPDIR:-/tmp}/train-ticket-candidate-benchmark.log"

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

if command -v go >/dev/null 2>&1; then
  go_cmd=(go)
elif [[ -x /usr/local/go/bin/go ]]; then
  go_cmd=(/usr/local/go/bin/go)
else
  echo "go executable not found" >&2
  exit 127
fi

cd "${root_dir}"
"${go_cmd[@]}" -C _evaluator/microservice run ./cmd/microbench \
  --workload "${root_dir}/benchmark/workload.toml" \
  "$@"

output_json=""
args=("$@")
for ((index = 0; index < ${#args[@]}; index++)); do
  if [[ "${args[index]}" == "--output-json" ]] && ((index + 1 < ${#args[@]})); then
    output_json="${args[index + 1]}"
    break
  fi
done

if [[ -n "${output_json}" ]]; then
  python3 - "${output_json}" <<'PY'
import json
import sys
from pathlib import Path

path = Path(sys.argv[1])
payload = json.loads(path.read_text())
score = payload.get("primary_value")
if isinstance(score, bool) or not isinstance(score, (int, float)):
    raise SystemExit("microbench result has no numeric top-level primary_value")
payload["vibesys_score"] = score
path.write_text(json.dumps(payload, indent=2) + "\n")
PY
fi
