# Best result

The selected result is the completed Round 9 checkpoint at commit `e59b504`.
Round 10 was stopped during planning and made no candidate change.

## Performance

| Measurement | Upstream v0.2.0 | Selected monolith | Change |
| --- | ---: | ---: | ---: |
| Successful logical operations/s | 3,920.03 | 10,260.43 official | 2.62x |
| Independent 5-run median operations/s | — | 10,312.47 | — |
| p50 latency | 24.53 ms | 10.38 ms median | 57.7% lower |
| p95 latency | 241.71 ms | 89.45 ms median | 63.0% lower |
| p99 latency | 371.92 ms | 138.17 ms median | 62.8% lower |
| Failed logical operations | 0 | 0 | unchanged |

The five independent final throughput samples were 10,339.21, 10,135.91,
10,312.47, 9,912.09, and 15,028.76 operations/s. The median is reported to
reduce sensitivity to host noise. The independent judge's Round 9 run measured
10,620.85 operations/s; the framework's separately issued score was 10,260.43.

Under a separate 10-second saturation run, the candidate peaked at about
37 MiB RSS and sustained 12,077.78 operations/s with zero failures. The six
original JVM service containers used about 2.63 GiB RSS while idle, excluding
their databases, discovery service, and gateway. The stripped candidate binary
built by `run.sh` is about 2.63 MiB. Median cold readiness over ten launches was
approximately 27.5 ms.

## Correctness

The final independent checker run exercised ten new cryptographically random
connected state graphs and passed 543 checks. It verified:

- the exact 45-record upstream v0.2.0 startup catalog and strict entity schemas;
- every in-scope create, update, point read, list, secondary lookup, and delete;
- immediate read-your-write and update/delete visibility;
- cross-entity station/train/route/price/trip relationships;
- HTTP/1.1 keep-alive behavior; and
- persistence of acknowledged writes after SIGKILL and restart from the same
  data directory.

Go race tests, `go vet`, evaluator lint, evaluator unit tests, and a fresh
benchmark all passed.

## Architecture

The result is one dependency-free Go process. It keeps authoritative mutable
records and secondary indexes in memory, persists ordered JSONL mutation events,
group-commits concurrent events with one fsync, applies them only after the
durable write succeeds, and replays the log on startup. It uses a small
HTTP/1.1 keep-alive server and mutation-maintained JSON response caches.

The executable is deliberately not committed. `run.sh` builds it from the
audited source, avoiding a stale or unauditable binary.
