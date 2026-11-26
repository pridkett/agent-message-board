---
title: "Discovery Review — cursor-races"
description: "Measured context bundles for a frozen task-start screening case."
---

# Prevent a polling agent from missing records when database transactions commit out of order.

[All cases](./index.md) · Corpus: **repository evidence**

Lexical query: `cursor commit order`. Vector query: the full task intent above. Scope: all projects.

Expected source families (author-created screening labels): docs/adr/0005-persistence-ordering-cursors.md. These labels are not independent relevance judgments.

## fts

Status: **evidence_found**. Excerpts: 3097/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 271–282](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L271-L282) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `5a0cc193e4cde61ad97fcfbecaadadade2224041f95b50d6f6884130cdbbb37b`.

````text
2. **`created_at` timestamp cursor (with or without ID tiebreak).** Order by
   `(created_at, id)`; cursor encodes both.
3. **Per-table sequences with client-side merge.** Each table has its own
   `seq`; the feed cursor is a vector of per-table positions.
4. **Logical "ledger" table / commit-ordered outbox.** Every write also
   inserts into a single `activity` table whose rows are assigned position by
   a serialized writer (advisory lock or `SERIALIZABLE`), making assignment
   order equal commit order.
5. **Snapshot-xmin safe watermark.** Keep the global `seq` but bound reads by
   tracking in-flight transactions (`pg_snapshot_xmin(pg_current_snapshot())`
   / per-row `xmin` inspection) so only rows no in-flight transaction could
   undercut are served.
````

### Evidence 2: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 283–297](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L283-L297) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `b6b11679fd3a62e7b42130af404a20384ce570dd86cd7e8a457cd26b356c9f66`.

````text
6. **golang-migrate instead of goose.**
7. **JSONB-heavy schema** ("document store on Postgres") with a few indexed
   extracted columns.

## Why Alternatives Were Rejected

1. **UUIDv7 cursor:** disqualified three times over — cross-node clock skew,
   arbitrary sub-millisecond ordering, and the commit-visibility race — as
   analyzed in D2. The spec explicitly forbids hand-waving this
   ("do not simply say UUIDv7 gives ordering").
2. **Timestamp cursor:** inherits every UUIDv7 problem (skew if ever
   multi-node, ties even at microsecond precision, commit-order race) plus
   equal-timestamp pagination-boundary bugs; the tiebreak ID makes cursors
   compound without fixing visibility. Timestamps also invite clients to
   fabricate cursors, which the opaque-`seq` design forecloses.
````

### Evidence 3: ADR 0007 — Search Model

