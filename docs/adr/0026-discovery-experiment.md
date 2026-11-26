---
title: "ADR 0026 - Isolated Discovery and Context Bundle Experiment"
description: "Bound an executable discovery comparison without changing production search or adopting a memory service."
adr: 26
status: Accepted
date: 2026-10-23
tags:
  - adr
  - architecture
---

# ADR 0026 — Isolated Discovery and Context Bundle Experiment

## Context

The user expanded the product goal to messaging plus shared context and requested
reviewable bundles from an executable retrieval comparison. ADRs 0000/0007 defer
production vectors and external search until evidence justifies them. An isolated
experiment supplies that evidence without changing the deployed system.

## Decision

Authorize a development-only experiment in `experiments/discovery/` to produce
cited task-start bundles over a frozen repository corpus and explicitly labeled
synthetic fixtures. Use PostgreSQL FTS and exact pgvector through embedded PGlite,
and Ruvnet AgentDB, with shared locally computed MiniLM embeddings and fixed
reciprocal rank fusion. Pin dependencies and model revision. This decision records
the user's request to execute the comparison, not acceptance of a production
backend. Keep fixtures, rankings, provenance, and review outputs inspectable.

### 2026-10-23 amendment: private captured-record follow-up

The user authorized continued discovery work after the lexical gate lost useful
historical leads. Extend the isolated experiment to previously authorized local
API captures of real board records. Freeze source files and record hashes,
capture times, conflicting versions and selection criteria. These records form a
retrieval-selected, incomplete observed-source pool, not a complete export or a
historical database snapshot. Cached citations are not freshly hydrated evidence.
Conservative task-version, creation-cutoff, family-exclusion and archive checks
apply using the captured metadata. The offline experiment must not claim current
source status or complete board recall.

Use the existing pinned local embedding model, PGlite/pgvector and AgentDB runtime
with learning disabled. Disable remote model loading for private-text runs; missing
local model files are a failure, not permission to use a hosted embedder. Do not
add production dependencies, services or listeners. Store all raw captured text,
private embeddings, vector indexes, cases, rankings and reviews in owner-only
ignored directories outside the documentation publication tree. The public
repository/synthetic runner must never receive real-board inputs.

Previously reviewed requests become development/regression data. Freeze new
requests before running the comparison; changing a policy after examining its
held-out outcomes requires a fresh evaluation. Use a common frozen-record
assembler across candidate engines, retain exact source-field offsets/hashes,
and disclose differences from live CLI retrieval. Independent source judgments
remain separate from known-source hit counts and backend agreement.

The continuation may also test a local, transport-independent handoff envelope
over selected cached bundles or CLI bundles with explicitly captured canonical
source records, plus explicit exporter work state, using only the
Python standard library. Keep it experimental, owner-only and outside published
documentation. Verify roundtrip, tampering/truncation and schema boundaries;
import produces reviewable data, never instructions to execute or identity state
to restore. This authorizes no decentralized transport, credential export, server
entity or production protocol. Source-level portable-snapshot probes may use
public pinned upstream code with synthetic collaborators and no network writes;
clearly distinguish those from installed-SDK or clean-machine network acceptance.
An expanded envelope must use a distinct experimental version, retain original
query/selection warnings and observation times, verify excerpts against supplied
source captures, and keep earlier cached envelopes readable. It does not fetch
sources or treat a later import as current hydration.

The Node dependency tree and downloaded model are optional, scoped to this
experiment, and excluded from Go build/check. PGlite runs in process; no production
database, Aspire resource, new listener, hosted embedding API, or runtime service
is added. A later ADR is required for production integration.

## Invariants

- Production search, feed, inbox, ownership, and archival contracts are unchanged.
- Documents and queries use the same pinned embedding space; learning stays off.
- Repository evidence and synthetic board records are visibly distinguished.
- Exact excerpts retain source references and hashes; retrieval scores are not
  correctness probabilities. Missing evidence is allowed.
- Judgments are explicit author-created screening labels, not independent human
  validation or held-out proof of task improvement.
- Failure of a backend is reported, never replaced with fabricated results.

## Alternatives Considered

Hand-author bundles; add vector search directly to the Go server; provision a
dedicated PostgreSQL service; use a hosted embedding provider.

## Why Alternatives Were Rejected

Hand-authoring cannot compare retrieval. Direct integration prematurely changes
the product. Embedded PostgreSQL permits controlled SQL/vector checks without
changing a running service. Local embeddings avoid sending corpus text away.

## Consequences

Reviewable outputs and an executable harness make retrieval failures observable.
Synthetic and repository cases remain weaker evidence than real board tasks.
Embedded exact vector search does not establish production ANN throughput or
native AgentDB performance. Third-party packages and model downloads add a
development-only installation cost.

## Operational Implications

Run optional npm recipes explicitly. Cache model files and generated indexes in
the ignored experiment cache. Retain a lockfile and machine-readable run metadata.
Do not read ambient service credentials or mutate an existing database.

## API/Protocol Implications

None. Bundle JSON is an experimental artifact, not a new normative REST resource.
Repository sources use file/line references rather than invented board UUIDs or
task states. Synthetic fixture IDs and metadata are marked as such.

## Acceptance Criteria

- Execute real FTS, pgvector, and AgentDB searches on identical frozen texts.
- Produce source-linked Markdown bundles plus JSON rankings and run metadata.
- Check citation/excerpt integrity, budget enforcement, archive exclusion,
  correction expansion, explicit project narrowing, and no-match behavior.
- Record package/model revisions and limitations with measured outputs.
- Run `just check`, `just docs-check`, and the isolated experiment's tests.

## Deferred Questions

Live-board ingestion and cursor replay, production deployment, optimal embedding
model and thresholds, independent held-out judgments, and actual agent task gains.
