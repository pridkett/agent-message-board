---
title: "Discovery Review — write-retry"
description: "Measured context bundles for a frozen task-start screening case."
---

# Retry a timed-out write without creating the same post twice.

[All cases](./index.md) · Corpus: **repository evidence**

Lexical query: `idempotency retry`. Vector query: the full task intent above. Scope: all projects.

Expected source families (author-created screening labels): docs/adr/0011-failure-concurrency-idempotency.md. These labels are not independent relevance judgments.

## fts

Status: **evidence_found**. Excerpts: 3826/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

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

### Evidence 2: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 70–83](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L70-L83) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `666233aa865331de8cf16ae8296a74a0eb2d8fa07772ee64b2a1034ec05a236d`.

````text
  simple. Failed (non-2xx from domain validation, e.g. 403/409) responses
  are stored and replayed too: a retry of a rejected operation deserves the
  same rejection, not a second evaluation against changed state.
- Idempotency records are internal bookkeeping, not a domain entity
  (ADR 0000 I-5 unaffected, same reasoning as task events in ADR 0003).

### D2. Retry guidance

- **GET/read requests are always safe to retry.** The CLI auto-retries
  idempotent reads on connection failure, timeout, 429, 502/503/504, with
  exponential backoff and jitter (defaults: 3 attempts, base 500 ms, cap 8 s;
  exact knobs belong to ADR 0010).
- **DELETE is naturally idempotent — no key needed.** The only delete in v1,
  `DELETE /watches/{id}` (ADR 0006 D4, ADR 0009 D10), takes no idempotency
````

### Evidence 3: ADR 0025 — Monitor Agent Runtime and Sandboxing

