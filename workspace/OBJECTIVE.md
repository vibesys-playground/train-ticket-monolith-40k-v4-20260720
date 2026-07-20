# Train Ticket stateful monolith optimization

Replace the six benchmarked Train Ticket v0.2.0 services with a substantially
faster, smaller single-process implementation while preserving every observable
behavior in `CANDIDATE_CONTRACT.md`. The baseline is the pinned upstream
microservice implementation described in `SOURCE_AUDIT.md`.

Correctness is a hard gate. The checker creates a fresh, cryptographically
random connected graph of configs, stations, trains, routes, prices, and trips
on every invocation. It verifies exact immediate reads, updates, lookup indexes,
lists, deletes, cross-entity references, HTTP/1.1 persistence, exact seeded
catalog data, and recovery after an ungraceful process kill. Random values and
operation order are not disclosed in advance. A canned catalog or recognition
of evaluator traffic cannot pass.

The performance benchmark also generates a new secret namespace and values at
runtime. It drives concurrent lists, point reads, updates followed immediately
by validating reads, and unique create/read/delete transactions. Maximize
successful logical operations per second with zero errors. A logical operation
may contain multiple HTTP requests when that is necessary to measure a
state-transition property. Secondary goals are lower p95/p99 latency, resident
memory, CPU per operation, startup time, and deployment footprint.

Optimize freely behind the HTTP boundary. The candidate may use any language,
concurrency design, serialization strategy, indexing scheme, persistence format,
or internal architecture available in the workspace. It must not depend on
external databases or services. Do not modify `_evaluator`, the checker, or the
benchmark, and do not inspect their outputs or identify their client at runtime.
