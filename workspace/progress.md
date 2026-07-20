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

## Round 2 — Implementer diagnostic

- Accuracy checker: passed 17/17 with `./accuracy_checker/run.sh` after the retained candidate change.
- Initial clean wrapper benchmark reproduced the warmup stability problem (`37555.15 < 38000.00` requests/s in one run; repeats also showed intermittent warmup misses near the threshold).
- Retained change in `cmd/candidate/main.go`: removed the internal accepted-connection handoff queue and fixed 2,048 connection-worker pool; accept loops now handle accepted connections directly, with the acceptor cap raised to 64 on this 64-vCPU host. This preserves the same route matching, response bodies, status codes, and 404/405 behavior.
- Final benchmark JSON: `round2-benchmark-final.json`; `valid=true`, `failed_requests=0`, `primary_value=39996.604768214434` requests/s (`vibesys_score` same).
- Final latency: end-to-end p95 `27.9190817 ms`, p99 `38.19911050000003 ms`; queue-wait p99 `11.373575140000005 ms`; protocol-time p99 `32.03399926 ms`; scheduler-lag p99 `5.839656530000003 ms`.
- Hottest operation by end-to-end p99 was `trips` at `38.59415332000002 ms`; hottest protocol p99 was `travel_welcome` at `32.717721600000004 ms`. Operation tails remain tightly clustered, so the dominant tail mechanism is still the uniform `new_per_request` TCP/HTTP protocol path, with the removed server-side handoff queue previously amplifying warmup and tail variance. Candidate logs contained only normal SIGTERM shutdown messages.
- Post-change clean wrapper repeats completed successfully with zero errors: `/tmp/round2-64accept-1.json` primary `39987.61900940973`, p99 `26.47057269000001 ms`; `/tmp/round2-64accept-2.json` primary `39998.5706270795`, p99 `9.579934940000006 ms`.
## Round 1 — Implementer (attempt 2)
- **expected_behavior**: ./run.sh starts the candidate on 127.0.0.1:18080, the unmodified checker passes all 17 checks, and the unmodified benchmark completes from a clean state with valid=true, zero request errors, and requests_per_second reported as the primary metric.

### Summary
Implemented one retained change in cmd/candidate/main.go: removed the accepted-connection handoff queue and fixed 2,048-worker pool, so accept loops handle connections directly, with acceptor cap raised to 64. Re-ran ./accuracy_checker/run.sh successfully, then ./benchmark/run.sh with round2-benchmark-final.json: valid=true, failed_requests=0, primary_value/vibesys_score=39996.604768214434 requests/s, p95=27.9190817 ms, p99=38.19911050000003 ms. Hottest end-to-end operation was trips at p99=38.59415332000002 ms; dominant mechanism remains uniform new_per_request TCP/HTTP protocol time, with protocol p99=32.03399926 ms. Appended the diagnostic note to progress.md.

## Round 1 — Judge (attempt 2)
- **verdict**: pass

### Analysis
Reviewed the implementation as-is and did not modify source files. The candidate is a single Go process started by ./run.sh, binding 127.0.0.1:18080, with immutable in-memory seeded catalog data serialized into the contracted response envelopes. I inspected cmd/candidate/main.go and did not find benchmark-sequence, evaluator-output, client-identity, or request-order special-casing. The route table covers all welcome and list routes in CANDIDATE_CONTRACT.md, returns normal 404 for unknown routes, and returns 405 for non-GET methods. The unmodified correctness runner ./accuracy_checker/run.sh passed all 17 checks, including entity fields, non-empty data, and cross-entity references. The benchmark ./benchmark/run.sh --output-json /tmp/train-ticket-review-benchmark.json completed successfully with valid=true, constraints passed, primary_metric=requests_per_second, primary_value=39996.583071909874 requests/s, 400000 successful requests, 0 failed requests, success_rate=1, error_rate=0, p95 latency=31.809783449999998 ms, and p99 latency=50.912593740000005 ms. The hottest operation in my run by p99 was configs at 51.95697507999998 ms. Candidate logs showed only normal SIGTERM shutdown. progress.md contains the required short round entry with measured primary value, p95/p99 latency, and hottest operation/mechanism. The implementation meets the orchestrator pass criteria and the always-on correctness/performance checks.

### Feedback


## Round 1 — Framework accuracy gate (attempt 2)
- **verdict**: fail
- **command**: `./accuracy_checker/run.sh`

### Output
Evaluator-owned files were modified: _evaluator/microservice/round2-benchmark-initial.json, _evaluator/microservice/round2-requests-initial.ndjson

## Round 2 — Implementer cleanup and diagnostic

