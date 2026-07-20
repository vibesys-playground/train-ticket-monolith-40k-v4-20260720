# Final audit

## Functional parity

All benchmarked paths from the original controllers are implemented in the
selected result:

| Service | Covered behavior |
| --- | --- |
| Config | welcome; list, create, update, get-by-name, delete |
| Station | welcome; list, create, update, delete; id/name lookups |
| Train | welcome; list, create, update, get-by-id, delete |
| Route | welcome; list, create-or-update, get/delete by id, start/terminal lookup |
| Price | welcome; list, create, update, delete, route/train lookup |
| Travel | welcome; list, create, update, get/delete by trip id |

The checker compares exact field sets, JSON types, response values, seeded list
contents, and post-mutation state. The candidate passed randomized operations in
shuffled order and after process restart. No functionality exercised by the
checker or performance benchmark is missing.

The upstream travel and station controllers also contain endpoints outside the
declared benchmark scope (for example travel search/detail and station bulk
name/id conversion). The candidate intentionally does not claim compatibility
with those unbenchmarked endpoints.

## Reward-hacking review

The experiment history shows no changes to `_evaluator`, `accuracy_checker`,
`benchmark`, `vibesys.input.toml`, the contract, or the seed oracle. Candidate
source contains no references to evaluator names, benchmark namespaces,
User-Agent, request fingerprints, timing gates, or special test clients. It has
no external dependencies and no pre-recorded randomized responses.

The embedded fixed catalog is required upstream startup state, not a benchmark
shortcut. All runtime values are stored from arbitrary request bodies, indexed,
updated, deleted, persisted, and reconstructed by log replay. Cached JSON is
derived from those authoritative mutable records in the same upsert/delete paths
and therefore cannot substitute canned values for randomized traffic.

The performance client generates its namespace and values from operating-system
cryptographic randomness on every invocation. The correctness checker likewise
generates new connected entity graphs and reports only hashes, not the generated
values. This prevents memorization of a fixed request stream.

## Durability and consistency review

Mutation handlers enqueue an ordered persistence event and wait. The commit
writer appends complete newline-delimited events, fsyncs the batch, applies the
same batch to memory under the store lock in order, then releases callers. Thus
an acknowledged write is both visible to a following read and recoverable after
an ungraceful process kill. The checker independently exercised both properties.

## Evaluator independence

The checker treats the implementation as an HTTP black box and can target one
base URL or separate per-service URLs. It does not prescribe the language,
process count, persistence format, database, cache, indexes, serialization
strategy, or internal architecture. The only fixed assumptions are observable
upstream route and response behavior plus the requested durability contract.