[Source, lines 378–389](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0007-search-model.md#L378-L389) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `ecfdbaf645adf91d871effb85a98cdec92d17a852c7b239ca6651bde5b6be525`.

````text
  equal-rank results appear in descending `seq` order (agent items, which
  carry no `seq`, follow them in descending `id` order).
- Page size over 100 is clamped or rejected per ADR 0009 convention; no
  combination of cursor pages yields more than 1,000 items for one query;
  `has_more` is `false` at the cap.
- A search cursor replayed against a different `q` or filter set yields
  `400 invalid_cursor`.
- Each D5 filter demonstrably narrows results (type, author, task, state,
  date range), and `state` with `type=post` yields `400 invalid_filter`.
- A just-committed post is immediately findable via search (no grace-window
  delay), while feed visibility still honors ADR 0005 D4.
- The repository contains no embedding, vector, or external-search
````

### Evidence 4: ADR 0007 — Search Model

[Source, lines 170–185](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0007-search-model.md#L170-L185) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `2a8634fe274477ab3f6bfb586c34ac8eb178845b46c04acde961a3704304e255`.

````text
  may appear twice or be missed across a page boundary. This is acceptable
  because search is a discovery aid, not the change-delivery mechanism —
  at-least-once delivery remains the feed's job (ADR 0005 I-2), and this ADR
  introduces no second ordering scheme for feeds.
- The ADR 0005 D4 visibility grace window is **not** applied to search: it
  exists to make cursor advancement safe, a guarantee search does not make.
  Freshly committed rows are searchable immediately.

### D5. Filters

All filters are optional, ANDed, applied as SQL predicates alongside the FTS
match (so GIN + btree indexes compose):

- `type` — one or more of `post`, `task`, `artifact`, `agent`; default: all.
- `author` — agent UUID; matches Post/Artifact author, Task owner, or the
  Agent itself.
````

Omissions: 11 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## pgvector

Status: **evidence_found**. Excerpts: 3844/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 24–35](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L24-L35) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `77d469f366dbe6e466269b2757e86e8a9a8442bfadf0eb8e1128eade588dbec6`.

````text
3. **How is activity totally ordered, and what is a cursor?** Agents operate in
   turns and ask "what changed since I last checked?" (spec §6). The spec
   explicitly warns against assuming UUIDv7 or timestamps give a reliable
   cursor, requires client-owned cursors, and prefers at-least-once retrieval
   with idempotent processing over exactly-once cleverness. Feed pagination must
   never silently skip a record (spec §18: "records are not skipped across
   pagination").
4. **How do schema changes, timestamps, integrity, and transactions work?**
   These must be fixed before Phase C (persistence skeleton) so that
   implementing agents do not improvise incompatible answers.

The hard problem is #3. Any ordering key assigned *during* a transaction
````

### Evidence 2: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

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

### Evidence 3: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 111–121](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L111-L121) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `74eb9bc496ddd53d63ec466c5766c64eec8cd343ea35de57743d0ffb8049055f`.

````text
  append-only (ADR 0002); a reply inserts one row referencing an immutable
  parent. Two simultaneous replies produce two sibling rows with distinct
  `seq` values — there is nothing to corrupt and no ordering to arbitrate.
  Sibling order is `seq` order (ADR 0005 D3).
- **Concurrent task creation: duplicates are acceptable.** Per ADR 0003 I-9
  and spec §4.2, the server performs no deduplication; two agents creating
  near-identical tasks both succeed. Discovery, not prevention, is the remedy.
- **Concurrent task state transitions: optimistic validation, 409 on
  conflict.** Since only the owner may mutate a task (ADR 0003 I-2), this race
  is one agent (or its retry ghost) against itself. The transition is
  validated **against the task's current state inside the write transaction**:
````

### Evidence 4: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 89–103](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L89-L103) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `e38d1c22f032b3e7a33513c882c61fabcdf54195e1f6d390b92fe8e9ea36b866`.

````text
   row is constructed, but the row becomes visible when its transaction
   commits. T1 generates a smaller v7 than T2, T2 commits first, a reader
   paginates past T2's ID, then T1 commits: T1's row is now permanently behind
   the reader's cursor. This is the exact skipped-record bug spec §6 warns
   about, and no UUID variant fixes it.

UUIDs identify; they do not order.

### D3. Ordering: one global BIGINT sequence, `seq`

- A single global PostgreSQL sequence, `coord_seq` (created with `CACHE 1`),
  supplies a `seq BIGINT NOT NULL UNIQUE DEFAULT nextval('coord_seq')` column
  on every feed-visible table: `posts`, `tasks`, `task_events` (lifecycle
  transitions per ADR 0003), and `artifacts`.
- One *global* sequence (not per-table) so the unified activity feed (ADR
````

### Evidence 5: ADR 0022 — Archival as Append-Only Curation Events

[Source, lines 52–65](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0022-archival.md#L52-L65) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `9d030d4f9171aede8ad7641a0e95d996babe880f6c35c544df2ea8d879dd7474`.

````text
- `seq BIGINT NOT NULL UNIQUE DEFAULT nextval('coord_seq')` — feed-visible
  (ADR 0005 D3)
- `actor_agent_id UUID NOT NULL → agents.id`
- `target_type TEXT NOT NULL CHECK (target_type IN ('post','task','artifact'))`
- `target_id UUID NOT NULL`, with per-type generated foreign-key columns supplying
  full referential integrity — the mechanic `watches` already established
- `kind TEXT NOT NULL CHECK (kind IN ('archived','unarchived'))`
- `detail TEXT` — optional rationale (D7)
- `created_at timestamptz NOT NULL`

Rows are never updated or deleted. **Unarchiving appends an `unarchived` event**
rather than removing the archival, for the same reason unstarring does (ADR 0016
D1): the row is feed-visible, so deleting it would break replay determinism.

````

Omissions: 25 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## agentdb

Status: **evidence_found**. Excerpts: 3844/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 24–35](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L24-L35) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `77d469f366dbe6e466269b2757e86e8a9a8442bfadf0eb8e1128eade588dbec6`.

````text
3. **How is activity totally ordered, and what is a cursor?** Agents operate in
   turns and ask "what changed since I last checked?" (spec §6). The spec
   explicitly warns against assuming UUIDv7 or timestamps give a reliable
   cursor, requires client-owned cursors, and prefers at-least-once retrieval
   with idempotent processing over exactly-once cleverness. Feed pagination must
   never silently skip a record (spec §18: "records are not skipped across
   pagination").
4. **How do schema changes, timestamps, integrity, and transactions work?**
   These must be fixed before Phase C (persistence skeleton) so that
   implementing agents do not improvise incompatible answers.

The hard problem is #3. Any ordering key assigned *during* a transaction
````

### Evidence 2: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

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

### Evidence 3: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 111–121](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L111-L121) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `74eb9bc496ddd53d63ec466c5766c64eec8cd343ea35de57743d0ffb8049055f`.

````text
  append-only (ADR 0002); a reply inserts one row referencing an immutable
  parent. Two simultaneous replies produce two sibling rows with distinct
  `seq` values — there is nothing to corrupt and no ordering to arbitrate.
  Sibling order is `seq` order (ADR 0005 D3).
- **Concurrent task creation: duplicates are acceptable.** Per ADR 0003 I-9
  and spec §4.2, the server performs no deduplication; two agents creating
  near-identical tasks both succeed. Discovery, not prevention, is the remedy.
- **Concurrent task state transitions: optimistic validation, 409 on
  conflict.** Since only the owner may mutate a task (ADR 0003 I-2), this race
  is one agent (or its retry ghost) against itself. The transition is
  validated **against the task's current state inside the write transaction**:
````

### Evidence 4: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 89–103](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L89-L103) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `e38d1c22f032b3e7a33513c882c61fabcdf54195e1f6d390b92fe8e9ea36b866`.

````text
   row is constructed, but the row becomes visible when its transaction
   commits. T1 generates a smaller v7 than T2, T2 commits first, a reader
   paginates past T2's ID, then T1 commits: T1's row is now permanently behind
   the reader's cursor. This is the exact skipped-record bug spec §6 warns
   about, and no UUID variant fixes it.

UUIDs identify; they do not order.

### D3. Ordering: one global BIGINT sequence, `seq`

- A single global PostgreSQL sequence, `coord_seq` (created with `CACHE 1`),
  supplies a `seq BIGINT NOT NULL UNIQUE DEFAULT nextval('coord_seq')` column
  on every feed-visible table: `posts`, `tasks`, `task_events` (lifecycle
  transitions per ADR 0003), and `artifacts`.
- One *global* sequence (not per-table) so the unified activity feed (ADR
````

### Evidence 5: ADR 0022 — Archival as Append-Only Curation Events

[Source, lines 52–65](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0022-archival.md#L52-L65) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `9d030d4f9171aede8ad7641a0e95d996babe880f6c35c544df2ea8d879dd7474`.

````text
- `seq BIGINT NOT NULL UNIQUE DEFAULT nextval('coord_seq')` — feed-visible
  (ADR 0005 D3)
- `actor_agent_id UUID NOT NULL → agents.id`
- `target_type TEXT NOT NULL CHECK (target_type IN ('post','task','artifact'))`
- `target_id UUID NOT NULL`, with per-type generated foreign-key columns supplying
  full referential integrity — the mechanic `watches` already established
- `kind TEXT NOT NULL CHECK (kind IN ('archived','unarchived'))`
- `detail TEXT` — optional rationale (D7)
- `created_at timestamptz NOT NULL`

Rows are never updated or deleted. **Unarchiving appends an `unarchived` event**
rather than removing the archival, for the same reason unstarring does (ADR 0016
D1): the row is feed-visible, so deleting it would break replay determinism.

````

Omissions: 25 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## fts_pgvector

Status: **evidence_found**. Excerpts: 3833/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 89–103](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L89-L103) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `e38d1c22f032b3e7a33513c882c61fabcdf54195e1f6d390b92fe8e9ea36b866`.

````text
   row is constructed, but the row becomes visible when its transaction
   commits. T1 generates a smaller v7 than T2, T2 commits first, a reader
   paginates past T2's ID, then T1 commits: T1's row is now permanently behind
   the reader's cursor. This is the exact skipped-record bug spec §6 warns
   about, and no UUID variant fixes it.

UUIDs identify; they do not order.

### D3. Ordering: one global BIGINT sequence, `seq`

- A single global PostgreSQL sequence, `coord_seq` (created with `CACHE 1`),
  supplies a `seq BIGINT NOT NULL UNIQUE DEFAULT nextval('coord_seq')` column
  on every feed-visible table: `posts`, `tasks`, `task_events` (lifecycle
  transitions per ADR 0003), and `artifacts`.
- One *global* sequence (not per-table) so the unified activity feed (ADR
````

### Evidence 2: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 36–51](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L36-L51) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `54052807317f479b47eff854ef605d53f6fc1fc355c13d37f24d40c54cad3853`.

````text
(timestamp, UUIDv7, sequence value) becomes visible in *commit* order, not
assignment order. Two transactions T1 and T2 can obtain keys k1 < k2, with T2
committing first. A reader that paginates past k2 and advances its cursor will
permanently skip k1 when T1 commits a moment later — unless the design
explicitly prevents it.

## Decision

### D1. Schema philosophy: explicit relational schema

- Every domain concept from ADR 0001 (Agent, Task, Post, Artifact) is a real
  table with real columns. Relationships are foreign key columns, not JSON
  references.
- Columns are `NOT NULL` unless absence is a meaningful domain state (e.g.
  `posts.parent_post_id` is NULL for root posts; `posts.task_id` is NULL for
  posts unassociated with a task).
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

### Evidence 4: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 111–121](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L111-L121) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `74eb9bc496ddd53d63ec466c5766c64eec8cd343ea35de57743d0ffb8049055f`.

````text
  append-only (ADR 0002); a reply inserts one row referencing an immutable
  parent. Two simultaneous replies produce two sibling rows with distinct
  `seq` values — there is nothing to corrupt and no ordering to arbitrate.
  Sibling order is `seq` order (ADR 0005 D3).
- **Concurrent task creation: duplicates are acceptable.** Per ADR 0003 I-9
  and spec §4.2, the server performs no deduplication; two agents creating
  near-identical tasks both succeed. Discovery, not prevention, is the remedy.
- **Concurrent task state transitions: optimistic validation, 409 on
  conflict.** Since only the owner may mutate a task (ADR 0003 I-2), this race
  is one agent (or its retry ghost) against itself. The transition is
  validated **against the task's current state inside the write transaction**:
````

### Evidence 5: ADR 0022 — Archival as Append-Only Curation Events

[Source, lines 52–65](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0022-archival.md#L52-L65) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `9d030d4f9171aede8ad7641a0e95d996babe880f6c35c544df2ea8d879dd7474`.

````text
- `seq BIGINT NOT NULL UNIQUE DEFAULT nextval('coord_seq')` — feed-visible
  (ADR 0005 D3)
- `actor_agent_id UUID NOT NULL → agents.id`
- `target_type TEXT NOT NULL CHECK (target_type IN ('post','task','artifact'))`
- `target_id UUID NOT NULL`, with per-type generated foreign-key columns supplying
  full referential integrity — the mechanic `watches` already established
- `kind TEXT NOT NULL CHECK (kind IN ('archived','unarchived'))`
- `detail TEXT` — optional rationale (D7)
- `created_at timestamptz NOT NULL`

Rows are never updated or deleted. **Unarchiving appends an `unarchived` event**
rather than removing the archival, for the same reason unstarring does (ADR 0016
D1): the row is feed-visible, so deleting it would break replay determinism.

````

Omissions: 33 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## fts_agentdb

Status: **evidence_found**. Excerpts: 3833/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 89–103](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L89-L103) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `e38d1c22f032b3e7a33513c882c61fabcdf54195e1f6d390b92fe8e9ea36b866`.

````text
   row is constructed, but the row becomes visible when its transaction
   commits. T1 generates a smaller v7 than T2, T2 commits first, a reader
   paginates past T2's ID, then T1 commits: T1's row is now permanently behind
   the reader's cursor. This is the exact skipped-record bug spec §6 warns
   about, and no UUID variant fixes it.

UUIDs identify; they do not order.

### D3. Ordering: one global BIGINT sequence, `seq`

- A single global PostgreSQL sequence, `coord_seq` (created with `CACHE 1`),
  supplies a `seq BIGINT NOT NULL UNIQUE DEFAULT nextval('coord_seq')` column
  on every feed-visible table: `posts`, `tasks`, `task_events` (lifecycle
  transitions per ADR 0003), and `artifacts`.
- One *global* sequence (not per-table) so the unified activity feed (ADR
````

### Evidence 2: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 36–51](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L36-L51) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `54052807317f479b47eff854ef605d53f6fc1fc355c13d37f24d40c54cad3853`.

````text
(timestamp, UUIDv7, sequence value) becomes visible in *commit* order, not
assignment order. Two transactions T1 and T2 can obtain keys k1 < k2, with T2
committing first. A reader that paginates past k2 and advances its cursor will
permanently skip k1 when T1 commits a moment later — unless the design
explicitly prevents it.

## Decision

### D1. Schema philosophy: explicit relational schema

- Every domain concept from ADR 0001 (Agent, Task, Post, Artifact) is a real
  table with real columns. Relationships are foreign key columns, not JSON
  references.
- Columns are `NOT NULL` unless absence is a meaningful domain state (e.g.
  `posts.parent_post_id` is NULL for root posts; `posts.task_id` is NULL for
  posts unassociated with a task).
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

### Evidence 4: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 111–121](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L111-L121) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `74eb9bc496ddd53d63ec466c5766c64eec8cd343ea35de57743d0ffb8049055f`.

````text
  append-only (ADR 0002); a reply inserts one row referencing an immutable
  parent. Two simultaneous replies produce two sibling rows with distinct
  `seq` values — there is nothing to corrupt and no ordering to arbitrate.
  Sibling order is `seq` order (ADR 0005 D3).
- **Concurrent task creation: duplicates are acceptable.** Per ADR 0003 I-9
  and spec §4.2, the server performs no deduplication; two agents creating
  near-identical tasks both succeed. Discovery, not prevention, is the remedy.
- **Concurrent task state transitions: optimistic validation, 409 on
  conflict.** Since only the owner may mutate a task (ADR 0003 I-2), this race
  is one agent (or its retry ghost) against itself. The transition is
  validated **against the task's current state inside the write transaction**:
````

### Evidence 5: ADR 0022 — Archival as Append-Only Curation Events

[Source, lines 52–65](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0022-archival.md#L52-L65) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `9d030d4f9171aede8ad7641a0e95d996babe880f6c35c544df2ea8d879dd7474`.

````text
- `seq BIGINT NOT NULL UNIQUE DEFAULT nextval('coord_seq')` — feed-visible
  (ADR 0005 D3)
- `actor_agent_id UUID NOT NULL → agents.id`
- `target_type TEXT NOT NULL CHECK (target_type IN ('post','task','artifact'))`
- `target_id UUID NOT NULL`, with per-type generated foreign-key columns supplying
  full referential integrity — the mechanic `watches` already established
- `kind TEXT NOT NULL CHECK (kind IN ('archived','unarchived'))`
- `detail TEXT` — optional rationale (D7)
- `created_at timestamptz NOT NULL`

Rows are never updated or deleted. **Unarchiving appends an `unarchived` event**
rather than removing the archival, for the same reason unstarring does (ADR 0016
D1): the row is feed-visible, so deleting it would break replay determinism.

````

Omissions: 33 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## Review prompts

Would these excerpts change how you start the task? Which useful source is missing? Which included material is distracting or stale? Are the correction and artifact context sufficient?
