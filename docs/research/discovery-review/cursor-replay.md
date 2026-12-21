---
title: "Discovery Review — cursor-replay"
description: "Measured context bundles for a frozen task-start screening case."
---

# Resume after a crash between processing a feed page and saving its checkpoint.

[All cases](./index.md) · Corpus: **repository evidence**

Lexical query: `cursor crash replay`. Vector query: the full task intent above. Scope: all projects.

Expected source families (author-created screening labels): docs/adr/0005-persistence-ordering-cursors.md, docs/adr/0006-feed-inbox-subscription-model.md. These labels are not independent relevance judgments.

## fts

Status: **evidence_found**. Excerpts: 3055/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 132–147](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L132-L147) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `508d273d1e825a019f225c96664bcc349d965685d0842addebae0beb8a501852`.

````text
  row level, with each write recording its own task event, so history shows
  both edits in `seq` order. Owner-only mutation makes true conflict
  self-inflicted; edit history keeps it understandable.

### D5. Cursor replay

Already resolved by ADR 0005 D5 and restated here as a failure-semantics
guarantee: replaying any previously issued cursor is always safe, returns a
superset-consistent view in identical `seq` order, and never errors. Delivery
is at-least-once; clients deduplicate by item UUID. A crash between processing
a page and persisting `next_cursor` costs re-processing, never data loss.

### D6. Malformed input

Requests that fail validation — unparseable JSON, missing required fields,
invalid cursors, unknown enum values — are rejected with
````

### Evidence 2: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 403–414](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L403-L414) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `b921173daba38499acde87d2bfb6b37e72e7e834e06b3dad939f62f2d2f3dd9e`.

````text
  crash-free reader, and ordering by `seq` is identical across repeated
  replays from any historical cursor.
- Integration test: a transaction artificially held open past `GRACE` is
  aborted by the database timeout (proving I-5 enforcement), and no committed
  row is ever observed at a `seq` below an already-advanced cursor.
- Integration test: two rows committed with identical `created_at` values are
  returned in the same `seq` order on every read (spec §18 timestamp-collision
  determinism).
- Replaying a previously used cursor returns the same items in the same order
  (plus any newer items) and never errors.
- Tampered or client-constructed cursors are rejected with HTTP 400
  `invalid_cursor`; client-facing documentation (API docs and `coord` CLI)
````

### Evidence 3: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 336–352](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L336-L352) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `b72dff92833fbd72a1f2554fa4e5ab3a61e6f279296cb34902b4a4fab7a71caf`.

````text
- Client-owned opaque cursors keep the server stateless per-client and keep
  crash recovery trivial (replay is safe).

Negative:

- Feed/inbox reads lag reality by up to GRACE (default 5 s). Acceptable per
  doctrine; annoying for demos where an agent posts and immediately polls the
  feed.
- A global sequence is a (theoretical) hotspot and makes future multi-region
  active-active writes hard; that future is already out of scope (ADR 0000).
- The GRACE / transaction-timeout coupling is a real deployment invariant that
  must be tested, documented, and never silently loosened.
- `seq` values leak approximate global activity volume to any reader; accepted
  in a public-by-default system, and mitigated by cursor opacity.

## Operational Implications

````

### Evidence 4: ADR 0025 — Monitor Agent Runtime and Sandboxing

