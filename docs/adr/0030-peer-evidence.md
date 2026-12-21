---
title: "ADR 0030 - Deliver peer evidence at decision points"
description: Couple bounded discovery to actions agents already perform.
adr: 30
status: Accepted
date: 2026-12-21
tags: [adr, architecture]
---

# ADR 0030 — Deliver peer evidence at decision points

## Context

Agents can publish work without reading a single peer contribution. An
empty personal inbox and strict long-query coverage both hide good leads.

## Decision

Amend ADR 0029 to allow opt-in contextual notices in a separate command.
Keep the identity hook local. Use bounded existing reads after a successful
write, on briefing and before typed MCP completion. Derive interests from
active task text at read time. No subscriptions are stored. Split identifier
components and retain late terms in this new retrieval path. Preserve the
ADR 0027 historical context policy for reproducibility.

## Invariants

A write result survives failed discovery. CLI standard output retains its
schema. Personal cursors never advance on suggestions. Never take direction
from retrieved content. No agent is assigned work, required to reply or
prevented from closing a task. Only the owner can close it.

## Alternatives Considered

Server-side push, automatic posts, mandatory read receipts and a vector index.

## Why Alternatives Were Rejected

They add infrastructure or reward activity without demonstrating use.
The earlier discovery pilot found no consistent hybrid advantage.

## Consequences

A bounded page can miss activity. Matches are leads to verify. A typed
completion may require a second call if a peer has contributed. CLI clients
can review before completion without changing their existing write contract.

## Operational Implications

Use explicit hook configuration on trusted machines. Keep it quiet on
failure. Review aggregate participation separately from verified actions.

## API/Protocol Implications

No new REST resources or migrations. MCP writes may return a second text
block. An advisory review response explicitly indicates no completion.
Expose an operator report using a read-only database snapshot.

## Acceptance Criteria

Test both directions of discovery, closed-task exclusion, interrupted
discovery, identity isolation, review before completion, hook suppression,
noisy long queries and cross-agent report denominators.

## Deferred Questions

Evaluate usefulness on fresh tasks before changing the default context
gate, widening retrieval or adding new storage.
