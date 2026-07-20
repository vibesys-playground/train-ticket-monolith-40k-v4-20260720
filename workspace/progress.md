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

## Round 1 — Framework benchmark (attempt 3)
- **verdict**: pass
- **command**: `./benchmark/run.sh`
- **vibesys_score**: 39977.72733270208

### Output
3,
            "p99": 7.28259192,
            "p999": 10.814834528000057,
            "max": 15.587017
          }
        },
        "prices": {
          "requests": 50076,
          "successes": 50076,
          "failures": 0,
          "latency_ms": {
            "count": 50076,
            "mean": 0.976442727274545,
            "p50": 0.331474,
            "p90": 2.306649,
            "p95": 6.14546,
            "p99": 10.16175725,
            "p999": 13.219045900000065,
            "max": 16.08292
          },
          "queue_wait_ms": {
            "count": 50076,
            "mean": 0.167065945702532,
            "p50": 0.01054,
            "p90": 0.0358985,
            "p95": 0.92309925,
            "p99": 4.3386995,
            "p999": 5.705584325000008,
            "max": 6.614157
          },
          "protocol_time_ms": {
            "count": 50076,
            "mean": 0.7873792706685844,
            "p50": 0.318612,
            "p90": 1.957418,
            "p95": 4.27145525,
            "p99": 7.32575675,
            "p999": 11.441073050000096,
            "max": 15.860198
          }
        },
        "routes": {
          "requests": 49799,
          "successes": 49799,
          "failures": 0,
          "latency_ms": {
            "count": 49799,
            "mean": 0.9807743671961274,
            "p50": 0.331739,
            "p90": 2.3688024000000065,
            "p95": 6.1549681,
            "p99": 10.050425339999991,
            "p999": 12.98009857200002,
            "max": 15.73346
          },
          "queue_wait_ms": {
            "count": 49799,
            "mean": 0.1705996373822768,
            "p50": 0.010579,
            "p90": 0.03710640000000014,
            "p95": 1.0121688999999994,
            "p99": 4.346319299999987,
            "p999": 5.672739784000012,
            "max": 6.529481
          },
          "protocol_time_ms": {
            "count": 49799,
            "mean": 0.7874441846824248,
            "p50": 0.3188,
            "p90": 1.9950920000000008,
            "p95": 4.2667959,
            "p99": 7.228796839999992,
            "p999": 10.721673260000008,
            "max": 15.476679
          }
        },
        "stations": {
          "requests": 75131,
          "successes": 75131,
          "failures": 0,
          "latency_ms": {
            "count": 75131,
            "mean": 0.9670996608324111,
            "p50": 0.331439,
            "p90": 2.264493,
            "p95": 6.0852065,
            "p99": 10.043970299999998,
            "p999": 13.030527700000077,
            "max": 15.684454
          },
          "queue_wait_ms": {
            "count": 75131,
            "mean": 0.1647587077903932,
            "p50": 0.010501,
            "p90": 0.034692,
            "p95": 0.948952,
            "p99": 4.2373559999999975,
            "p999": 5.6829090100000474,
            "max": 6.484197
          },
          "protocol_time_ms": {
            "count": 75131,
            "mean": 0.7804326379656868,
            "p50": 0.318476,
            "p90": 1.915432,
            "p95": 4.2382595,
            "p99": 7.2307978999999865,
            "p999": 11.163343520000002,
            "max": 15.477958
          }
        },
        "trains": {
          "requests": 75015,
          "successes": 75015,
          "failures": 0,
          "latency_ms": {
            "count": 75015,
            "mean": 0.985428355795509,
            "p50": 0.330961,
            "p90": 2.4693650000000025,
            "p95": 6.1397969,
            "p99": 10.15665222,
            "p999": 12.848329428000058,
            "max": 16.698234
          },
          "queue_wait_ms": {
            "count": 75015,
            "mean": 0.16730393607945054,
            "p50": 0.010503,
            "p90": 0.037500400000000024,
            "p95": 0.9662614000000017,
            "p99": 4.3071268800000055,
            "p999": 5.666489058000002,
            "max": 8.10575
          },
          "protocol_time_ms": {
            "count": 75015,
            "mean": 0.7957129717256575,
            "p50": 0.318063,
            "p90": 2.0592710000000083,
            "p95": 4.3321851,
            "p99": 7.343207040000002,
            "p999": 11.062211496000101,
            "max": 16.678722
          }
        },
        "travel_welcome": {
          "requests": 25197,
          "successes": 25197,
          "failures": 0,
          "latency_ms": {
            "count": 25197,
            "mean": 0.9614169883716288,
            "p50": 0.331822,
            "p90": 2.237636200000001,
            "p95": 5.942527799999984,
            "p99": 10.233859560000004,
            "p999": 12.731142616000094,
            "max": 15.243017
          },
          "queue_wait_ms": {
            "count": 25197,
            "mean": 0.16349433881017575,
            "p50": 0.010492,
            "p90": 0.035376000000000046,
            "p95": 0.9145283999999977,
            "p99": 4.2296628,
            "p999": 5.6105492480000105,
            "max": 6.352166
          },
          "protocol_time_ms": {
            "count": 25197,
            "mean": 0.7779385081954245,
            "p50": 0.318665,
            "p90": 1.8420548000000008,
            "p95": 4.241673399999997,
            "p99": 7.2118059200000015,
            "p999": 11.14649699200003,
            "max": 15.183098
          }
        },
        "trips": {
          "requests": 99629,
          "successes": 99629,
          "failures": 0,
          "latency_ms": {
            "count": 99629,
            "mean": 0.9859419759307018,
            "p50": 0.33117,
            "p90": 2.4245083999999997,
            "p95": 6.199634599999997,
            "p99": 10.17208064,
            "p999": 13.186547620000015,
            "max": 18.353056
          },
          "queue_wait_ms": {
            "count": 99629,
            "mean": 0.17152872329341837,
            "p50": 0.010556,
            "p90": 0.037796399999999994,
            "p95": 1.024293799999985,
            "p99": 4.331866160000001,
            "p999": 5.712701020000001,
            "max": 6.676463
          },
          "protocol_time_ms": {
            "count": 99629,
            "mean": 0.7918207403165785,
            "p50": 0.318241,
            "p90": 2.0524162,
            "p95": 4.270787799999999,
            "p99": 7.27223412,
            "p999": 11.172392572000028,
            "max": 16.554859
          }
        }
      },
      "load_generator": {
        "target_rate": 40000,
        "offered_rate": 39998.41666271791,
        "min_offered_rate": 38000,
        "submitted_requests": 400000,
        "max_queue_depth": 0,
        "scheduler_lag_ms": {
          "count": 400000,
          "mean": 0.07674746357249987,
          "p50": 0.007504,
          "p90": 0.027449,
          "p95": 0.3228724999999997,
          "p99": 1.9388754000000012,
          "p999": 4.165961557000169,
          "max": 5.71727
        },
        "sustained": true
      }
    }
  ],
  "aggregate": {
    "trials": 1,
    "median": 39977.72733270208,
    "mad": 0,
    "iqr": 0
  },
  "constraints": {
    "passed": true,
    "max_error_rate": 0
  },
  "vibesys_score": 39977.72733270208
}

