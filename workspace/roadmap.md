# Roadmap

You (the Orchestrator) own this file end-to-end. Update it every round
*before* deciding the round's task. The framework reads it back into
your next prompt — it does not parse it, so format it however you find
useful, but follow these conventions so the structure stays legible:

- **Major** items: structural changes expected to move the headline
  performance metric meaningfully (e.g. "Implement EAGLE3 speculative
  decoding", "Add CUDA graphs to verifier decode", "Replace manual
  attention with FlashAttention"). Usually 1-3 rounds each.
- **Minor** items: bug fixes, polish, gates (correctness recoveries,
  tiny kernel swaps, accuracy bumps). Usually 1 round each.
- Use one of these four statuses, and note rounds spent on each
  in-progress item:
  - `todo` — not started.
  - `in_progress` — actively being worked on this round (or recent rounds).
  - `done` — implemented, profiler-verified, hitting (close to) predicted impact.
  - `parked` — implementation is buggy or incomplete, but you believe the
    *direction* is sound. Returnable to `in_progress` later. Use this when
    the metric isn't moving for an *implementation* reason (zero acceptance
    on EAGLE3, capture failures on CUDA graphs, …) rather than a workload
    reason.
  - `abandoned` — the *direction* itself doesn't fit this workload. Strict
    requirement (see below) before flipping to this state.
- For each item include a one-line *why* (predicted impact, what
  bottleneck it addresses).

If any Major item is `todo` or `in_progress`, this round's task should
serve it. Do NOT drop into Minor work while a Major sits unfinished
unless that Minor is genuinely blocking the Major (state the dependency
explicitly when you do).

## `parked` vs `abandoned` — get this distinction right

These two are not the same thing and the loop's behavior degrades if you
treat them as one bucket:

- **`parked`** is the right call when (a) you predicted the technique
  would help, (b) the implementation passes the judge / pytest / accuracy
  gate, but (c) the headline metric didn't move *because the implementation
  appears to have a bug or is incomplete*. Symptoms: zero acceptance on a
  speculative decoder, all-fallback paths on what should be the fast path,
  a CUDA graph capturing but never replaying, etc. The direction itself is
  still believable; you just couldn't make the implementation good enough
  in the rounds you spent. Mark `parked` and move to a different Major;
  return to it when (i) you have a hypothesis for the bug, or (ii) other
  levers are exhausted.

- **`abandoned`** is the right call only when the *direction itself* is
  the wrong fit for this workload. Examples: continuous batching on a
  workload contractually limited to single-batch, MTP on a model that
  doesn't ship MTP heads, paged attention when the engine's fixed-shape
  KV path is already optimal at this batch size. Each requires a
  *mechanism-level* autopsy explaining why the technique cannot help
  *here* (not "it didn't pay off in 3 rounds"). If you can't write that
  mechanism, the right status is `parked`, not `abandoned`.

**Hard rule for `abandoned` autopsies:** you must name a code-level or
hardware-level mechanism — not a behavioral observation. A perf number
("+0% TPOT") is not a mechanism; "the workload is single-batch by
contract so continuous batching cannot raise arithmetic intensity" is.
If acceptance on a speculative decoder is zero, that is *not* a reason
to abandon — it's a debugging task, and the right status is `parked`
with a hypothesis. Spec decode acceptance debugging has a checklist in
`references/algorithms/speculative-decoding.md` ("Debugging 0
acceptance"); read it before parking or abandoning.

## Major

- **M1 Stateful contract-complete monolith** — `done` (rounds spent: 1). Why: Round 1 replaced the static responder with a correct stateful Go monolith; checker passed exact seed catalog, randomized graph mutations, secondary lookups, crash recovery, and persistent HTTP/1.1, with benchmark `valid=true` and zero failed operations.
- **M2 Hot-path in-memory indexes and preencoded list reads** — `done` (rounds spent: 3). Why: Round 4 fixed the Round 3 eager-cache regression by using dirty/version invalidation and atomic cached list bodies. Correctness passed, static review confirmed mutation paths no longer marshal full lists under `store.mu`, and the framework score recovered to 6631.593893215733, essentially tied with the Round 2 best of 6636.764938674584 though not a new official best. Do not revert this direction: the code-level regression mechanism was fixed and the remaining gap is within benchmark variance.
- **M3 Low-overhead HTTP keep-alive parser/response writer for stateful paths** — `todo`. Why: the benchmark uses high concurrency over persistent HTTP/1.1; avoiding net/http overhead or unnecessary per-request allocations can raise successful logical ops/sec after semantics stabilize.
- **M4 Persistence write-path tuning** — `done` (rounds spent: 1). Why: Round 2 moved append+fsync behind a separate `logMu` and applies mutations only after durable write, removing disk flush latency from `store.mu` while preserving serialized commit order and crash recovery; checker passed and framework score improved to 6636.764938674584 successful logical ops/sec.
- **M5 Contention and allocation reduction under benchmark mix** — `in_progress` (rounds spent: 1). Why: after list caching, the current hot point-read and mutation-response paths still rebuild small JSON envelopes on every request while holding or immediately following map locks. Preencoding per-entity success response bytes at mutation/seed/replay time should reduce allocation and CPU for read-heavy and update-then-read transactions without changing the HTTP contract.
- **M6 Persistence group commit batching** — `todo`. Why: the mutation path still performs a durable `Sync` for each logical mutation; under 256-way benchmark concurrency, batching concurrently waiting mutations into one ordered fsync could reduce syscall latency while preserving crash recovery and read-your-write after success.

## Minor

- **m1 Verify startup/checker/benchmark commands** — `todo`, blocks: M1 if lifecycle assumptions are unclear. Why: the candidate must bind `127.0.0.1:18080`, honor `TRAIN_TICKET_DATA_DIR`, and pass the checker before deeper optimization.

## Done

- **M1 Stateful contract-complete monolith** — Round 1 checker and framework benchmark passed; baseline score 5332.562530420736 successful logical ops/sec.
- **M4 Persistence write-path tuning** — Round 2 checker passed; framework benchmark passed with `valid=true`, zero failed operations, and score 6636.764938674584 successful logical ops/sec. Implementer/judge local runs also showed higher scores, confirming this was a real bottleneck.
- **M2 Hot-path in-memory indexes and preencoded list reads** — Round 4 checker and judge passed. Framework benchmark remained valid with zero failed operations and score 6631.593893215733, restoring the Round 3 regression to effectively the Round 2 plateau while keeping lock-free clean list responses.

## Parked

(none yet)

## Abandoned

(none yet)
