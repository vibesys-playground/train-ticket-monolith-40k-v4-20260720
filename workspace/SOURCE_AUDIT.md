# Pinned source audit

The oracle was derived from upstream `FudanSELab/train-ticket` tag `v0.2.0`
(commit `e5ae0c3`) and then probed against a live deployment of that exact source.
The audited services are `ts-config-service`, `ts-station-service`,
`ts-train-service`, `ts-route-service`, `ts-price-service`, and
`ts-travel-service`.

For each service, the controller, service implementation, entity/DTO,
repository, security configuration, and startup initializer were inspected.
The route/status/schema contract in `CANDIDATE_CONTRACT.md` follows those code
paths, including less obvious details: `confortClass` is intentionally spelled
that way; a trip ID is emitted as a `{type, number}` object although writes use
the concatenated string; trip times are epoch-millisecond integers; station
deletion takes a JSON body; route POST is an upsert; and the four POST endpoints
listed as 201 differ from train and route POST, which return 200.

The initializer catalog is checked by exact key sets for all six services, plus
representative exact values. It contains 1 config, 13 stations, 6 train types,
5 trips, 10 routes, and 10 prices. Cross-catalog references were also verified.
The audit found Mongo-backed repositories for all six exercised mutable
surfaces. Live randomized create/read/update/delete probes confirmed the source
behavior, and killing/restarting all six service containers confirmed that
accepted writes survive restart.

The prior evaluator covered only welcome and list requests. Its prior optimized
candidate was therefore not a compatible implementation: it returned a smaller
synthetic catalog, omitted or renamed fields, represented trips differently,
implemented no writes or read-your-write behavior, and had no durable state.
Those are now direct failures rather than optimization opportunities.