__VIBESYS_FRAMEWORK_BENCHMARK_JSON_END__

[stderr] workload=train-ticket-read-only-monolith-40k application=declarative model=open_loop rate=40000.00 duration=10.00s warmup=2.00s concurrency=4096 repetitions=1 seed=1
[stderr] target=station protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=train protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=travel protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=route protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=price protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=config protocol=http address=http://localhost:18080 session_policy=new_per_request

## Round 2 — Orchestrator (pre-round)
- **need_profile**: False
- **profile_focus**: 
- **reasoning**: A recent valid benchmark/profile after the retained connection-handling change is still applicable: p99 is about 10 ms with zero errors, and it identifies uniform new-per-request TCP/HTTP protocol time plus small load-generator queue wait rather than an endpoint-specific bottleneck. No subsequent candidate changes invalidate that evidence, so the next planning step can proceed from the existing measurements and code inspection.

## Round 2 Plan

Active Major: **M3 HTTP parse/routing fast path tightening**.

Task: in `cmd/candidate/main.go`, replace the hot-path read loop that waits for `\r\n\r\n` with a generic request-line dispatch path: read only until the method, target, and following space are available, route origin-form `GET` requests directly through the existing fixed-path response table, and keep the existing fallback behavior for non-GET methods, absolute-form targets, query strings, malformed request lines, unknown paths, 404, and 405 responses. This must be a real HTTP request-line parser for the contracted API, not a benchmark sequence or client identity shortcut.

Pass criteria: `./run.sh` starts one candidate process on `127.0.0.1:18080`; `./accuracy_checker/run.sh` passes all 17 checks; `./benchmark/run.sh --output-json <workspace-json>` completes with `valid=true`, zero failed requests, and end-to-end `requests_per_second` as the primary metric. The implementation must preserve the route/status/body contract in `CANDIDATE_CONTRACT.md`, including unknown route 404 and non-GET 405 behavior, and must not add benchmark-sequence, request-order, rate, or client-identity special-casing in `cmd/candidate/main.go`. The implementer must append a progress entry with primary value, p95/p99 latency, protocol-time p99, queue-wait p99, and whether the request-line dispatch improved or regressed p99 versus the recent about-10 ms baseline.

Reasoning: M1 is now done and M2's direct-acceptor change solved the warmup instability. The remaining measured tail is tightly clustered across endpoints and dominated by the uniform new-per-request HTTP/TCP path, while the current implementation still reads through the complete header terminator before routing fixed GET paths. A request-line-only parser is the next narrow M3 slice because it attacks protocol-time p99 without changing data state, response JSON, or deployment shape.
## Round 2 — Orchestrator (plan)
- **reasoning**: M1 is done and M2's direct-acceptor change solved the warmup instability. The remaining measured tail is tightly clustered across endpoints and dominated by the uniform new-per-request HTTP/TCP path, while the current implementation still reads through the complete header terminator before routing fixed GET paths. A request-line-only parser is the next narrow M3 slice because it attacks protocol-time p99 without changing data state, response JSON, or deployment shape.

### Task
Active Major: M3 HTTP parse/routing fast path tightening. In `cmd/candidate/main.go`, replace the hot-path read loop that waits for `\r\n\r\n` with a generic request-line dispatch path: read only until the method, target, and following space are available, route origin-form `GET` requests directly through the existing fixed-path response table, and keep the existing fallback behavior for non-GET methods, absolute-form targets, query strings, malformed request lines, unknown paths, 404, and 405 responses. This must be a real HTTP request-line parser for the contracted API, not a benchmark sequence or client identity shortcut.

### Pass criteria
`./run.sh` starts one candidate process on `127.0.0.1:18080`; `./accuracy_checker/run.sh` passes all 17 checks; `./benchmark/run.sh --output-json <workspace-json>` completes with `valid=true`, zero failed requests, and end-to-end `requests_per_second` as the primary metric. The implementation must preserve the route/status/body contract in `CANDIDATE_CONTRACT.md`, including unknown route 404 and non-GET 405 behavior, and must not add benchmark-sequence, request-order, rate, or client-identity special-casing in `cmd/candidate/main.go`. The implementer must append a progress entry with primary value, p95/p99 latency, protocol-time p99, queue-wait p99, and whether the request-line dispatch improved or regressed p99 versus the recent about-10 ms baseline.

## Round 4 — Implementer request-line dispatch

