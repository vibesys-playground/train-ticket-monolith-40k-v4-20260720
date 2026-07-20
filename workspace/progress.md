# Progress

## Round 1 Plan

Active Major: **M1 Baseline and bottleneck map**.

Task: run the unmodified accuracy checker and the shared microservice benchmark against the current candidate, capture the benchmark JSON, then inspect per-operation latency, queue wait, protocol time, errors, and candidate logs to identify the dominant end-to-end tail-latency source. If the profiling evidence clearly points to one low-risk code change within the same round, implement only that change in `cmd/candidate/main.go`; otherwise leave code unchanged and record a concise diagnostic note in `progress.md` for the next round.

Pass criteria: the candidate still starts with `./run.sh`, binds `127.0.0.1:18080`, passes `uv run python accuracy_checker/checker.py --base-url http://localhost:18080`, and the benchmark completes with `valid=true`, zero request errors, and primary metric reported as end-to-end `requests_per_second`. The implementer must add a short progress entry naming the measured primary value, p95/p99 latency, and the hottest operation or mechanism observed. If a code change is made, it must not change the API contract in `CANDIDATE_CONTRACT.md` or introduce benchmark-sequence/client-identity special-casing in `cmd/candidate/main.go`.
## Round 1 — Orchestrator (plan)
- **reasoning**: `roadmap.md` was fresh, so I populated a 5-item Major arc and selected M1 for this round. The current candidate is already a raw Go monolith with static responses and custom TCP handling; before changing acceptor, parser, or write-path internals, this round should establish the measured zero-error baseline and identify whether the p95/p99 tail is driven by queueing, protocol time, a specific endpoint, or server lifecycle mechanics.

### Task
Run the unmodified accuracy checker and the shared microservice benchmark against the current candidate, capture the benchmark JSON, then inspect per-operation latency, queue wait, protocol time, errors, and candidate logs to identify the dominant end-to-end tail-latency source. If the profiling evidence clearly points to one low-risk code change within the same round, implement only that change in `cmd/candidate/main.go`; otherwise leave code unchanged and record a concise diagnostic note in `progress.md` for the next round. This serves Major M1: baseline and bottleneck map.

### Pass criteria
The candidate still starts with `./run.sh`, binds `127.0.0.1:18080`, passes `uv run python accuracy_checker/checker.py --base-url http://localhost:18080`, and the benchmark completes with `valid=true`, zero request errors, and primary metric reported as end-to-end `requests_per_second`. The implementer must add a short progress entry naming the measured primary value, p95/p99 latency, and the hottest operation or mechanism observed. If a code change is made, it must not change the API contract in `CANDIDATE_CONTRACT.md` or introduce benchmark-sequence/client-identity special-casing in `cmd/candidate/main.go`.

## Round 1 — Implementer diagnostic

- Accuracy checker: passed 17/17 using the bundled unmodified checker runner.
- Final benchmark JSON: `round1-final-benchmark.json`; `valid=true`, `failed_requests=0`, `primary_value=39940.33045235299` requests/s (`vibesys_score` same).
- Final latency: end-to-end p95 `75.4071879 ms`, p99 `98.13355680000002 ms`; queue-wait p99 `27.090018090000015 ms`; protocol-time p99 `87.41916976000002 ms`.
- Hottest operation by p99 was `prices` at `99.25949800000001 ms`, but all operations clustered within about 2.5 ms p99. The dominant tail mechanism is the uniform per-request HTTP/TCP protocol path under `session_policy = "new_per_request"`, not an endpoint-specific JSON response or application error; candidate logs were empty.
- I tested raising the connection worker cap from 2,048 to 4,096 in `cmd/candidate/main.go`, but it worsened p99 latency to about `349.484 ms` and load-generator queue-wait p99 to about `209.695 ms`, so I reverted it. No candidate code change is retained this round.
## Round 1 — Implementer (attempt 1)
- **expected_behavior**: ./run.sh starts the candidate on 127.0.0.1:18080, the checker passes all 17 checks, and the benchmark completes with valid=true, zero request errors, and requests_per_second reported as the primary metric.

### Summary
Ran the unmodified checker via the bundled runner, captured the valid benchmark summary in round1-final-benchmark.json, and appended the Round 1 diagnostic to progress.md. No cmd/candidate/main.go change is retained; a 4096-worker tuning experiment worsened tail latency and was reverted. Final benchmark: primary_value 39940.33045235299 requests/s, p95 75.4071879 ms, p99 98.13355680000002 ms, zero failed requests. Dominant tail source is uniform per-request HTTP/TCP protocol time; hottest operation by p99 was prices at 99.25949800000001 ms.

## Round 1 — Judge (attempt 1)
- **verdict**: fail

### Analysis
I reviewed the implementation as-is and did not modify source files. The candidate is a single Go process using immutable in-memory response data and a raw TCP HTTP path for the contracted GET routes. I did not find benchmark-sequence, client-identity, evaluator-output, or request-order special-casing in cmd/candidate/main.go. The service binds 127.0.0.1:18080, responds correctly to known routes, and returns a normal 404 for an unknown route. The required correctness run, ./accuracy_checker/run.sh with default flags, passed all 17 checks including welcome routes, list envelopes, required fields, non-empty seeded data, and referential integrity. However, the required benchmark does not complete successfully in this review environment. ./benchmark/run.sh --output-json /tmp/train-ticket-review-benchmark.json exited non-zero during warmup with: warmup trial 0 did not sustain offered load: 37409.16 < 38000.00 requests/s. I reran after the evaluator dependency was cached and got the same failure at 37300.28 < 38000.00 requests/s. I also stopped my manually started candidate and ran benchmark/run.sh from a clean state so the script started the candidate itself; it again exited non-zero during warmup at 36908.93 < 38000.00 requests/s. Because the benchmark exits before producing a valid result JSON, the pass criteria requiring the benchmark to complete with valid=true, zero request errors, and primary requests_per_second are not met, regardless of the checked-in round1-final-benchmark.json.

### Feedback
Fix the throughput/warmup stability issue so ./benchmark/run.sh completes successfully from a clean state under the 40,000 requests/s workload. The current implementation passes correctness, but the benchmark runner repeatedly exits non-zero before the measured trial because sustained warmup throughput is below the 38,000 requests/s minimum. Re-run the unmodified accuracy checker first, then the unmodified benchmark, and record the actual completed benchmark primary_value, p95/p99, and hottest operation/mechanism in progress.md.

