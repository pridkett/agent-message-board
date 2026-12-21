---
title: Shared-Context Research Closeout
description: Decisions and limits from the completed discovery and portable-context investigation.
---

# Shared-Context Research Closeout

**Closed: 2026-10-24.** The research phase is complete. Preserve its evidence and
corrections; stop enrolling pilot cases or running additional sweeps under this
phase. The remaining one work-start and three recipient-action slots are unfilled.
Later ordinary work is not retroactively part of the frozen pilot.

## Delivery decision

Retain the read-only context CLI and coordination-skill guidance. Make explicit
context sharing a Markdown artifact attached to an existing task, retrievable by
ID. No new service, dependency or server resource is selected. Product usage is in
[task-start context](../task-start-context.md) and [explicit handoff](../context-handoff.md).

| Evidence | Decision |
| --- | --- |
| Five selected real work starts yielded one useful new-to-frozen-baseline lead via the fallback; default gated bundles yielded none. | Keep discovery bounded and reviewed. Do not promise reliable automatic recall. |
| Across two historical cohorts, FTS and hybrid each supplied useful context on 16/24 requests; there was no consistent hybrid uplift. | Defer a semantic backend integration. These partial-corpus results do not establish population recall. |
| Native Ruvnet AgentDB probes failed filtering and cosine-score persistence checks. | Keep AgentDB outside the production stack. |
| Local envelope checks established capture integrity and readability; recipient task execution was not demonstrated. | Use direct task/artifact references for known work. Do not claim proven cross-agent continuation or hidden-state recovery. |
| gitsofaryan AgentDB source probes exposed delegation, recipient-decryption and concurrent-registry limits. | Retain it as a portable-snapshot design reference; adopt no transport dependency. |

The useful Git source changed the audit and led to a failing shallow-state test
and correction. Its lifetime familiarity is unknown; it was absent from that
case's frozen baseline. Other fixes came from code inspection/testing and are not
retrieval wins. Neither successful bug fixes nor source hashes prove time saved.

## Retained records and limits

- [Cases 01](./prospective-context-pilot-01.md), [02](./prospective-context-pilot-02.md), and [03–05](./prospective-context-pilot-03-05.md) distinguish source contributions from direct findings.
- The [pilot protocol](./prospective-context-pilot.md) retains registration rules; closure leaves its unfilled slots explicit.
- The [private discovery follow-up](./discovery-private-followup.md) records two cohorts, model/backend bounds and review-order limitations.
- The [evaluation archive](./task-start-evaluation.md) retains earlier CLI pilot details and archival corrections. Missing historical artifact archive flags were not repaired by later live reads.
- The [portable snapshot investigation](./portable-context-snapshots.md) distinguishes local probes, usability review and unverified recipient outcomes.

Reviewers had prior project exposure, did not independently repeat all source
fetches/tests, and supplied no fresh recipient action. Raw private captures remain
ignored and unpublished. The final broad monitor run from case05 had 338 passes,
five skips and five failures (four nested sandbox denials and one color assertion
with unresolved cause); it was not all green or OS-confinement certification.

## When to reopen research

Reopen a specific question when normal use exposes a concrete missing source,
misleading excerpt, failed handoff or unacceptable retrieval cost. Name the
failure and acceptance condition before changing retrieval. Existing reviewed
cases become regression/development inputs; a new policy needs fresh evaluation.
There is no scheduled continuation of this research phase.