- Retained change in `cmd/candidate/main.go`: replaced the hot-path read loop that waited for `\r\n\r\n` with a request-line parser that stops after the method, target, and following space are available, then dispatches `GET` origin-form targets without query strings directly through the fixed path response table.
- Fallback semantics were preserved: non-GET returns 405, absolute-form known targets route through the existing path extraction fallback, query-string known targets still route after query stripping, unknown routes return 404, and malformed request lines return 404. Manual checks covered query 200, absolute-form 200, unknown 404, POST 405, and malformed-line 404.
- Accuracy checker: passed 17/17 with `./accuracy_checker/run.sh` after the retained candidate change.
- Final benchmark JSON: `round4-request-line-dispatch-benchmark.json`; `valid=true`, `failed_requests=0`, `primary_value=39975.88448372378` requests/s (`vibesys_score` same).
- Final latency: end-to-end p95 `26.272087449999997 ms`, p99 `35.87865720000007 ms`; protocol-time p99 `30.159581350000007 ms`; queue-wait p99 `10.776540250000002 ms`; scheduler-lag p99 `4.82156341 ms`.
- Hottest operation by end-to-end p99 was `travel_welcome` at `36.36970680000001 ms`; operation tails remained tightly clustered, so the dominant tail mechanism is still uniform `new_per_request` HTTP/TCP protocol time rather than endpoint-specific response generation.
- Request-line dispatch regressed p99 versus the recent about-10 ms baseline in this environment. A clean repeat also completed with zero failures (`round4-request-line-dispatch-benchmark-repeat.json`, primary `39955.39281256585`, p99 `36.90811904000002 ms`, protocol p99 `31.466345840000006 ms`, queue-wait p99 `10.765888700000003 ms`), confirming the regression was not a one-off failed run.
## Round 2 — Implementer (attempt 1)
- **expected_behavior**: ./run.sh starts the candidate on 127.0.0.1:18080. Contracted GET routes return their existing 200 responses, known query-string and absolute-form targets still resolve correctly, unknown routes return 404, non-GET methods return 405, malformed request lines return 404, and the benchmark completes with valid=true and zero failed requests.

### Summary
Implemented request-line dispatch in cmd/candidate/main.go: the raw TCP handler now reads only until the method, target, and following space are available, dispatches origin-form GET targets without query strings through the fixed response table, and preserves fallback semantics for query strings, absolute-form targets, non-GET 405, unknown 404, and malformed-line 404. Verified go test ./..., ./accuracy_checker/run.sh passed 17/17, and ./benchmark/run.sh produced round4-request-line-dispatch-benchmark.json with valid=true, failed_requests=0, primary_value=39975.88448372378 rps, p95=26.272087449999997 ms, p99=35.87865720000007 ms, protocol p99=30.159581350000007 ms, queue-wait p99=10.776540250000002 ms. Appended the required progress entry noting this p99 regressed versus the recent about-10 ms baseline.

## Round 2 — Judge (attempt 1)
- **verdict**: fail

### Analysis
I reviewed the implementation as-is and did not modify source files. Static inspection of cmd/candidate/main.go shows a single Go service with immutable in-memory seeded data, fixed route dispatch for every welcome/list route in CANDIDATE_CONTRACT.md, 404 behavior for unknown routes, 405 behavior for non-GET methods, and no benchmark-sequence, request-order, rate, evaluator-output, or client-identity special-casing. Manual checks confirmed unknown route 404, POST 405, and query-string routing for a known route. The response data remains coherent for the checker’s entity and referential-integrity requirements, and progress.md contains the required request-line-dispatch entry including primary value, p95/p99, protocol-time p99, queue-wait p99, and that p99 regressed versus the recent about-10 ms baseline. However, the required default correctness command did not pass on the first run from this review state: ./accuracy_checker/run.sh exited non-zero with "candidate did not become ready on port 18080". The root cause is that the checked-in ./candidate binary is older than cmd/candidate/main.go, so run.sh rebuilds instead of execing the binary; with a cold Go build cache, startup exceeds the checker’s 5-second readiness window. I verified this is reproducible with a clean GOCACHE, also failing with the same readiness timeout. After the Go cache was warmed, ./accuracy_checker/run.sh passed all 17 checks, and ./benchmark/run.sh --output-json /tmp/train-ticket-review-benchmark.json completed with valid=true, constraints passed, primary_metric=requests_per_second, primary_value=39957.08534314397 requests/s, 400000 successful requests, 0 failed requests, success_rate=1, error_rate=0, p95 latency=30.1302237 ms, p99 latency=52.98757192000002 ms, protocol-time p99=47.73715123000001 ms, and queue-wait p99=11.82753766 ms. /usr/local/go/bin/go test ./... also passed. Because the default accuracy checker exited non-zero and the candidate is not reliably ready within the required window from a cold state, the round fails despite subsequent warmed-cache correctness and benchmark success.

### Feedback
Make ./run.sh reliably start a ready candidate within the checker’s 5-second window from a cold environment. Do not rely on an already-warmed Go build cache; either ensure the checked-in ./candidate binary is current with cmd/candidate/main.go or adjust the startup/build path so the default ./accuracy_checker/run.sh passes on its first run. After fixing startup, rerun the unmodified checker first and then the unmodified benchmark. Also re-evaluate the retained request-line-dispatch change, since both the implementer’s entry and my benchmark show p99 latency regressed substantially versus the recent about-10 ms baseline.

## Round 5 — Implementer request-line dispatch startup fix

- Rebuilt the checked-in `./candidate` binary from `cmd/candidate/main.go`; it is now newer than `go.mod` and the candidate Go source, so `./run.sh` execs it directly instead of doing a cold Go build inside the checker readiness window.
- Retained and tightened the request-line dispatch path in `cmd/candidate/main.go`: the hot path now parses the request line in one pass while reading only until method, target, and the following space are available, then routes origin-form `GET` targets without query strings directly through the fixed response table. Fallback behavior remains: known query-string and absolute-form targets route through path extraction, unknown targets return 404, non-GET methods return 405, and malformed request lines return 404.
- Manual fallback checks covered query 200, absolute-form 200, unknown 404, POST 405, and malformed-line 404.
- Verification: `/usr/local/go/bin/go test ./...` passed; `./accuracy_checker/run.sh` passed 17/17.
- Final benchmark JSON: `round5-request-line-dispatch-final.json`; `valid=true`, `failed_requests=0`, `primary_value=39988.95604206729` requests/s (`vibesys_score` same).
- Final latency: end-to-end p95 `25.303023899999992 ms`, p99 `35.39302032000003 ms`; protocol-time p99 `29.182160970000012 ms`; queue-wait p99 `11.009141730000005 ms`; scheduler-lag p99 `4.689674450000001 ms`.
- Hottest operation by end-to-end p99 was `stations` at `36.201316899999966 ms`; operation tails remain tightly clustered, so the dominant mechanism is still uniform `new_per_request` HTTP/TCP protocol time plus load-generator queue wait rather than endpoint-specific response generation.
- Re-evaluation: request-line dispatch still regresses p99 versus the recent about-10 ms baseline in this environment. A 128-acceptor tuning trial (`round5-request-line-dispatch-128acceptors.json`) also completed valid with zero failures but worsened p99 to `36.99940664000004 ms`, so that tuning was reverted.
## Round 2 — Implementer (attempt 2)
- **expected_behavior**: ./run.sh execs the current checked-in candidate binary and binds 127.0.0.1:18080 within the checker readiness window. Contracted GET routes return their existing 200 responses, known query-string and absolute-form targets still resolve correctly, unknown routes return 404, non-GET methods return 405, malformed request lines return 404, and the benchmark completes with valid=true and zero failed requests.

