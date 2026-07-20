#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

candidate_is_current() {
  [[ -x ./candidate ]] || return 1
  [[ ./candidate -nt go.mod ]] || return 1
  while IFS= read -r src; do
    [[ ./candidate -nt "$src" ]] || return 1
  done < <(find cmd/candidate -type f -name '*.go' -print)
}

if candidate_is_current; then
  exec ./candidate
fi

if [[ -n "${GO:-}" ]]; then
  go_bin="$GO"
elif command -v go >/dev/null 2>&1; then
  go_bin="$(command -v go)"
elif [[ -x /usr/local/go/bin/go ]]; then
  go_bin="/usr/local/go/bin/go"
else
  echo "go executable not found" >&2
  exit 127
fi

tmp_root="${TMPDIR:-/tmp}/train-ticket-candidate-${UID:-user}"
mkdir -p "$tmp_root"
bin="${tmp_root}/candidate"
"$go_bin" build -buildvcs=false -trimpath -ldflags="-s -w" -o "$bin" ./cmd/candidate
exec "$bin"
