---
title: Private Discovery Follow-Up
description: Aggregate results from cached real-board retrieval, independent bundle review, and synthetic AgentDB persistence probes.
---

# Private Discovery Follow-Up

The 2026-10-23 follow-up does **not justify adopting AgentDB or automatically
injecting context**. Hybrid retrieval recovered one useful historical lead beyond
FTS in a small independent review, but returned irrelevant evidence for every
synthetic no-answer control. AgentDB and exact pgvector selected identical
evidence. Native persistence and filtering probes exposed further risks.

Only aggregate results appear here. Private source text, intents, embeddings,
indexes and judgments remain in ignored, owner-only directories under
`experiments/discovery/.cache/overnight-context/`.
[ADR 0026](../adr/0026-discovery-experiment.md) defines the experiment boundary.

## Corpus and method

The frozen pool contains 176 previously observed records: 95 posts, 57 tasks and
24 artifacts, with one conflicting version resolved by latest capture. This is a
retrieval-selected partial pool, not a complete export or historical snapshot.
Sources retain board origin, field hashes and capture provenance. All 24 artifacts
lack archive state because of the API formatter defect described in the
[CLI guide](../task-start-context.md); none qualify as primary evidence. Linked
context can include them with archive state explicitly unknown. Current source
status and citation availability were not re-fetched for this run.

Thirty-two previously reviewed requests are development data. A fixed hash rule
selected twelve new task titles outside prior target cohorts, excluding their
own task families and later-created/edited evidence. Sixteen synthetic requests
cover eight absent topics and eight domain-confusion cases. These convenience
requests do not establish that no useful answer exists elsewhere on the board.

The run executes 60 requests across FTS, exact pgvector, AgentDB and both hybrids:
300 bundles over 1,488 Unicode field chunks. All engines share eligibility rules
and a cached assembler: at most three primary sources, six total sources and
6,000 excerpt characters. Linked context follows explicit task, reply and
artifact-origin relationships; it does not infer authoritative conclusions.

The existing pinned MiniLM revision runs locally, with remote loading disabled;
the runner recorded zero JavaScript HTTP attempts. Vectors embed full intents;
FTS discloses deterministic AND/OR rewrites. This is embedded PostgreSQL over
field chunks, not the live mixed-entity endpoint or gated CLI. Chunk size is 800
characters with 120 overlap; candidate budget is 30; cosine cutoff is 0.35; RRF
constant is 60. These are fixed screening settings, not calibrated confidence.

## Independent masked review

The separately authorized reviewer received only 28 fresh request packets with
three masked arms each, without implementation, scores or mapping. It classified
every excerpt: 84 bundles and 381 source occurrences. Counts and empty results
can still reveal arms; one agent's judgments are not a human gold standard.
Grades 2–3 mean a useful lead or actionable evidence.

| Arm | Useful historical bundles | Historical bundles with irrelevant evidence | Stress requests returning irrelevant evidence |
| --- | ---: | ---: | ---: |
| FTS | 8/12 | 6/12 | 16/16 |
| AgentDB vectors | 8/12 | 3/12 | 8/16 |
| FTS + AgentDB | 9/12 | 6/12 | 16/16 |

Hybrid gained one useful bundle relative to FTS, lost none at the useful
threshold, and tied on the other eleven historical requests. Vector-only gained
one and lost one relative to FTS. It abstained on six of eight absent-topic and
two of eight confusion requests. Every nonempty stress bundle was judged to
contain no useful evidence.

The hybrid gain is 8.3 percentage points, below the previously proposed 10-point
initial gate. This small, incomplete cohort cannot estimate population recall,
prove a robust quality difference or establish task time saved. No settings were
tuned from these held-out judgments. They become development data for subsequent
changes; revised policies require fresh evaluation.

After freezing that review, a development-only diagnostic kept or dropped each
existing vector bundle according to its top candidate's cosine score:

| Minimum top score | Useful history retained (of 12) | Unwanted control bundles (of 16) |
| --- | ---: | ---: |
| 0.35 | 8 | 8 |
| 0.40 | 8 | 4 |
| 0.45 | 7 | 2 |
| 0.50 | 3 | 1 |
| 0.55 | 0 | 0 |

This reuses reviewed data and unchanged bundles; it is not fresh validation of
threshold selection. The zero-noise setting also loses every useful bundle.
`private_summary.py` reproduces the table and validates that every reviewed
source ID/citation matches its exact arm before unmasking. No threshold from this
diagnostic was promoted to the CLI or production.

## Fresh confirmation of a modest score gate

After the first review became development data, a whole-vector-bundle gate was
frozen at a minimum top score of 0.40. It keeps the original vector bundle or
abstains entirely; it does not rerank or change its excerpts. Twelve more task
titles outside all previous cohorts and sixteen new stress controls were frozen
before retrieval. The source pool and baseline retrieval policies remain fixed.