### Summary
Rebuilt the checked-in ./candidate binary so ./run.sh starts without a cold Go build, and tightened cmd/candidate/main.go to parse the HTTP request line in one pass, dispatching origin-form GET paths through the fixed response table while preserving query/absolute-form fallback, malformed 404, unknown 404, and non-GET 405 behavior. Verified /usr/local/go/bin/go test ./..., manual fallback checks, ./accuracy_checker/run.sh passing 17/17, and ./benchmark/run.sh --output-json round5-request-line-dispatch-final.json with valid=true, failed_requests=0, primary_value=39988.95604206729 rps, p95=25.303023899999992 ms, p99=35.39302032000003 ms, protocol p99=29.182160970000012 ms, queue-wait p99=11.009141730000005 ms. Appended the required progress.md entry, including that request-line dispatch still regresses p99 versus the recent about-10 ms baseline.

## Round 2 — Judge (attempt 2)
- **verdict**: pass

### Analysis
Reviewed the implementation as-is without modifying source files. cmd/candidate/main.go implements a single Go process with immutable in-memory Train Ticket catalog data, covers all welcome and list routes in CANDIDATE_CONTRACT.md, returns coherent JSON envelopes for list endpoints, and has no benchmark-sequence, request-order, rate, evaluator-output, or client-identity special-casing. run.sh can exec the checked-in candidate binary directly because it is newer than go.mod and cmd/candidate/main.go. Manual HTTP checks confirmed unknown route 404, POST to a known route 405 with Allow: GET, and query-string routing for a known route. ./accuracy_checker/run.sh passed all 17 checks. ./benchmark/run.sh --output-json /tmp/train-ticket-review-benchmark-r6.json completed successfully with valid=true, constraints passed, primary_metric=requests_per_second, primary_value=39934.28965984145 requests/s, 400000 successful requests, 0 failed requests, success_rate=1, error_rate=0, p95=26.057483149999996 ms, p99=35.82493458000001 ms, protocol-time p99=29.567467720000028 ms, and queue-wait p99=10.73677817000001 ms. The hottest operation by p99 in my run was prices at 35.888479249999996 ms. /usr/local/go/bin/go test ./... passed; plain go was not on PATH, but the repository scripts also use the /usr/local fallback. No evaluator-owned round/request artifacts were present under _evaluator after the run. progress.md contains the required request-line dispatch entry with primary value, p95/p99, protocol p99, queue-wait p99, and notes that p99 regressed versus the recent about-10 ms baseline. The latency regression is a secondary performance concern, but the explicit pass criteria and always-on checks are satisfied.

### Feedback


## Round 2 — Framework accuracy gate (attempt 2)
- **verdict**: pass
- **command**: `./accuracy_checker/run.sh`

### Output
PASS config welcome (9.2 ms)
PASS station welcome (1.3 ms)
PASS train welcome (1.0 ms)
PASS travel welcome (1.1 ms)
PASS route welcome (1.0 ms)
PASS price welcome (1.1 ms)
PASS stations list (1.4 ms)
PASS trains list (1.0 ms)
PASS trips list (0.8 ms)
PASS routes list (0.7 ms)
PASS prices list (0.8 ms)
PASS configs list (0.9 ms)
PASS trips reference routes (2 references)
PASS prices reference routes (2 references)
PASS prices reference trains (2 references)
PASS trips reference stations (2 references)
PASS trips reference trains (2 references)
{
  "passed": 17,
  "failed": 0
}

## Round 2 — Framework benchmark (attempt 2)
- **verdict**: pass
- **command**: `./benchmark/run.sh`
- **vibesys_score**: 39983.21632524958

