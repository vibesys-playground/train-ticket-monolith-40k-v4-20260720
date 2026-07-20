# Roadmap

## Major

- **M1 Baseline and bottleneck map** — `in_progress` (rounds spent: 1). Why: first round must establish checker/benchmark/profiler evidence for the current raw-Go monolith before choosing deeper structural changes; headline score and p95/p99 by operation will determine the next lever.
- **M2 TCP accept/connection lifecycle optimization** — `todo`. Why: workload uses `new_per_request` at 40k requests/s, so accept backlog behavior, worker handoff, socket options, and close path are likely to dominate tail latency.
- **M3 HTTP parse/routing fast path tightening** — `todo`. Why: all hot routes are fixed GET paths; reducing per-request scans and fallback parsing can lower CPU per completed request and p95 under 4096 in-flight connections.
- **M4 Static response and write-path layout** — `todo`. Why: JSON is immutable and already prebuilt, but response buffer sizing, headers, syscall behavior, and data layout may still affect throughput and tail latency.
- **M5 Deployment/runtime footprint tuning** — `todo`. Why: after throughput and tail wins, trim worker counts, binary/startup behavior, and memory footprint while preserving zero-error performance.

## Minor

- None yet.

## Done

- None yet.

## Parked

- None yet.

## Abandoned

- None yet.

## Current Round Plan

Active Major: **M1 Baseline and bottleneck map**.

Task: run the unmodified accuracy checker and the shared microservice benchmark against the current candidate, capture the benchmark JSON, then inspect per-operation latency, queue wait, protocol time, errors, and candidate logs to identify the dominant end-to-end tail-latency source. If the profiling evidence clearly points to one low-risk code change within the same round, implement only that change in `cmd/candidate/main.go`; otherwise leave code unchanged and record a concise diagnostic note in `progress.md` for the next round.

Pass criteria: the candidate still starts with `./run.sh`, binds `127.0.0.1:18080`, passes `uv run python accuracy_checker/checker.py --base-url http://localhost:18080`, and the benchmark completes with `valid=true`, zero request errors, and primary metric reported as end-to-end `requests_per_second`. The implementer must add a short progress entry naming the measured primary value, p95/p99 latency, and the hottest operation or mechanism observed. If a code change is made, it must not change the API contract in `CANDIDATE_CONTRACT.md` or introduce benchmark-sequence/client-identity special-casing in `cmd/candidate/main.go`.