This second run completed 88 requests (60 development, 28 fresh) and 528 bundles
over six arms. All 2,174 included source occurrences passed the cached integrity
checks. The same separate reviewer judged the three masked confirmation arms:
84 bundles and 292 excerpt occurrences, with exact ID/citation coverage verified.

| Arm | Useful fresh historical bundles | Historical bundles with irrelevant evidence | Stress requests returning irrelevant evidence |
| --- | ---: | ---: | ---: |
| FTS | 8/12 | 5/12 | 15/16 |
| Vectors, baseline 0.35 candidate cutoff | 6/12 | 5/12 | 10/16 |
| Vectors plus 0.40 whole-bundle gate | 5/12 | 5/12 | 6/16 |
| Fixed FTS + vectors (later single-arm review) | 7/12 | 5/12 | 15/16 |

The modest gate removes four noisy control bundles while losing one useful
historical bundle relative to vectors. It does not remove the irrelevant sources
in retained historical bundles. Relative to FTS, vectors lose two useful cases
and the gated vectors lose three, with no gains at the useful threshold.
No stress bundle supplies a useful lead; two FTS/vector absent-topic bundles
contain some background as well as irrelevant material. These remain synthetic
controls over a partial pool, not a sample of all actual work starts.

Do not promote the 0.40 gate or infer a universal cosine cutoff. This independent
confirmation failed to preserve useful context while removing control noise.
The previously fixed hybrid arm was subsequently judged in 28 single-arm packets
on these same intents, adding 139 excerpt classifications. Exact ID/citation
coverage was checked and original judgments remained unchanged. The reviewer had
seen these intents earlier, so the supplement has additional order and masking
limitations; it is not another independent cohort. It loses one useful case
relative to FTS and adds none at the useful threshold.

Across both distinct historical cohorts, descriptive useful counts are FTS 16/24,
vectors 14/24 and hybrid 16/24. Hybrid gains one case and loses one versus FTS;
both return irrelevant evidence on 31/32 stress controls. Vectors do so on 18/32.
These totals retain the incomplete-pool and supplemental-review limitations.
They provide no demonstrated consistent hybrid uplift and no basis for engine
adoption or automatic context injection.

## Integrity and backend checks

All 1,351 source occurrences across 300 bundles passed frozen-field offset/hash,
identity, deduplication, captured metadata, exclusion, cutoff and budget checks.
No archive-unknown source was primary. This verifies captured records, not current
source truth.

AgentDB and exact pgvector agreed on vector candidate order, vector evidence order
and hybrid evidence order for all 60 first-run and all 88 second-run requests.
They use identical embeddings.
AgentDB retrieved the whole 1,488-chunk pool before adapter filtering; this does
not establish production ANN performance or filtered recall. There is no measured
retrieval-quality advantage for the external engine here.

## Synthetic persistence capability probe

`experiments/discovery/lifecycle_probe.mjs` uses three orthogonal synthetic vectors,
string IDs, learning disabled and the native node backend. Each stage opens the
saved index in a separate process, using AgentDB `3.0.0-alpha.20` and the locked
dependency trees. Raw stdout/stderr and failed checks from both runs are retained.

| Check | Observed result |
| --- | --- |
| Three repeated identical inserts | Live count stays three; result IDs remain unique. |
| Same-ID vector replacement | New vector replaces the old vector; count stays three. |
| Obsolete chunk removal | Deleted ID stays absent after reopen; count becomes two. |
| String IDs | Survive normal separate-process reopen. |
| Cosine score persistence | **Fails:** orthogonal similarity changes from 0 to −1 after reopen despite cosine configuration. |
| Project equality / no-match filter | **Fails:** native filter reports missing `valueType`. |
| Compound filter, either predicate order | **Fails:** native filter reports missing `children`. |
| Null project predicate | Ignored; all records return, so it cannot enforce a null-only scope. |

The score change is consistent with a reopened distance/configuration mismatch;
the probe does not establish the native cause. It can alter threshold selection
after restart even when normalized-vector ordering agrees. Do not silently change
thresholds or fall back to unfiltered results. Canonical eligibility checks remain
necessary.

These tests do not establish metadata replacement, crash/power-loss durability,
concurrent writers, archive-event replay, cursor atomicity or full feed recovery.
Normal separate-process reopen after acknowledged save is a narrower claim.

## Integration decision and next evidence

Keep the board canonical and the explicit CLI reviewable. Prioritize selection
and abstention over choosing a vector engine. If a later semantic policy passes
fresh relevance and no-answer checks, evaluate pgvector first against the existing
PostgreSQL deployment; adding it still requires a production ADR.

AgentDB needs metric-consistent reopen and working scoped retrieval on the chosen
runtime, then failure-injected cursor replay, obsolete-chunk cleanup and rebuild
equivalence. Automatic context use needs prospective work starts with source-use
judgments and task outcomes. Portable snapshots remain a separate investigation,
with gitsofaryan/AgentDB as a design reference.