### Output
           "p999": 44.30476936000023,
            "max": 67.639857
          }
        },
        "prices": {
          "requests": 50076,
          "successes": 50076,
          "failures": 0,
          "latency_ms": {
            "count": 50076,
            "mean": 8.450442284167996,
            "p50": 4.3849409999999995,
            "p90": 21.582085999999997,
            "p95": 26.065564,
            "p99": 35.69074825,
            "p999": 51.03727890000003,
            "max": 72.301081
          },
          "queue_wait_ms": {
            "count": 50076,
            "mean": 0.8424472333852544,
            "p50": 0.0156705,
            "p90": 3.2286775,
            "p95": 6.14355925,
            "p99": 10.65959875,
            "p999": 13.35936200000009,
            "max": 17.873994
          },
          "protocol_time_ms": {
            "count": 50076,
            "mean": 7.499442081655858,
            "p50": 4.239685,
            "p90": 18.468968,
            "p95": 21.943347,
            "p99": 29.37317325,
            "p999": 46.68230225000023,
            "max": 67.928265
          }
        },
        "routes": {
          "requests": 49799,
          "successes": 49799,
          "failures": 0,
          "latency_ms": {
            "count": 49799,
            "mean": 8.410657533966482,
            "p50": 4.25951,
            "p90": 21.4658544,
            "p95": 25.976735399999992,
            "p99": 35.10384289999996,
            "p999": 52.26199629400037,
            "max": 76.803067
          },
          "queue_wait_ms": {
            "count": 49799,
            "mean": 0.8442839465250317,
            "p50": 0.015791,
            "p90": 3.242022600000001,
            "p95": 6.275931899999999,
            "p99": 10.60338328,
            "p999": 13.14392677200002,
            "max": 20.860952
          },
          "protocol_time_ms": {
            "count": 49799,
            "mean": 7.4577127179059435,
            "p50": 4.131091,
            "p90": 18.411148800000007,
            "p95": 21.835267099999985,
            "p99": 29.37151355999999,
            "p999": 46.67598438200015,
            "max": 76.761403
          }
        },
        "stations": {
          "requests": 75131,
          "successes": 75131,
          "failures": 0,
          "latency_ms": {
            "count": 75131,
            "mean": 8.463850365521594,
            "p50": 4.38646,
            "p90": 21.628147,
            "p95": 25.910383000000003,
            "p99": 35.18682639999999,
            "p999": 50.765907350000006,
            "max": 72.420828
          },
          "queue_wait_ms": {
            "count": 75131,
            "mean": 0.840994275705103,
            "p50": 0.015734,
            "p90": 3.221705,
            "p95": 6.165746,
            "p99": 10.607255699999994,
            "p999": 13.258495860000036,
            "max": 17.152646
          },
          "protocol_time_ms": {
            "count": 75131,
            "mean": 7.512917542971599,
            "p50": 4.241724,
            "p90": 18.52,
            "p95": 21.917965,
            "p99": 29.263998299999983,
            "p999": 45.82566711000041,
            "max": 72.404658
          }
        },
        "trains": {
          "requests": 75015,
          "successes": 75015,
          "failures": 0,
          "latency_ms": {
            "count": 75015,
            "mean": 8.405340983616664,
            "p50": 4.29689,
            "p90": 21.481178800000002,
            "p95": 25.8399025,
            "p99": 35.0533927,
            "p999": 52.17961567800059,
            "max": 74.224226
          },
          "queue_wait_ms": {
            "count": 75015,
            "mean": 0.8269382853029386,
            "p50": 0.015599,
            "p90": 3.163081800000004,
            "p95": 6.144323300000001,
            "p99": 10.58671476,
            "p999": 13.143415282000072,
            "max": 17.17181
          },
          "protocol_time_ms": {
            "count": 75015,
            "mean": 7.468849288808919,
            "p50": 4.155134,
            "p90": 18.445512000000004,
            "p95": 21.79708100000001,
            "p99": 29.138242940000005,
            "p999": 46.217523112001004,
            "max": 63.588015
          }
        },
        "travel_welcome": {
          "requests": 25197,
          "successes": 25197,
          "failures": 0,
          "latency_ms": {
            "count": 25197,
            "mean": 8.45714087673136,
            "p50": 4.343118,
            "p90": 21.694125600000003,
            "p95": 26.381443399999988,
            "p99": 35.378675480000005,
            "p999": 50.90429857200015,
            "max": 62.566591
          },
          "queue_wait_ms": {
            "count": 25197,
            "mean": 0.8267166767869207,
            "p50": 0.015766,
            "p90": 3.2019442000000016,
            "p95": 6.080093799999998,
            "p99": 10.43816816,
            "p999": 12.837274408000173,
            "max": 16.281315
          },
          "protocol_time_ms": {
            "count": 25197,
            "mean": 7.527879263761568,
            "p50": 4.2047,
            "p90": 18.582488400000003,
            "p95": 22.212828599999995,
            "p99": 29.989521120000056,
            "p999": 45.05322554800046,
            "max": 59.622159
          }
        },
        "trips": {
          "requests": 99629,
          "successes": 99629,
          "failures": 0,
          "latency_ms": {
            "count": 99629,
            "mean": 8.406334991478362,
            "p50": 4.247658,
            "p90": 21.474360799999996,
            "p95": 26.046260799999988,
            "p99": 35.87458484000002,
            "p999": 51.72193671200153,
            "max": 71.177019
          },
          "queue_wait_ms": {
            "count": 99629,
            "mean": 0.8178244032360038,
            "p50": 0.015621,
            "p90": 3.0910895999999997,
            "p95": 6.131215999999981,
            "p99": 10.54370232,
            "p999": 13.274360176000044,
            "max": 17.320121
          },
          "protocol_time_ms": {
            "count": 99629,
            "mean": 7.486971897569982,
            "p50": 4.122135,
            "p90": 18.425959199999998,
            "p95": 21.880351199999986,
            "p99": 29.94113140000001,
            "p999": 46.60016801200158,
            "max": 68.68308
          }
        }
      },
      "load_generator": {
        "target_rate": 40000,
        "offered_rate": 39999.987059971834,
        "min_offered_rate": 38000,
        "submitted_requests": 400000,
        "max_queue_depth": 0,
        "scheduler_lag_ms": {
          "count": 400000,
          "mean": 0.2608535195599996,
          "p50": 0.011193,
          "p90": 0.719904500000001,
          "p95": 1.8444093,
          "p99": 4.153972250000002,
          "p999": 7.818091242000154,
          "max": 13.057432
        },
        "sustained": true
      }
    }
  ],
  "aggregate": {
    "trials": 1,
    "median": 39983.21632524958,
    "mad": 0,
    "iqr": 0
  },
  "constraints": {
    "passed": true,
    "max_error_rate": 0
  },
  "vibesys_score": 39983.21632524958
}

__VIBESYS_FRAMEWORK_BENCHMARK_JSON_END__

[stderr] workload=train-ticket-read-only-monolith-40k application=declarative model=open_loop rate=40000.00 duration=10.00s warmup=2.00s concurrency=4096 repetitions=1 seed=1
[stderr] target=station protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=train protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=travel protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=route protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=price protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=config protocol=http address=http://localhost:18080 session_policy=new_per_request

