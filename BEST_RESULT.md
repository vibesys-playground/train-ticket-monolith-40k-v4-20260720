# Selected result

The final runnable workspace selects the round-1 direct-acceptor monolith
(`dcd70a5`) after six accepted optimization rounds across the 20k and 40k
experiments. Later request-line-only and 128-acceptor experiments remain in Git
history because they supplied useful negative results, but both produced worse
tail latency.

## Correctness scope

- One Go process on `127.0.0.1:18080`; no gateway, discovery service, cache, or
  database.
- Passes all 17 checks in the unmodified accuracy checker.
- Implements the 12 contracted read-only welcome/list routes with coherent
  in-memory entities, plus general 404 and 405 behavior.
- This result preserves the evaluated read-only surface, not every write,
  authentication, order, payment, or administrative feature in the complete
  upstream Train Ticket application.

## Measurements

| Workload | Result | p50 | p95 | p99 | Errors |
| --- | ---: | ---: | ---: | ---: | ---: |
| Original checked-in input, 10 RPS for 30 s | 10.033 RPS | 2.243 ms | 3.091 ms | 3.698 ms | 0 / 300 |
| 20k validation, median of 3 trials | 19,996.8 RPS | 0.430-0.441 ms | 0.893-5.238 ms | 6.830-9.376 ms | 0 / 600,000 |
| 40k independent judge | 39,992.8 RPS | 0.571 ms | 5.773 ms | 10.088 ms | 0 / 400,000 |

The reference microservice deployment passed the same checker, used 21
containers and about 9 GiB resident memory, and first showed request failures at
20k offered RPS. Its exact-input latency was 3.798 ms p50, 5.209 ms p95, and
5.587 ms p99. The selected monolith used about 8 MiB RSS while idle and peaked
at about 37 MiB during validation. Five readiness probes measured 33.3-43.1 ms
from process launch through the first successful HTTP response.

At 40k, the offered-load generator is close to its host ceiling: back-to-back
repetitions can fail the 95% offered-rate gate even when the candidate is
healthy. The accepted independent judge run and framework run therefore remain
the authoritative 40k measurements.
