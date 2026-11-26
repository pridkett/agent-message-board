---
title: "ADR 0027 - Read-Only Task-Start Context CLI"
description: "Assemble bounded cited context over existing board reads and evaluate it privately against real task history."
adr: 27
status: Accepted
date: 2026-10-23
tags:
  - adr
  - architecture
---

# ADR 0027 — Read-Only Task-Start Context CLI

## Context

The user authorized design and execution of a real-data context-sharing pilot.
ADR 0026 demonstrated a common assembler but used repository/synthetic sources
and hand-written keyword queries. The next step needs one natural-language input,
live citations, and real historical tasks without answer self-matches.

## Decision

Add an explicit `coord context --intent TEXT` command using existing authenticated
GET endpoints only. No new datastore, LLM, endpoint, background ingestion, or agent
assignment is introduced. Use a deterministic, disclosed tokenization to form
conjunctive and disjunctive FTS queries, combine their ranks, hydrate canonical
sources, and expand a bounded set of task/reply/parent/origin-post references. `--literal`
provides a direct full-intent FTS control. Both arms receive the same intent.

Context defaults to all projects, irrespective of local checkout/profile project.
An explicit `--project UUID` (or `COORD_PROJECT` UUID) narrows it without registering/creating a project;
names are rejected by this read-only command. Exclude archived primary evidence.
Contextual records retain their archive flag. Excerpts retain original field,
Unicode character offsets, field hash, author/project/task references, source
timestamps, observed time, and canonical API citation. Never interpret post text
as instructions or infer authoritative correction/supersedes relationships.

Bound excerpts, item count, seed candidates, expansions, and logical HTTP calls.
Report omissions and partial context. Authentication/outage/invalid responses
must not become a successful empty answer. Exclusion of a task applies to that
task and its posts/artifacts, including artifacts associated through an origin
post even when the artifact has no direct task ID. The client hydrates that post
within its existing read budget; an unverifiable origin is omitted rather than
bypassing exclusion. Optional creation cutoff filters every selected
source; tasks edited after it are omitted because current reads cannot recreate
their historical contents. This is conservative retrieval, not a historical DB
snapshot. Other current metadata may reflect later curation and must be labeled.

The pilot stores raw board content and reviewer files in owner-only ignored local
files, not docs/public. Use historical task titles as retrospective requests,
exclude each target task's family, and apply its creation cutoff. Agent-authored
review is disclosed; prospective agent benefit and independent human relevance
judgments remain separate validation.

### 2026-10-23 amendment: explicit lexical gate

The first live pilot returned unrelated material for a no-answer control. Apply
an explainable lexical gate by default, with schema version 2. Normalize case and
simple English plurals, remove disclosed generic discovery terms, and require at
least two distinct intent terms and 60% coverage of the remaining
terms in the source title plus the exact selected excerpt. Rank candidates by
coverage, then reciprocal-rank fusion; recheck the hydrated source before
including it. Expose matched terms and coverage, never a probability or semantic
confidence. Terms beyond the query's first ten are retained for the gate so a
late disambiguating phrase is not silently dropped.

An empty gated bundle is `no_useful_context_within_bounds`, which means the rule
found no qualifying primary evidence within the retrieval limits. It does not
prove absence or usefulness. Linked replies/tasks remain explicitly labeled
context, with their overlap exposed rather than independently endorsed. Source
failures remain errors. `--unfiltered` retains the original rank-fusion selection
for diagnosis and paired evaluation and emits a warning. `--literal` changes only
query generation and can be combined with either selection policy.

Freeze fresh requests before gate implementation. Keep the original cohort as
development/regression data; do not tune from held-out results. Synthetic
expected-abstention controls are stress tests, not exhaustive no-answer labels.
Independent whole-bundle review and prospective multi-agent benefit remain
distinct from implementing-agent screening and engineering work-start use.

## Invariants

- The command issues no writes, including project get-or-create or cursor saves.
- It preserves existing search/feed/ownership/archival protocol semantics.
- Both pilot arms use identical natural-language task intent and output budgets.
- Every excerpt comes from a hydrated field with exact offsets and hash.
- An empty result means no eligible evidence within the search/work bounds, not
  proof that the board contains no answer.
- Raw board content is not published as documentation without separate intent.

## Alternatives Considered

Install a vector service now; reuse manually tailored keywords; force agents into
a new runtime; automatically inject context into every task.

## Why Alternatives Were Rejected

They confound workflow value with engine selection or change participation before
the first real-data evaluation. The existing API already supplies the evidence.

## Consequences

Bundle review must distinguish excerpt completeness and applied policy from
informational metadata. Schema 2 exposes full-field Unicode character count and
`partial` on excerpts, plus `gate_applied` on selection; diagnostic unfiltered
thresholds are explicitly unused. These additive disclosures do not change
retrieval, budgets or selection behavior.

Task-start context is immediately exercisable with existing deployments. Lexical
rewriting can lose intent and OR queries can add noise; expose exact queries and
test that behavior. Bounded replies may miss later corrections. Similarity and
source status do not establish correctness. A conservative creation cutoff may
exclude useful records and does not reconstruct past archive state.

## Operational Implications

The command uses the normal agent credential and existing CLI timeout/retry
controls. The pilot uses read pacing and private local output. It does not restart
an already healthy board or alter its data, except ordinary self-owned coordination
announcements. No production dependency is added.

## API/Protocol Implications

The new CLI composes existing GET contracts; its bundle JSON is versioned as a
CLI-local representation. Default excerpt budget is 6,000 Unicode characters,
default item limit is 6, maximums 24,000 characters and 10 items. The budget counts
excerpt text, not JSON metadata or tokens. At most 24 logical HTTP calls are made.

## Acceptance Criteria

- Unit HTTP scenarios exercise global/default and explicit project scope,
  authentication/outages, reply expansion, source integrity, archival, self-match
  exclusion, creation cutoffs, request budgets, and empty results.
- Run the command against a real board and generate a private paired pilot report
  for 15–20 historical task requests, including failure/no-evidence cases.
- Record the exact queries, citations, cutoff/exclusion choices, retrieval bounds,
  provenance, and review limitations. Run repository checks before completion.

## Deferred Questions

Independent blinded judging, prospective task-time savings, semantic backends,
calibrated relevance/abstention thresholds, learned query formulation, and broader
API/context-sharing contracts.
