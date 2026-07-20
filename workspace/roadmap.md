# Roadmap

## Major

- **M1 Baseline and bottleneck map** — `done` (rounds spent: 1). Why: checker and repeated benchmark runs now establish the current raw-Go monolith baseline at roughly 39,978-39,999 requests/s with zero errors and p99 near 10 ms in the accepted run; operation tails are tightly clustered, pointing to uniform new-per-request protocol/queue cost rather than endpoint-specific data work.
- **M2 TCP accept/connection lifecycle optimization** — `done` (rounds spent: 1). Why: removing the accepted-connection handoff queue and letting accept loops handle connections directly fixed warmup instability and cut p99 from tens of milliseconds to about 10 ms. Keep this closed unless future evidence specifically implicates accept backlog or close behavior again.
- **M3 HTTP parse/routing fast path tightening** — `in_progress` (rounds spent: 1). Why: all hot routes are fixed GET paths and current code still waits for the full HTTP header terminator before dispatching, then scans the buffered request. Dispatching from the request line should reduce per-request protocol work and may shave p95/p99 under 4096 in-flight connections.
- **M4 Static response and write-path layout** — `todo`. Why: JSON is immutable and already prebuilt, but response buffer sizing, headers, syscall behavior, and data layout may still affect throughput and tail latency.
- **M5 Deployment/runtime footprint tuning** — `todo`. Why: after throughput and tail wins, trim worker counts, binary/startup behavior, and memory footprint while preserving zero-error performance.

## Minor

- None yet.

## Done

- **M1** baseline established with checker pass and benchmark evidence.
- **M2** accept-worker queue removed; benchmark now completes reliably from a clean wrapper run.

## Parked

- None yet.

## Abandoned

- None yet.

## Current Round Plan

Active Major: **M3 HTTP parse/routing fast path tightening**.

Task: in `cmd/candidate/main.go`, replace the hot-path read loop that waits for `\r\n\r\n` with a generic request-line dispatch path: read only until the method, target, and following space are available, route origin-form `GET` requests directly through the existing fixed-path response table, and keep the existing fallback behavior for non-GET methods, absolute-form targets, query strings, malformed request lines, unknown paths, 404, and 405 responses. This must be a real HTTP request-line parser for the contracted API, not a benchmark sequence or client identity shortcut.

Pass criteria: `./run.sh` starts one candidate process on `127.0.0.1:18080`; `./accuracy_checker/run.sh` passes all 17 checks; `./benchmark/run.sh --output-json <workspace-json>` completes with `valid=true`, zero failed requests, and end-to-end `requests_per_second` as the primary metric. The implementation must preserve the route/status/body contract in `CANDIDATE_CONTRACT.md`, including unknown route 404 and non-GET 405 behavior, and must not add benchmark-sequence, request-order, rate, or client-identity special-casing in `cmd/candidate/main.go`. The implementer must append a progress entry with primary value, p95/p99 latency, protocol-time p99, queue-wait p99, and whether the request-line dispatch improved or regressed p99 versus the recent about-10 ms baseline.