## Round 3 — Orchestrator (pre-round)
- **need_profile**: False
- **profile_focus**: 
- **reasoning**: Recent benchmark evidence is still valid and already identifies the retained request-line dispatch as a p99 regression from the prior about-10 ms baseline to about 35 ms, with tails still uniform across endpoints. The next planning step is obvious from existing measurements: undo or simplify that regressed path before seeking new profiling data.

## Round 3 Plan

Active Major: **M4 Static response and write-path layout**.

Minor first: **m4a Recover pre-M3 latency baseline** (blocks: M4).

Task: in `cmd/candidate/main.go`, remove the retained request-line-only early-dispatch path and restore a full-request-header read/drain path that waits for `\r\n\r\n` before routing. Preserve the M2 direct-acceptor connection lifecycle, immutable in-memory response table, current `run.sh` cold-start behavior with a current checked-in `./candidate` binary, and existing fallback semantics for origin-form paths with query strings, absolute-form targets, malformed request lines, unknown routes, and non-GET 405 responses. Delete or bypass the requestLineState early-dispatch machinery if it is no longer needed. This is a recovery slice before further M4 write-path tuning, not a broad refactor.

Pass criteria: `./run.sh` starts one candidate process on `127.0.0.1:18080` and is ready within the checker window from a cold Go build cache; `./accuracy_checker/run.sh` passes all 17 checks on its first run; `./benchmark/run.sh --output-json <workspace-json>` completes with `valid=true`, zero failed requests, and end-to-end `requests_per_second` as the primary metric. The implementation must preserve the route/status/body contract in `CANDIDATE_CONTRACT.md`, including unknown route 404 and non-GET 405 behavior, and must not add benchmark-sequence, request-order, rate, evaluator-output, or client-identity special-casing in `cmd/candidate/main.go`. The implementer must append a progress entry with primary value, p95/p99 latency, protocol-time p99, queue-wait p99, and whether p99 recovered toward the recent about-10 ms pre-M3 baseline from the current about-35 ms request-line-dispatch regression.

Reasoning: The request-line-only parser passed correctness but twice produced a uniform p99 regression from the best pre-M3 about-10 ms baseline to about 35-37 ms, with protocol p99 and queue wait both worse. That is enough to park M3 as implemented, but not to abandon parse work entirely because a plausible mechanism is early close with unread request headers changing TCP close/RST behavior under the evaluator's new-per-request client path. Recovering the known-good full-header-drain path is the smallest blocking task before moving into M4 response/write-path experiments.
## Round 3 — Orchestrator (plan)
- **reasoning**: The request-line-only parser passed correctness but twice produced a uniform p99 regression from the best pre-M3 about-10 ms baseline to about 35-37 ms, with protocol p99 and queue wait both worse. That parks M3 as implemented, but does not justify abandoning parse work entirely because a plausible code/kernel mechanism is early close with unread request headers changing TCP close/RST behavior under the evaluator's new-per-request client path. Recovering the known-good full-header-drain path is the smallest blocking task before moving into M4 response/write-path experiments.

### Task
Active Major: M4 Static response and write-path layout. Minor first: m4a Recover pre-M3 latency baseline (blocks: M4). In `cmd/candidate/main.go`, remove the retained request-line-only early-dispatch path and restore a full-request-header read/drain path that waits for `\r\n\r\n` before routing. Preserve the M2 direct-acceptor connection lifecycle, immutable in-memory response table, current `run.sh` cold-start behavior with a current checked-in `./candidate` binary, and existing fallback semantics for origin-form paths with query strings, absolute-form targets, malformed request lines, unknown routes, and non-GET 405 responses. Delete or bypass the `requestLineState` early-dispatch machinery if it is no longer needed. This is a recovery slice before further M4 write-path tuning, not a broad refactor.

### Pass criteria
`./run.sh` starts one candidate process on `127.0.0.1:18080` and is ready within the checker window from a cold Go build cache; `./accuracy_checker/run.sh` passes all 17 checks on its first run; `./benchmark/run.sh --output-json <workspace-json>` completes with `valid=true`, zero failed requests, and end-to-end `requests_per_second` as the primary metric. The implementation must preserve the route/status/body contract in `CANDIDATE_CONTRACT.md`, including unknown route 404 and non-GET 405 behavior, and must not add benchmark-sequence, request-order, rate, evaluator-output, or client-identity special-casing in `cmd/candidate/main.go`. The implementer must append a progress entry with primary value, p95/p99 latency, protocol-time p99, queue-wait p99, and whether p99 recovered toward the recent about-10 ms pre-M3 baseline from the current about-35 ms request-line-dispatch regression.

## Round 6 — Implementer m4a full-header recovery

- Retained change in `cmd/candidate/main.go`: removed the `requestLineState` request-line-only early dispatch machinery and restored a bounded read loop that waits until `\r\n\r\n` is present before parsing and routing the request line. The route/status/body table remains immutable and unchanged; query-string origin-form targets, absolute-form targets, malformed request lines, unknown routes, and non-GET 405 responses still flow through the same dispatcher semantics.
- Preserved the M2 direct-acceptor lifecycle with no accepted-connection handoff queue or worker pool. After the 64-acceptor full-header run completed valid but an immediate repeat missed warmup at `37318.65 < 38000.00` requests/s, I retained a small cap increase to 128 direct acceptors to improve full-header warmup headroom while keeping the same lifecycle model.
- Rebuilt the checked-in `./candidate` binary with `/usr/local/go/bin/go build -trimpath -ldflags="-s -w" -o candidate ./cmd/candidate`, so `run.sh` can exec a current binary without a cold-cache build.
- Verification: `/usr/local/go/bin/go test ./...` passed, `./accuracy_checker/run.sh` passed 17/17, and manual raw-socket probes confirmed known path with query `200`, absolute-form known path with query `200`, malformed request line `404`, unknown route `404`, and POST `405`.
- Final benchmark JSON: `round6-m4a-full-header-128acceptors.json`; `valid=true`, `failed_requests=0`, `primary_value=39948.5502341894` requests/s (`vibesys_score` same).
- Final latency: end-to-end p95 `24.8608922 ms`, p99 `34.263347980000006 ms`; protocol-time p99 `29.329360850000008 ms`; queue-wait p99 `10.189319580000001 ms`; scheduler-lag p99 `4.325869150000002 ms`.
- Recovery assessment: p99 improved slightly from the retained request-line-dispatch final (`35.39302032000003 ms`) but did not recover toward the recent about-10 ms pre-M3 baseline in this environment. The remaining tail is still uniform protocol-time dominated; hottest operation by end-to-end p99 was `configs` at `35.58161292 ms`.
## Round 3 — Implementer (attempt 1)
- **expected_behavior**: ./run.sh execs the current checked-in candidate binary and starts one service on 127.0.0.1:18080. Contracted GET routes return the same 200 responses, known query-string and absolute-form targets route correctly, malformed and unknown routes return 404, and non-GET requests return 405 with Allow: GET.

