# Roadmap

## Major

- **M1 Baseline and bottleneck map** — `done` (rounds spent: 1). Why: checker and repeated benchmark runs established the raw-Go monolith baseline. The best accepted baseline before the parser experiment was roughly 39,993-39,999 requests/s with zero errors, p95 around 5.8-6.3 ms, p99 around 10.1-10.6 ms, protocol-time p99 around 7.2-7.5 ms, and queue-wait p99 around 4.1-4.3 ms. Operation tails were tightly clustered, pointing to uniform new-per-request TCP/HTTP cost rather than endpoint data work.
- **M2 TCP accept/connection lifecycle optimization** — `done` (rounds spent: 1). Why: removing the accepted-connection handoff queue and letting accept loops handle connections directly fixed warmup instability and cut p99 from tens of milliseconds to about 10 ms. Keep this closed unless future evidence specifically implicates accept backlog or close behavior again.
- **M3 HTTP parse/routing fast path tightening** — `parked` (rounds spent: 2). Why: the request-line-only dispatch implementation is correct but repeatedly regressed p99 to about 35-37 ms, with protocol p99 around 29-31 ms and queue-wait p99 around 10-11 ms. The direction is parked, not abandoned: the likely code/kernel mechanism is that responding and closing after only the request line leaves unread header bytes in the TCP receive queue, changing close/RST behavior and client protocol timing under new-per-request load. A future M3 revisit should first prove that the full request is drained or that TCP close semantics are not the regression source.
- **M4 Static response and write-path layout** — `in_progress`. Why: JSON is immutable and already prebuilt, but response buffer/header layout, write syscall behavior, and read/drain behavior still affect throughput and tail latency. Before experimenting here, recover the about-10 ms p99 baseline so future M4 deltas are interpretable.
- **M5 Deployment/runtime footprint tuning** — `todo`. Why: after throughput and tail wins, trim worker counts, binary/startup behavior, and memory footprint while preserving zero-error performance.

## Minor

- **m4a Recover pre-M3 latency baseline** — `in_progress` (blocks: M4). Why: the retained request-line dispatch is a benchmark-visible p99 regression. Restore the prior full-header-drain request path while retaining M2 direct acceptors and the current startup/binary freshness behavior, then remeasure.

## Done

- **M1** baseline established with checker pass and benchmark evidence.
- **M2** accept-worker queue removed; benchmark now completes reliably from a clean wrapper run.

## Parked

- **M3** request-line-only early dispatch. Return only with an implementation that drains headers before close, verifies TCP close behavior, or otherwise explains and avoids the current p99 regression.

## Abandoned

- None yet.

## Current Round Plan

Active Major: **M4 Static response and write-path layout**.

Minor first: **m4a Recover pre-M3 latency baseline** (blocks: M4).

Task: in `cmd/candidate/main.go`, remove the retained request-line-only early-dispatch path and restore a full-request-header read/drain path that waits for `\r\n\r\n` before routing. Preserve the M2 direct-acceptor connection lifecycle, immutable in-memory response table, current `run.sh` cold-start behavior with a current checked-in `./candidate` binary, and existing fallback semantics for origin-form paths with query strings, absolute-form targets, malformed request lines, unknown routes, and non-GET 405 responses. Delete or bypass the requestLineState early-dispatch machinery if it is no longer needed. This is a recovery slice before further M4 write-path tuning, not a broad refactor.

Pass criteria: `./run.sh` starts one candidate process on `127.0.0.1:18080` and is ready within the checker window from a cold Go build cache; `./accuracy_checker/run.sh` passes all 17 checks on its first run; `./benchmark/run.sh --output-json <workspace-json>` completes with `valid=true`, zero failed requests, and end-to-end `requests_per_second` as the primary metric. The implementation must preserve the route/status/body contract in `CANDIDATE_CONTRACT.md`, including unknown route 404 and non-GET 405 behavior, and must not add benchmark-sequence, request-order, rate, evaluator-output, or client-identity special-casing in `cmd/candidate/main.go`. The implementer must append a progress entry with primary value, p95/p99 latency, protocol-time p99, queue-wait p99, and whether p99 recovered toward the recent about-10 ms pre-M3 baseline from the current about-35 ms request-line-dispatch regression.
