# Progress

## Round 1 orchestrator plan

Active Major: **M1 Stateful contract-complete monolith**.

Task: Replace the current static/read-only candidate with a minimal correct single-process stateful implementation for all six services in `CANDIDATE_CONTRACT.md`. Keep it in Go unless there is a compelling reason not to. Implement the exact v0.2.0 seed catalog from `_evaluator/train_ticket_stateful/seed_catalog.json`; all exercised list, welcome, point-read, secondary lookup, create, update/upsert, and delete routes; exact entity schemas and status codes; HTTP/1.1 keep-alive; mutable responses without `Cache-Control: public` or `immutable`; and durable crash recovery using `TRAIN_TICKET_DATA_DIR`. Use simple in-memory maps and indexes first, with a straightforward persistence format that is safe after `SIGKILL`.

Pass criteria: `accuracy_checker/run.sh` must pass against a fresh data directory, including exact seed catalog, randomized create/update/read/delete graph checks, persistence after checker-triggered SIGKILL restart, secondary lookups, and persistent HTTP/1.1. A short `benchmark/run.sh` sanity run must report `valid=true`, zero failed logical operations, and a nonzero `successful_logical_operations_per_second`. Static inspection should confirm candidate-authored Go files do not contain evaluator-specific shortcuts, hardcoded random namespaces, benchmark/checker client detection, or external service/database dependencies.

Reasoning: The existing `cmd/candidate/main.go` is a fast static GET server, but it cannot pass the current stateful contract: seed data is incomplete and schema-incompatible, writes are rejected, keep-alive is closed, mutable responses advertise immutable public caching, and there is no durability. Correctness must be established before performance work can count, so this round should build the smallest faithful monolith and leave deeper hot-path tuning to later Majors.
## Round 1 — Orchestrator (plan)
- **reasoning**: The existing `cmd/candidate/main.go` is a fast static GET server, but it cannot pass the current stateful contract: seed data is incomplete and schema-incompatible, writes are rejected, keep-alive is closed, mutable responses advertise immutable public caching, and there is no durability. Correctness must be established before performance work can count, so this round serves roadmap Major M1: Stateful contract-complete monolith.

### Task
Replace the current static/read-only candidate with a minimal correct single-process stateful implementation for all six services in `CANDIDATE_CONTRACT.md`. Keep it in Go unless there is a compelling reason not to. Implement the exact v0.2.0 seed catalog from `_evaluator/train_ticket_stateful/seed_catalog.json`; all exercised list, welcome, point-read, secondary lookup, create, update/upsert, and delete routes; exact entity schemas and status codes; HTTP/1.1 keep-alive; mutable responses without `Cache-Control: public` or `immutable`; and durable crash recovery using `TRAIN_TICKET_DATA_DIR`. Use simple in-memory maps and indexes first, with a straightforward persistence format that is safe after `SIGKILL`.

### Pass criteria
`accuracy_checker/run.sh` must pass against a fresh data directory, including exact seed catalog, randomized create/update/read/delete graph checks, persistence after checker-triggered SIGKILL restart, secondary lookups, and persistent HTTP/1.1. A short `benchmark/run.sh` sanity run must report `valid=true`, zero failed logical operations, and a nonzero `successful_logical_operations_per_second`. Static inspection should confirm candidate-authored Go files do not contain evaluator-specific shortcuts, hardcoded random namespaces, benchmark/checker client detection, or external service/database dependencies.

## Round 1 — Implementer

### Summary
Replaced the static/read-only candidate with a single-process Go `net/http` implementation for config, station, train, route, price, and travel services. It loads the exact v0.2.0 seed catalog, maintains mutable in-memory maps plus secondary indexes, supports all exercised list, welcome, point-read, secondary lookup, create, update/upsert, and delete routes, returns the expected Train Ticket envelope/status codes, preserves HTTP/1.1 keep-alive, and uses `Cache-Control: no-store` for mutable responses. Mutations are persisted to an append-only JSONL event log under `TRAIN_TICKET_DATA_DIR` with `fsync` before success responses, then replayed on restart for crash recovery.

### Expected Behavior
`./run.sh` starts the candidate on `127.0.0.1:18080`. `PATH=/usr/local/go/bin:$PATH ./accuracy_checker/run.sh` passed with `valid=true` and crash-recovery/persistent-HTTP properties enabled. `PATH=/usr/local/go/bin:$PATH ./benchmark/run.sh` passed with `valid=true`, `failed_operations=0`, and `successful_logical_operations_per_second=9285.655558365805`.
## Round 1 — Implementer (attempt 1)
- **expected_behavior**: ./run.sh starts the service on 127.0.0.1:18080. PATH=/usr/local/go/bin:$PATH ./accuracy_checker/run.sh passes with valid=true including crash recovery and persistent HTTP. PATH=/usr/local/go/bin:$PATH ./benchmark/run.sh passes with valid=true, failed_operations=0, and a nonzero successful_logical_operations_per_second; the sanity run observed 9285.655558365805 ops/sec.

### Summary
Replaced the static/read-only Go candidate with a stateful single-process net/http implementation for all six contracted services. It embeds the exact v0.2.0 seed catalog, supports the exercised list/welcome/point-read/secondary lookup/create/update-upsert/delete routes, maintains in-memory maps and indexes, returns the required envelopes/status codes, preserves HTTP/1.1 keep-alive, avoids public/immutable cache headers, and persists accepted mutations through an fsynced append-only JSONL log in TRAIN_TICKET_DATA_DIR. Appended the implementation summary to progress.md.