### Summary
Restored the candidate TCP handler to wait for a complete HTTP request header terminator before routing, removed the requestLineState early-dispatch machinery, preserved the immutable response table and fallback route semantics, rebuilt the checked-in ./candidate binary, and appended the required progress.md metrics entry. I also retained a small direct-acceptor cap increase to 128 after the 64-acceptor full-header repeat missed benchmark warmup, while keeping the M2 no-queue direct-acceptor lifecycle. Verification passed: /usr/local/go/bin/go test ./..., ./accuracy_checker/run.sh 17/17, manual fallback probes, and benchmark valid=true with zero failed requests. Final benchmark: primary_value=39948.5502341894 rps, p95=24.8608922 ms, p99=34.263347980000006 ms, protocol p99=29.329360850000008 ms, queue-wait p99=10.189319580000001 ms. P99 improved slightly from the request-line-dispatch final but did not recover to the prior about-10 ms baseline in this environment.

## Round 3 — Judge (attempt 1)
- **verdict**: pass

### Analysis
Reviewed the implementation as-is and did not modify source files. cmd/candidate/main.go implements a single Go process bound to 127.0.0.1:18080 with immutable in-memory seeded Train Ticket data and static serialized responses for all welcome and list routes in CANDIDATE_CONTRACT.md. Static inspection found no benchmark-sequence, request-order, request-rate, evaluator-output, or client-identity special-casing. The route dispatcher covers all required API paths, preserves response envelopes and coherent cross-entity references, returns 404 for unknown routes, and returns 405 with Allow: GET for non-GET requests. Manual probes confirmed unknown route 404, POST 405, query-string routing for a known route, and raw absolute-form routing for a known route with query. The checked-in candidate binary is newer than go.mod and cmd/candidate/main.go, so run.sh can exec it directly without relying on a cold Go build during the checker readiness window. The required default correctness command ./accuracy_checker/run.sh passed on its first run with 17 passed and 0 failed checks. The required benchmark command ./benchmark/run.sh --output-json /home/shli/.codex/worktrees/916d/vibesys/exp_env/20260720-084301-582069-4c5b0b54-train-ticket-monolith-40k-v4-20260720/workspace/review-benchmark.json exited 0 with valid=true, constraints passed, primary_metric=requests_per_second, primary_value=39922.2648509904 requests/s, vibesys_score=39922.2648509904, 400000 successful requests, 0 failed requests, success_rate=1, and error_rate=0. Observed latency was p95=27.131891149999998 ms, p99=37.42330949000002 ms, protocol-time p99=31.304209540000002 ms, and queue-wait p99=11.45152539 ms; the hottest operation by p99 in this run was travel_welcome. progress.md contains the required implementer entry with primary value, p95/p99 latency, protocol-time p99, queue-wait p99, and recovery assessment. The p99 did not recover to the prior about-10 ms baseline, but the pass criteria require this to be reported rather than achieved, and all mandatory correctness and benchmark criteria are satisfied.

### Feedback


## Round 3 — Framework accuracy gate (attempt 1)
- **verdict**: pass
- **command**: `./accuracy_checker/run.sh`

### Output
PASS config welcome (9.5 ms)
PASS station welcome (1.4 ms)
PASS train welcome (1.2 ms)
PASS travel welcome (1.1 ms)
PASS route welcome (1.1 ms)
PASS price welcome (1.2 ms)
PASS stations list (0.9 ms)
PASS trains list (1.0 ms)
PASS trips list (0.8 ms)
PASS routes list (1.1 ms)
PASS prices list (1.0 ms)
PASS configs list (1.1 ms)
PASS trips reference routes (2 references)
PASS prices reference routes (2 references)
PASS prices reference trains (2 references)
PASS trips reference stations (2 references)
PASS trips reference trains (2 references)
{
  "passed": 17,
  "failed": 0
}

## Round 3 — Framework benchmark (attempt 1)
- **verdict**: pass
- **command**: `./benchmark/run.sh`
- **vibesys_score**: 39924.937556090124

