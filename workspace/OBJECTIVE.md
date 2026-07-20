# Train Ticket read-only monolith high-rate optimization

Consolidate the benchmarked Train Ticket read-only API surface into one
monolithic service while preserving the externally visible behavior verified by
`accuracy_checker/checker.py`.

The candidate must listen on `http://localhost:18080` and implement every
welcome and list route described in `CANDIDATE_CONTRACT.md`. The checked-in
reference microservice deployment is the baseline: six Java services, service
discovery, six MongoDB instances, six MySQL instances, Redis, and a gateway.
The optimized candidate should need one service process and no external
database, cache, gateway, or discovery process for this read-only workload.

Primary metric: maximize successful `requests_per_second` from the shared
microservice evaluator (`primary_value`) with zero request errors. The workload
offers 40,000 requests/s for 10 seconds with up to 4,096 requests in flight.
This load is four times the reference deployment's highest observed zero-error
rate. The seed candidate sustains it but has high tail latency, so the optimizer
has useful signals in both successful throughput and p95/p99 latency.

Secondary goals, in priority order:

1. Minimize p95 and p99 end-to-end latency at the target load.
2. Minimize steady-state resident memory and CPU per completed request.
3. Minimize deployment footprint and startup time.

Correctness is mandatory. The candidate must pass the unmodified checker,
including response envelopes, required entity fields, non-empty seeded data,
and cross-entity referential integrity. Implement a genuine general HTTP
service backed by coherent in-memory application state. Do not special-case the
benchmark sequence, inspect evaluator output, weaken the checker, or return a
different contract for unrecognized request ordering.