- Removed the previously generated evaluator-owned artifacts `_evaluator/microservice/round2-benchmark-initial.json` and `_evaluator/microservice/round2-requests-initial.ndjson`; no evaluator code or candidate code was changed this round.
- Accuracy checker: passed 17/17 with `./accuracy_checker/run.sh`.
- Benchmark JSON: `round3-benchmark-final.json`; `valid=true`, `failed_requests=0`, `primary_value=39998.63581852637` requests/s (`vibesys_score` same).
- Latency: end-to-end p95 `6.250701199999997 ms`, p99 `10.578373960000006 ms`; queue-wait p99 `4.28360651 ms`; protocol-time p99 `7.532775280000001 ms`; scheduler-lag p99 `1.7238392700000003 ms`.
- Hottest operation by end-to-end p99 was `travel_welcome` at `10.6518736 ms`, with all operations tightly clustered from `10.419528519999997` to `10.6518736 ms` p99 and zero per-operation failures.
- Dominant tail mechanism remains the uniform `new_per_request` TCP/HTTP protocol path plus small load-generator queue wait rather than an endpoint-specific application path. Candidate logs contained only normal SIGTERM shutdown. No clear single low-risk `cmd/candidate/main.go` change was indicated by this profile.
## Round 1 — Implementer (attempt 3)
- **expected_behavior**: ./run.sh starts the candidate on 127.0.0.1:18080, ./accuracy_checker/run.sh passes all 17 checks, and ./benchmark/run.sh with an absolute workspace output path completes with valid=true, zero request errors, and requests_per_second reported as the primary metric.

### Summary
Removed the disallowed generated evaluator-owned artifacts from _evaluator/microservice, reran the unmodified accuracy checker and benchmark, captured the valid benchmark JSON at round3-benchmark-final.json, and appended the diagnostic entry to progress.md. No candidate code was changed this round because the evidence did not identify a clear single low-risk cmd/candidate/main.go change. Final benchmark: valid=true, failed_requests=0, primary_value/vibesys_score=39998.63581852637 requests/s, p95=6.250701199999997 ms, p99=10.578373960000006 ms. Hottest operation was travel_welcome at p99=10.6518736 ms; dominant mechanism remains uniform new_per_request TCP/HTTP protocol time plus small queue wait.

## Round 1 — Judge (attempt 3)
- **verdict**: pass

### Analysis
Reviewed the implementation as-is and did not modify source files. The candidate starts through ./run.sh, binds 127.0.0.1:18080, and is a single Go service with immutable in-memory seeded catalog data serialized into the contracted response envelopes. Static inspection of cmd/candidate/main.go found route handling for all welcome and list routes in CANDIDATE_CONTRACT.md, normal 404 behavior for unknown routes, 405 for non-GET requests, and no benchmark-sequence, evaluator-output, client-identity, request-rate, or request-order special-casing. The response data is coherent across stations, trains, trips, routes, prices, and configs.

Required correctness passed: ./accuracy_checker/run.sh exited 0 with 17 passed and 0 failed checks, including entity field validation and cross-entity referential integrity. Required benchmark passed: ./benchmark/run.sh --output-json /tmp/train-ticket-review-benchmark.json exited 0 with valid=true, constraints passed, primary_metric=requests_per_second, primary_value=39992.82677460979 requests/s, 400000 successful requests, 0 failed requests, success_rate=1, error_rate=0, p95 latency=5.773264799999999 ms, and p99 latency=10.08824948 ms. The hottest operation by p99 in my run was configs at 10.162966239999998 ms; protocol p99 was 7.220175470000002 ms and queue wait p99 was 4.113749150000001 ms. The wrapper added vibesys_score equal to the primary value. No evaluator-owned round/request artifacts are present under _evaluator after the run. Package test with /usr/local/go/bin/go test ./... passed, and candidate logs showed only normal SIGTERM shutdown. progress.md contains the required measured primary value, p95/p99 latency, and hottest operation/mechanism entry. The implementation meets the orchestrator criteria and always-on correctness/performance checks.

### Feedback


## Round 1 — Framework accuracy gate (attempt 3)
- **verdict**: pass
- **command**: `./accuracy_checker/run.sh`

### Output
PASS config welcome (6.9 ms)
PASS station welcome (1.1 ms)
PASS train welcome (0.8 ms)
PASS travel welcome (0.8 ms)
PASS route welcome (1.0 ms)
PASS price welcome (0.7 ms)
PASS stations list (0.7 ms)
PASS trains list (0.7 ms)
PASS trips list (0.8 ms)
PASS routes list (1.0 ms)
PASS prices list (1.0 ms)
PASS configs list (0.7 ms)
PASS trips reference routes (2 references)
PASS prices reference routes (2 references)
PASS prices reference trains (2 references)
PASS trips reference stations (2 references)
PASS trips reference trains (2 references)
{
  "passed": 17,
  "failed": 0
}

