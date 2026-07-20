# Candidate contract

## Lifecycle

- `./run.sh` starts the candidate in the foreground.
- The service must bind `127.0.0.1:18080` by default.
- It must be ready to serve within five seconds.
- It must shut down cleanly when the process receives `SIGTERM` or `SIGINT`.
- The candidate may be implemented in any locally available language, but it
  must not require privileged execution or external services.

The judge can use this lifecycle:

```bash
./run.sh >/tmp/train-ticket-candidate.log 2>&1 &
candidate_pid=$!
for attempt in $(seq 1 50); do
  curl -fsS http://localhost:18080/api/v1/configservice/welcome && break
  sleep 0.1
done
uv run python accuracy_checker/checker.py --base-url http://localhost:18080
go -C _evaluator/microservice run ./cmd/microbench \
  --workload ../../benchmark/workload.toml \
  --output-json /tmp/train-ticket-candidate-benchmark.json
kill "$candidate_pid"
wait "$candidate_pid" || true
```

## HTTP API

The service must accept `GET` requests for these routes:

- `/api/v1/configservice/welcome`
- `/api/v1/stationservice/welcome`
- `/api/v1/trainservice/trains/welcome`
- `/api/v1/travelservice/welcome`
- `/api/v1/routeservice/welcome`
- `/api/v1/priceservice/prices/welcome`
- `/api/v1/stationservice/stations`
- `/api/v1/trainservice/trains`
- `/api/v1/travelservice/trips`
- `/api/v1/routeservice/routes`
- `/api/v1/priceservice/prices`
- `/api/v1/configservice/configs`

Welcome routes must return HTTP 200 and the service-specific marker required by
the checker. List routes must return HTTP 200 JSON, a successful Train Ticket
response envelope when an envelope is used, and a non-empty `data` list. Entity
fields and cross-entity relationships must satisfy the unmodified checker.

Unknown routes must return a normal 404 response. The server must handle
arbitrary request order and concurrency; it may not identify or replay the
benchmark's deterministic sequence.

## State and specialization boundary

The evaluated workload is explicitly read-only and uses the reference
application's startup-seeded catalog. It is valid to consolidate that catalog
into coherent immutable or read-mostly in-memory state initialized at process
startup. It is not valid to branch on benchmark operation order, request rate,
client identity, or evaluator files. A list response must be produced from the
same application state used to establish its cross-entity references.

Full Train Ticket write, authentication, ordering, payment, and user-management
APIs are outside this evaluator contract. Do not claim compatibility with those
unmeasured surfaces.