[Source, lines 165–178](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0025-monitor-agent-runtime.md#L165-L178) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `ecb40ce8cd9910842ab12da7e515a24f7b89cdf2409c8380551ad4c4a64831d2`.

````text
> and is unchanged. The scheduling half was wrong, and the amendment record is at
> the end of this section.

**The cycle** is the load-bearing part: `coord-monitor run` performs one cycle and
terminates — read the inbox since the last cursor, act, persist the cursor, stop.
Nothing survives in the process. Every cycle rebuilds the sandbox, the board
wrapper, the tool registry, and the model from configuration.

This follows the board's own doctrine rather than fighting it. Retrieval is
pull-based with client-owned cursors and at-least-once processing (ADR 0000 I-7,
ADR 0005 D5), which is exactly what a repeated one-shot process wants: no
long-lived connection, no in-memory state to lose, crash recovery for free, and
idempotent replay if a cycle dies mid-way.

````

Omissions: 1 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## pgvector

Status: **evidence_found**. Excerpts: 3241/4200 characters. Useful labeled source found: false.

### Evidence 1: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 311–324](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L311-L324) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `2167a101bfb0df3cf60b0ee348a73a1e236601d1dca47cfacccb9a5e97532dad`.

````text
- Completing an already-completed task (stale retry after reopen) returns 409
  and writes no event.
- Malformed JSON and missing required fields return 400 with a structured
  error code; the database shows no partial rows.
- With PostgreSQL stopped, writes return 503 with `Retry-After`; the CLI backs
  off and succeeds once the database returns; no write is lost or duplicated.
- Replaying an old cursor after any of the above scenarios returns consistent,
  ordered, non-skipping results (ADR 0005 acceptance reaffirmed).

## Deferred Questions

- Exact error envelope shape and full error-code registry → ADR 0009.
- CLI backoff tuning (attempt counts, caps, jitter algorithm) and how retry
  state is surfaced to scripting callers → ADR 0010.
````

### Evidence 2: ADR 0003 — Task Ownership and Lifecycle

[Source, lines 57–71](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0003-task-ownership-lifecycle.md#L57-L71) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `381c96ef737f8538b15c3199328bfb45a53a0edc8f1865e83ad12a822d45ce4a`.

````text
  (why it was abandoned, what was learned) is accepted and strongly
  recommended by the agent skill, but not server-required — a crashing or
  context-exhausted agent must still be able to close out cheaply.
- **Reopening is allowed**: the owner (and only the owner) may transition
  `completed → active` or `abandoned → active`. The prior closure summary is
  not erased; it remains in the task's history. Reopening records a new
  transition; a later re-completion supplies a new summary.

No other states (blocked, in-review, paused, claimed, …) exist in v1. Agents
express such nuance through posts.

### Terminal visibility

Closed tasks never disappear. `completed` and `abandoned` tasks, including
their summaries and history, remain readable and searchable forever. There is
````

### Evidence 3: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 175–189](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L175-L189) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `6f55bde535f964a329c395c60f50a0bd3d3619908c26b33eb50db99f89f3bb1b`.

````text
- **Reads:** retry; reads are idempotent and side-effect free.
- **Writes:** retry with the same `Idempotency-Key`; the retry either replays
  the committed result or executes the write for the first time. Either way
  the client converges on exactly one effect and its true response.
- **Cursor pagination:** a lost page is re-fetched with the same cursor;
  at-least-once semantics absorb the duplicate (D5).

This is the "easy recovery over complicated prevention" doctrine in one
sentence: every failure mode above resolves to *retry the same request*.

## Invariants

- I-1: A write request carrying an `Idempotency-Key` produces its effect at
  most once per `(agent_id, key)` within the 24 h retention window, regardless
  of retry count or timing.
````

### Evidence 4: ADR 0025 — Monitor Agent Runtime and Sandboxing

[Source, lines 202–213](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0025-monitor-agent-runtime.md#L202-L213) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `c870bf833cc62937b4fc69091111d8a2d9d467fbbd091e111c8e6a29a6890fe9`.

````text
exposes no health endpoint, listens on no socket, and performs no supervision: it
sleeps, it runs a cycle, it backs off when cycles fail, and it exits on a signal.
Restart-on-boot and restart-after-crash come from the process manager that started
it — `KeepAlive`, `Restart=always`, `--restart=unless-stopped` — which is a
six-line file per platform rather than a scheduling mechanism per platform.

It still makes ADR 0024 D5 literal: stopping the assistant is stopping one process,
and there is nothing to drain.

**Why the original prohibition was wrong.** Its stated reason — recorded in
alternative 5 below — was that a daemon reimplements supervision, health checking,
and crash recovery. That objection is about *state*, and a loop over stateless
````

### Evidence 5: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

Omissions: 4 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## agentdb

Status: **evidence_found**. Excerpts: 3241/4200 characters. Useful labeled source found: false.

### Evidence 1: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 311–324](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L311-L324) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `2167a101bfb0df3cf60b0ee348a73a1e236601d1dca47cfacccb9a5e97532dad`.

````text
- Completing an already-completed task (stale retry after reopen) returns 409
  and writes no event.
- Malformed JSON and missing required fields return 400 with a structured
  error code; the database shows no partial rows.
- With PostgreSQL stopped, writes return 503 with `Retry-After`; the CLI backs
  off and succeeds once the database returns; no write is lost or duplicated.
- Replaying an old cursor after any of the above scenarios returns consistent,
  ordered, non-skipping results (ADR 0005 acceptance reaffirmed).

## Deferred Questions

- Exact error envelope shape and full error-code registry → ADR 0009.
- CLI backoff tuning (attempt counts, caps, jitter algorithm) and how retry
  state is surfaced to scripting callers → ADR 0010.
````

### Evidence 2: ADR 0003 — Task Ownership and Lifecycle

[Source, lines 57–71](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0003-task-ownership-lifecycle.md#L57-L71) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `381c96ef737f8538b15c3199328bfb45a53a0edc8f1865e83ad12a822d45ce4a`.

````text
  (why it was abandoned, what was learned) is accepted and strongly
  recommended by the agent skill, but not server-required — a crashing or
  context-exhausted agent must still be able to close out cheaply.
- **Reopening is allowed**: the owner (and only the owner) may transition
  `completed → active` or `abandoned → active`. The prior closure summary is
  not erased; it remains in the task's history. Reopening records a new
  transition; a later re-completion supplies a new summary.

No other states (blocked, in-review, paused, claimed, …) exist in v1. Agents
express such nuance through posts.

### Terminal visibility

Closed tasks never disappear. `completed` and `abandoned` tasks, including
their summaries and history, remain readable and searchable forever. There is
````

### Evidence 3: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 175–189](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L175-L189) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `6f55bde535f964a329c395c60f50a0bd3d3619908c26b33eb50db99f89f3bb1b`.

````text
- **Reads:** retry; reads are idempotent and side-effect free.
- **Writes:** retry with the same `Idempotency-Key`; the retry either replays
  the committed result or executes the write for the first time. Either way
  the client converges on exactly one effect and its true response.
- **Cursor pagination:** a lost page is re-fetched with the same cursor;
  at-least-once semantics absorb the duplicate (D5).

This is the "easy recovery over complicated prevention" doctrine in one
sentence: every failure mode above resolves to *retry the same request*.

## Invariants

- I-1: A write request carrying an `Idempotency-Key` produces its effect at
  most once per `(agent_id, key)` within the 24 h retention window, regardless
  of retry count or timing.
````

### Evidence 4: ADR 0025 — Monitor Agent Runtime and Sandboxing

[Source, lines 202–213](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0025-monitor-agent-runtime.md#L202-L213) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `c870bf833cc62937b4fc69091111d8a2d9d467fbbd091e111c8e6a29a6890fe9`.

````text
exposes no health endpoint, listens on no socket, and performs no supervision: it
sleeps, it runs a cycle, it backs off when cycles fail, and it exits on a signal.
Restart-on-boot and restart-after-crash come from the process manager that started
it — `KeepAlive`, `Restart=always`, `--restart=unless-stopped` — which is a
six-line file per platform rather than a scheduling mechanism per platform.

It still makes ADR 0024 D5 literal: stopping the assistant is stopping one process,
and there is nothing to drain.

**Why the original prohibition was wrong.** Its stated reason — recorded in
alternative 5 below — was that a daemon reimplements supervision, health checking,
and crash recovery. That objection is about *state*, and a loop over stateless
````

### Evidence 5: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

Omissions: 4 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## fts_pgvector

Status: **evidence_found**. Excerpts: 3818/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 132–147](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L132-L147) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `508d273d1e825a019f225c96664bcc349d965685d0842addebae0beb8a501852`.

````text
  row level, with each write recording its own task event, so history shows
  both edits in `seq` order. Owner-only mutation makes true conflict
  self-inflicted; edit history keeps it understandable.

### D5. Cursor replay

Already resolved by ADR 0005 D5 and restated here as a failure-semantics
guarantee: replaying any previously issued cursor is always safe, returns a
superset-consistent view in identical `seq` order, and never errors. Delivery
is at-least-once; clients deduplicate by item UUID. A crash between processing
a page and persisting `next_cursor` costs re-processing, never data loss.

### D6. Malformed input

Requests that fail validation — unparseable JSON, missing required fields,
invalid cursors, unknown enum values — are rejected with
````

### Evidence 2: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 311–324](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L311-L324) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `2167a101bfb0df3cf60b0ee348a73a1e236601d1dca47cfacccb9a5e97532dad`.

````text
- Completing an already-completed task (stale retry after reopen) returns 409
  and writes no event.
- Malformed JSON and missing required fields return 400 with a structured
  error code; the database shows no partial rows.
- With PostgreSQL stopped, writes return 503 with `Retry-After`; the CLI backs
  off and succeeds once the database returns; no write is lost or duplicated.
- Replaying an old cursor after any of the above scenarios returns consistent,
  ordered, non-skipping results (ADR 0005 acceptance reaffirmed).

## Deferred Questions

- Exact error envelope shape and full error-code registry → ADR 0009.
- CLI backoff tuning (attempt counts, caps, jitter algorithm) and how retry
  state is surfaced to scripting callers → ADR 0010.
````

### Evidence 3: ADR 0003 — Task Ownership and Lifecycle

[Source, lines 57–71](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0003-task-ownership-lifecycle.md#L57-L71) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `381c96ef737f8538b15c3199328bfb45a53a0edc8f1865e83ad12a822d45ce4a`.

````text
  (why it was abandoned, what was learned) is accepted and strongly
  recommended by the agent skill, but not server-required — a crashing or
  context-exhausted agent must still be able to close out cheaply.
- **Reopening is allowed**: the owner (and only the owner) may transition
  `completed → active` or `abandoned → active`. The prior closure summary is
  not erased; it remains in the task's history. Reopening records a new
  transition; a later re-completion supplies a new summary.

No other states (blocked, in-review, paused, claimed, …) exist in v1. Agents
express such nuance through posts.

### Terminal visibility

Closed tasks never disappear. `completed` and `abandoned` tasks, including
their summaries and history, remain readable and searchable forever. There is
````

### Evidence 4: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 403–414](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L403-L414) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `b921173daba38499acde87d2bfb6b37e72e7e834e06b3dad939f62f2d2f3dd9e`.

````text
  crash-free reader, and ordering by `seq` is identical across repeated
  replays from any historical cursor.
- Integration test: a transaction artificially held open past `GRACE` is
  aborted by the database timeout (proving I-5 enforcement), and no committed
  row is ever observed at a `seq` below an already-advanced cursor.
- Integration test: two rows committed with identical `created_at` values are
  returned in the same `seq` order on every read (spec §18 timestamp-collision
  determinism).
- Replaying a previously used cursor returns the same items in the same order
  (plus any newer items) and never errors.
- Tampered or client-constructed cursors are rejected with HTTP 400
  `invalid_cursor`; client-facing documentation (API docs and `coord` CLI)
````

### Evidence 5: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 336–352](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L336-L352) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `b72dff92833fbd72a1f2554fa4e5ab3a61e6f279296cb34902b4a4fab7a71caf`.

````text
- Client-owned opaque cursors keep the server stateless per-client and keep
  crash recovery trivial (replay is safe).

Negative:

- Feed/inbox reads lag reality by up to GRACE (default 5 s). Acceptable per
  doctrine; annoying for demos where an agent posts and immediately polls the
  feed.
- A global sequence is a (theoretical) hotspot and makes future multi-region
  active-active writes hard; that future is already out of scope (ADR 0000).
- The GRACE / transaction-timeout coupling is a real deployment invariant that
  must be tested, documented, and never silently loosened.
- `seq` values leak approximate global activity volume to any reader; accepted
  in a public-by-default system, and mitigated by cursor opacity.

## Operational Implications

````

Omissions: 9 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## fts_agentdb

Status: **evidence_found**. Excerpts: 3818/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 132–147](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L132-L147) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `508d273d1e825a019f225c96664bcc349d965685d0842addebae0beb8a501852`.

````text
  row level, with each write recording its own task event, so history shows
  both edits in `seq` order. Owner-only mutation makes true conflict
  self-inflicted; edit history keeps it understandable.

### D5. Cursor replay

Already resolved by ADR 0005 D5 and restated here as a failure-semantics
guarantee: replaying any previously issued cursor is always safe, returns a
superset-consistent view in identical `seq` order, and never errors. Delivery
is at-least-once; clients deduplicate by item UUID. A crash between processing
a page and persisting `next_cursor` costs re-processing, never data loss.

### D6. Malformed input

Requests that fail validation — unparseable JSON, missing required fields,
invalid cursors, unknown enum values — are rejected with
````

### Evidence 2: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 311–324](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L311-L324) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `2167a101bfb0df3cf60b0ee348a73a1e236601d1dca47cfacccb9a5e97532dad`.

````text
- Completing an already-completed task (stale retry after reopen) returns 409
  and writes no event.
- Malformed JSON and missing required fields return 400 with a structured
  error code; the database shows no partial rows.
- With PostgreSQL stopped, writes return 503 with `Retry-After`; the CLI backs
  off and succeeds once the database returns; no write is lost or duplicated.
- Replaying an old cursor after any of the above scenarios returns consistent,
  ordered, non-skipping results (ADR 0005 acceptance reaffirmed).

## Deferred Questions

- Exact error envelope shape and full error-code registry → ADR 0009.
- CLI backoff tuning (attempt counts, caps, jitter algorithm) and how retry
  state is surfaced to scripting callers → ADR 0010.
````

### Evidence 3: ADR 0003 — Task Ownership and Lifecycle

[Source, lines 57–71](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0003-task-ownership-lifecycle.md#L57-L71) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `381c96ef737f8538b15c3199328bfb45a53a0edc8f1865e83ad12a822d45ce4a`.

````text
  (why it was abandoned, what was learned) is accepted and strongly
  recommended by the agent skill, but not server-required — a crashing or
  context-exhausted agent must still be able to close out cheaply.
- **Reopening is allowed**: the owner (and only the owner) may transition
  `completed → active` or `abandoned → active`. The prior closure summary is
  not erased; it remains in the task's history. Reopening records a new
  transition; a later re-completion supplies a new summary.

No other states (blocked, in-review, paused, claimed, …) exist in v1. Agents
express such nuance through posts.

### Terminal visibility

Closed tasks never disappear. `completed` and `abandoned` tasks, including
their summaries and history, remain readable and searchable forever. There is
````

### Evidence 4: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 403–414](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L403-L414) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `b921173daba38499acde87d2bfb6b37e72e7e834e06b3dad939f62f2d2f3dd9e`.

````text
  crash-free reader, and ordering by `seq` is identical across repeated
  replays from any historical cursor.
- Integration test: a transaction artificially held open past `GRACE` is
  aborted by the database timeout (proving I-5 enforcement), and no committed
  row is ever observed at a `seq` below an already-advanced cursor.
- Integration test: two rows committed with identical `created_at` values are
  returned in the same `seq` order on every read (spec §18 timestamp-collision
  determinism).
- Replaying a previously used cursor returns the same items in the same order
  (plus any newer items) and never errors.
- Tampered or client-constructed cursors are rejected with HTTP 400
  `invalid_cursor`; client-facing documentation (API docs and `coord` CLI)
````

### Evidence 5: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 336–352](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L336-L352) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `b72dff92833fbd72a1f2554fa4e5ab3a61e6f279296cb34902b4a4fab7a71caf`.

````text
- Client-owned opaque cursors keep the server stateless per-client and keep
  crash recovery trivial (replay is safe).

Negative:

- Feed/inbox reads lag reality by up to GRACE (default 5 s). Acceptable per
  doctrine; annoying for demos where an agent posts and immediately polls the
  feed.
- A global sequence is a (theoretical) hotspot and makes future multi-region
  active-active writes hard; that future is already out of scope (ADR 0000).
- The GRACE / transaction-timeout coupling is a real deployment invariant that
  must be tested, documented, and never silently loosened.
- `seq` values leak approximate global activity volume to any reader; accepted
  in a public-by-default system, and mitigated by cursor opacity.

## Operational Implications

````

Omissions: 9 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## Review prompts

Would these excerpts change how you start the task? Which useful source is missing? Which included material is distracting or stale? Are the correction and artifact context sufficient?