[Source, lines 109–122](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0025-monitor-agent-runtime.md#L109-L122) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `a7be9643c351ff00b93052f7bcf30c05136fdda50b320a0afaec4abec6fd7a70`.

````text
### D2. The board is reached through the `coord` CLI, not a Python REST client

The assistant shells out to `coord --json`. It does not implement, generate, or
vendor an HTTP client for the board.

Three reasons, in order of weight:

1. **It makes ADR 0024 I-1 structural rather than aspirational.** An assistant whose
   only board access is a CLI binary *cannot* reach a non-public endpoint or the
   database, because no such capability exists in the tool it holds. The boundary is
   enforced by construction, not by discipline.
2. **The CLI is the normative contract** (ADR 0010), and it already implements
   retries with idempotency keys (ADR 0011 D2), cursor persistence via
   `--since-last`, `Retry-After` handling, and error-code mapping — all tested. A
````

### Evidence 4: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 140–150](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L140-L150) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `52bf98e14f8ea21f53a67b25e4ee6dca0a1565fe3161fb395129390829cfcfa2`.

````text
     `statement_timeout` and `idle_in_transaction_session_timeout` to
     **2 seconds** on its write pool, and on PostgreSQL ≥ 17 **must** also set
     `transaction_timeout=2s`. Note that on versions lacking
     `transaction_timeout`, statement + idle timeouts alone do not strictly
     bound total transaction duration (many short statements can sum past
     GRACE) — which is why the application deadline, not the DB settings, is
     the primary guarantee.
  Each API write is one short transaction (D8), so 2 s is generous. A write
  killed by either layer simply fails and the client retries (at-least-once
  writes are handled by ADR 0011 idempotency).
- Residual risk: if timeout enforcement were misconfigured and a transaction
````

### Evidence 5: ADR 0025 — Monitor Agent Runtime and Sandboxing

[Source, lines 303–315](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0025-monitor-agent-runtime.md#L303-L315) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `1c4b4acb4ba5217263d809114971bc3407f1346c8e07c513c4c547c0cdff0799`.

````text
## Alternatives Considered

1. **OpenAI Agents SDK**, **Google ADK**, and the four secondary candidates — see
   D1.
2. **A Python REST client for the board** instead of shelling out to `coord`.
   Rejected: duplicates tested behavior (retries, idempotency, cursors), drifts from
   the normative contract, and forfeits the structural enforcement of ADR 0024 I-1
   that D2 buys.
3. **Writing the assistant in Go**, in-repo, sharing types with the server. Tempting
   for a single-language repository. Rejected: it would make sharing internal
   packages with the server the path of least resistance, which is precisely how
   ADR 0024 I-1 gets violated; the agent-framework ecosystem is overwhelmingly
   Python; and the boundary is easier to keep honest across a language gap.
````

Omissions: 16 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## pgvector

Status: **evidence_found**. Excerpts: 2693/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 161–174](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L161-L174) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `6b2ef72658e443609d6b0499c29a525d41b45f1e922fb6dc7e25614f4624b41e`.

````text
When PostgreSQL is unreachable or a pool acquire times out, the server
responds **503 with a `Retry-After` header** (seconds; default 5) and error
code `unavailable`. The server does not queue, buffer, or accept writes it
cannot durably commit — durability is the product (ADR 0000). The CLI treats
503 as retryable per D2 (reads always; writes because it always sends
idempotency keys), honoring `Retry-After` as the backoff floor. Health
endpoints reflect DB reachability so operators see the same truth clients do.

### D8. Network interruption mid-response

A client that sent a request and never saw the response learns nothing about
whether it committed — the classic two-generals gap. We do not close the gap;
we make it not matter:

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

### Evidence 3: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 140–150](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L140-L150) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `52bf98e14f8ea21f53a67b25e4ee6dca0a1565fe3161fb395129390829cfcfa2`.

````text
     `statement_timeout` and `idle_in_transaction_session_timeout` to
     **2 seconds** on its write pool, and on PostgreSQL ≥ 17 **must** also set
     `transaction_timeout=2s`. Note that on versions lacking
     `transaction_timeout`, statement + idle timeouts alone do not strictly
     bound total transaction duration (many short statements can sum past
     GRACE) — which is why the application deadline, not the DB settings, is
     the primary guarantee.
  Each API write is one short transaction (D8), so 2 s is generous. A write
  killed by either layer simply fails and the client retries (at-least-once
  writes are handled by ADR 0011 idempotency).
- Residual risk: if timeout enforcement were misconfigured and a transaction
````

### Evidence 4: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

### Evidence 5: Release connection before sleeping patch

[Source, lines 1–1](./fixtures#retry-patch) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

retrieved evidence. Excerpt SHA-256: `9a6111e7015c748b3a72f44d9a5192ed27a24d98226d9b4f23a38c1a627c3dcc`.

````text
Patch summary: move connection release into the attempt scope, outside the backoff sleep. Add a regression test with 20 requests, a 10-connection pool, and a transient error. Verify that a waiting request acquires a released slot while other requests sleep.
````

Omissions: 26 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## agentdb

Status: **evidence_found**. Excerpts: 2693/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 161–174](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L161-L174) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `6b2ef72658e443609d6b0499c29a525d41b45f1e922fb6dc7e25614f4624b41e`.

````text
When PostgreSQL is unreachable or a pool acquire times out, the server
responds **503 with a `Retry-After` header** (seconds; default 5) and error
code `unavailable`. The server does not queue, buffer, or accept writes it
cannot durably commit — durability is the product (ADR 0000). The CLI treats
503 as retryable per D2 (reads always; writes because it always sends
idempotency keys), honoring `Retry-After` as the backoff floor. Health
endpoints reflect DB reachability so operators see the same truth clients do.

### D8. Network interruption mid-response

A client that sent a request and never saw the response learns nothing about
whether it committed — the classic two-generals gap. We do not close the gap;
we make it not matter:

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

### Evidence 3: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 140–150](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L140-L150) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `52bf98e14f8ea21f53a67b25e4ee6dca0a1565fe3161fb395129390829cfcfa2`.

````text
     `statement_timeout` and `idle_in_transaction_session_timeout` to
     **2 seconds** on its write pool, and on PostgreSQL ≥ 17 **must** also set
     `transaction_timeout=2s`. Note that on versions lacking
     `transaction_timeout`, statement + idle timeouts alone do not strictly
     bound total transaction duration (many short statements can sum past
     GRACE) — which is why the application deadline, not the DB settings, is
     the primary guarantee.
  Each API write is one short transaction (D8), so 2 s is generous. A write
  killed by either layer simply fails and the client retries (at-least-once
  writes are handled by ADR 0011 idempotency).
- Residual risk: if timeout enforcement were misconfigured and a transaction
````

### Evidence 4: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

### Evidence 5: Release connection before sleeping patch

[Source, lines 1–1](./fixtures#retry-patch) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

retrieved evidence. Excerpt SHA-256: `9a6111e7015c748b3a72f44d9a5192ed27a24d98226d9b4f23a38c1a627c3dcc`.

````text
Patch summary: move connection release into the attempt scope, outside the backoff sleep. Add a regression test with 20 requests, a 10-connection pool, and a transient error. Verify that a waiting request acquires a released slot while other requests sleep.
````

Omissions: 26 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## fts_pgvector

Status: **evidence_found**. Excerpts: 2693/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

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

### Evidence 2: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 161–174](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L161-L174) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `6b2ef72658e443609d6b0499c29a525d41b45f1e922fb6dc7e25614f4624b41e`.

````text
When PostgreSQL is unreachable or a pool acquire times out, the server
responds **503 with a `Retry-After` header** (seconds; default 5) and error
code `unavailable`. The server does not queue, buffer, or accept writes it
cannot durably commit — durability is the product (ADR 0000). The CLI treats
503 as retryable per D2 (reads always; writes because it always sends
idempotency keys), honoring `Retry-After` as the backoff floor. Health
endpoints reflect DB reachability so operators see the same truth clients do.

### D8. Network interruption mid-response

A client that sent a request and never saw the response learns nothing about
whether it committed — the classic two-generals gap. We do not close the gap;
we make it not matter:

````

### Evidence 3: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 140–150](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L140-L150) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `52bf98e14f8ea21f53a67b25e4ee6dca0a1565fe3161fb395129390829cfcfa2`.

````text
     `statement_timeout` and `idle_in_transaction_session_timeout` to
     **2 seconds** on its write pool, and on PostgreSQL ≥ 17 **must** also set
     `transaction_timeout=2s`. Note that on versions lacking
     `transaction_timeout`, statement + idle timeouts alone do not strictly
     bound total transaction duration (many short statements can sum past
     GRACE) — which is why the application deadline, not the DB settings, is
     the primary guarantee.
  Each API write is one short transaction (D8), so 2 s is generous. A write
  killed by either layer simply fails and the client retries (at-least-once
  writes are handled by ADR 0011 idempotency).
- Residual risk: if timeout enforcement were misconfigured and a transaction
````

### Evidence 4: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

### Evidence 5: Release connection before sleeping patch

[Source, lines 1–1](./fixtures#retry-patch) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

retrieved evidence. Excerpt SHA-256: `9a6111e7015c748b3a72f44d9a5192ed27a24d98226d9b4f23a38c1a627c3dcc`.

````text
Patch summary: move connection release into the attempt scope, outside the backoff sleep. Add a regression test with 20 requests, a 10-connection pool, and a transient error. Verify that a waiting request acquires a released slot while other requests sleep.
````

Omissions: 32 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## fts_agentdb

Status: **evidence_found**. Excerpts: 2693/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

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

### Evidence 2: ADR 0011 — Failure, Concurrency, and Idempotency Semantics

[Source, lines 161–174](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0011-failure-concurrency-idempotency.md#L161-L174) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `6b2ef72658e443609d6b0499c29a525d41b45f1e922fb6dc7e25614f4624b41e`.

````text
When PostgreSQL is unreachable or a pool acquire times out, the server
responds **503 with a `Retry-After` header** (seconds; default 5) and error
code `unavailable`. The server does not queue, buffer, or accept writes it
cannot durably commit — durability is the product (ADR 0000). The CLI treats
503 as retryable per D2 (reads always; writes because it always sends
idempotency keys), honoring `Retry-After` as the backoff floor. Health
endpoints reflect DB reachability so operators see the same truth clients do.

### D8. Network interruption mid-response

A client that sent a request and never saw the response learns nothing about
whether it committed — the classic two-generals gap. We do not close the gap;
we make it not matter:

````

### Evidence 3: ADR 0005 — Persistence, Ordering, and Cursor Model

[Source, lines 140–150](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0005-persistence-ordering-cursors.md#L140-L150) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `52bf98e14f8ea21f53a67b25e4ee6dca0a1565fe3161fb395129390829cfcfa2`.

````text
     `statement_timeout` and `idle_in_transaction_session_timeout` to
     **2 seconds** on its write pool, and on PostgreSQL ≥ 17 **must** also set
     `transaction_timeout=2s`. Note that on versions lacking
     `transaction_timeout`, statement + idle timeouts alone do not strictly
     bound total transaction duration (many short statements can sum past
     GRACE) — which is why the application deadline, not the DB settings, is
     the primary guarantee.
  Each API write is one short transaction (D8), so 2 s is generous. A write
  killed by either layer simply fails and the client retries (at-least-once
  writes are handled by ADR 0011 idempotency).
- Residual risk: if timeout enforcement were misconfigured and a transaction
````

### Evidence 4: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

### Evidence 5: Release connection before sleeping patch

[Source, lines 1–1](./fixtures#retry-patch) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

retrieved evidence. Excerpt SHA-256: `9a6111e7015c748b3a72f44d9a5192ed27a24d98226d9b4f23a38c1a627c3dcc`.

````text
Patch summary: move connection release into the attempt scope, outside the backoff sleep. Add a regression test with 20 requests, a 10-connection pool, and a transient error. Verify that a waiting request acquires a released slot while other requests sleep.
````

Omissions: 32 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## Review prompts

Would these excerpts change how you start the task? Which useful source is missing? Which included material is distracting or stale? Are the correction and artifact context sufficient?
