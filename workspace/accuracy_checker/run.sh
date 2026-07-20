#!/usr/bin/env bash
set -euo pipefail

root_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${root_dir}"

if command -v uv >/dev/null 2>&1; then
  python_cmd=(uv run python)
else
  python_cmd=(python3)
fi

exec "${python_cmd[@]}" _evaluator/train_ticket_stateful/checker.py \
  --base-url http://127.0.0.1:18080 \
  --candidate-dir "${root_dir}" \
  --run-command-json '["./run.sh"]' \
  "$@"