### Output
3679999998,
            "p999": 47.520404800001415,
            "max": 80.7801
          }
        },
        "prices": {
          "requests": 50076,
          "successes": 50076,
          "failures": 0,
          "latency_ms": {
            "count": 50076,
            "mean": 8.695920124091431,
            "p50": 4.9696145,
            "p90": 21.6088585,
            "p95": 26.1223265,
            "p99": 37.30062975,
            "p999": 52.53585395000023,
            "max": 74.231547
          },
          "queue_wait_ms": {
            "count": 50076,
            "mean": 0.9184774872793334,
            "p50": 0.0157815,
            "p90": 3.6237325,
            "p95": 6.53096375,
            "p99": 11.242739,
            "p999": 18.956437550000558,
            "max": 23.427141
          },
          "protocol_time_ms": {
            "count": 50076,
            "mean": 7.637919532530531,
            "p50": 4.726074,
            "p90": 18.497220499999997,
            "p95": 21.953204500000002,
            "p99": 30.2314595,
            "p999": 47.964130325000504,
            "max": 59.769299
          }
        },
        "routes": {
          "requests": 49799,
          "successes": 49799,
          "failures": 0,
          "latency_ms": {
            "count": 49799,
            "mean": 8.769110739653353,
            "p50": 5.082445,
            "p90": 21.79820860000001,
            "p95": 26.269815199999986,
            "p99": 37.546871499999824,
            "p999": 54.405895716000565,
            "max": 74.375964
          },
          "queue_wait_ms": {
            "count": 49799,
            "mean": 0.918213938332096,
            "p50": 0.015849,
            "p90": 3.590088800000001,
            "p95": 6.600049099999999,
            "p99": 11.16395941999998,
            "p999": 18.722939846000195,
            "max": 23.11161
          },
          "protocol_time_ms": {
            "count": 49799,
            "mean": 7.713158766702144,
            "p50": 4.863634,
            "p90": 18.5928976,
            "p95": 22.1710602,
            "p99": 30.608334739999997,
            "p999": 48.5013597560001,
            "max": 65.420488
          }
        },
        "stations": {
          "requests": 75131,
          "successes": 75131,
          "failures": 0,
          "latency_ms": {
            "count": 75131,
            "mean": 8.742831830496119,
            "p50": 5.119901,
            "p90": 21.67611,
            "p95": 26.1850545,
            "p99": 37.04829459999998,
            "p999": 53.71850791000077,
            "max": 74.459663
          },
          "queue_wait_ms": {
            "count": 75131,
            "mean": 0.9060933214119326,
            "p50": 0.015744,
            "p90": 3.486446,
            "p95": 6.5457315000000005,
            "p99": 11.13446759999999,
            "p999": 18.77392725000007,
            "max": 23.679068
          },
          "protocol_time_ms": {
            "count": 75131,
            "mean": 7.70198637377385,
            "p50": 4.877255,
            "p90": 18.590455,
            "p95": 22.0024095,
            "p99": 30.283356399999946,
            "p999": 47.05443148000063,
            "max": 70.439873
          }
        },
        "trains": {
          "requests": 75015,
          "successes": 75015,
          "failures": 0,
          "latency_ms": {
            "count": 75015,
            "mean": 8.729451533413387,
            "p50": 4.999805,
            "p90": 21.740613200000006,
            "p95": 26.2503017,
            "p99": 36.97086874,
            "p999": 52.225554404000135,
            "max": 72.6291
          },
          "queue_wait_ms": {
            "count": 75015,
            "mean": 0.9096622466306725,
            "p50": 0.015764,
            "p90": 3.5737286000000026,
            "p95": 6.496642400000002,
            "p99": 11.171220580000002,
            "p999": 18.40891683800003,
            "max": 23.65968
          },
          "protocol_time_ms": {
            "count": 75015,
            "mean": 7.6921120558288765,
            "p50": 4.799277,
            "p90": 18.64320280000001,
            "p95": 22.114075500000002,
            "p99": 30.199166140000006,
            "p999": 47.41827784200025,
            "max": 65.603832
          }
        },
        "travel_welcome": {
          "requests": 25197,
          "successes": 25197,
          "failures": 0,
          "latency_ms": {
            "count": 25197,
            "mean": 8.79115110997338,
            "p50": 4.909419,
            "p90": 22.072234200000004,
            "p95": 26.987383599999994,
            "p99": 37.37479192000001,
            "p999": 51.734425576000326,
            "max": 66.019509
          },
          "queue_wait_ms": {
            "count": 25197,
            "mean": 0.9278658965353038,
            "p50": 0.015884,
            "p90": 3.666710200000004,
            "p95": 6.584056999999987,
            "p99": 11.268989960000004,
            "p999": 18.02115668800007,
            "max": 23.182395
          },
          "protocol_time_ms": {
            "count": 25197,
            "mean": 7.717109522601874,
            "p50": 4.719413,
            "p90": 18.7426976,
            "p95": 22.46278519999999,
            "p99": 30.35882484000001,
            "p999": 45.67137533600062,
            "max": 57.999529
          }
        },
        "trips": {
          "requests": 99629,
          "successes": 99629,
          "failures": 0,
          "latency_ms": {
            "count": 99629,
            "mean": 8.777964649077983,
            "p50": 4.933667,
            "p90": 21.95609,
            "p95": 26.7283262,
            "p99": 37.73465472,
            "p999": 52.89773783600188,
            "max": 69.518143
          },
          "queue_wait_ms": {
            "count": 99629,
            "mean": 0.9192851067560626,
            "p50": 0.015783,
            "p90": 3.625238599999998,
            "p95": 6.605684999999996,
            "p99": 11.21302764,
            "p999": 18.036728332000017,
            "max": 23.168271
          },
          "protocol_time_ms": {
            "count": 99629,
            "mean": 7.730747617159677,
            "p50": 4.737207,
            "p90": 18.766167399999993,
            "p95": 22.3520096,
            "p99": 30.740592280000005,
            "p999": 46.83811963200108,
            "max": 66.290259
          }
        }
      },
      "load_generator": {
        "target_rate": 40000,
        "offered_rate": 39996.968402202474,
        "min_offered_rate": 38000,
        "submitted_requests": 400000,
        "max_queue_depth": 0,
        "scheduler_lag_ms": {
          "count": 400000,
          "mean": 0.3565109472050001,
          "p50": 0.011338,
          "p90": 0.9311890000000004,
          "p95": 2.3415896999999983,
          "p99": 5.612275410000002,
          "p999": 17.38917087600047,
          "max": 23.22256
        },
        "sustained": true
      }
    }
  ],
  "aggregate": {
    "trials": 1,
    "median": 39924.937556090124,
    "mad": 0,
    "iqr": 0
  },
  "constraints": {
    "passed": true,
    "max_error_rate": 0
  },
  "vibesys_score": 39924.937556090124
}

__VIBESYS_FRAMEWORK_BENCHMARK_JSON_END__

[stderr] workload=train-ticket-read-only-monolith-40k application=declarative model=open_loop rate=40000.00 duration=10.00s warmup=2.00s concurrency=4096 repetitions=1 seed=1
[stderr] target=station protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=train protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=travel protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=route protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=price protocol=http address=http://localhost:18080 session_policy=new_per_request
[stderr] target=config protocol=http address=http://localhost:18080 session_policy=new_per_request

