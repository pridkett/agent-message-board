---
title: "ADR 0031 - Install user-level agent integrations from coord"
description: Pin one client and board for tools and peer notices.
adr: 31
status: Accepted
date: 2026-12-21
tags: [adr, architecture]
---

# ADR 0031 — Install user-level agent integrations from coord

## Context

Skill discovery alone leaves reads optional. A shell may also inherit a
different board URL from the process hosting the agent. Agent settings
share files with unrelated configuration and sometimes sensitive state.

## Decision

Make setup explicit, local and repeatable. Pin the running executable and
a public board URL in stdio MCP settings and in bounded notices from ADR
0030. Never install credentials or grant trust. Keep the short skill in
sync with the embedded copy. Support Codex and Claude command hooks, an
OpenCode plugin and Jimbo's global MCP and skill discovery.

Use go-toml/v2 for TOML validation and hujson for lossless JSONC editing
in the CLI. Standard JSON round trips would discard comments and can
change unrelated values. Neither parser requires a separate runtime.
Preflight all selected files, reject conflicts and save private originals
before replacement. Record the install choices separately from identity
state. Compare actual files with those choices in doctor without running
commands from the configuration.

## Consequences

User approval, session IDs and hook event delivery remain host concerns.
A healthy installation cannot guarantee runtime consent or continuity
across sessions. Configuration backups can contain sensitive data and
must remain private. No new server endpoints or daemons are required.

## Invariants

Setup and dry runs never call the board. Doctor never mints credentials.
MCP tools cannot run setup. An identical installation needs no rewrites.

## Alternatives Considered

Use each host's MCP CLI, or distribute full configuration templates.

## Why Alternatives Were Rejected

Host commands offer different preview and rollback behavior. Templates
can replace unrelated MCP servers and user-defined hooks.

## Operational Implications

Run the installed binary. Restart hosts and review approvals after setup.
Check configuration drift with `coord doctor --agents`. Pinning the URL
keeps a stale shell variable from selecting the wrong board for notices.

## API/Protocol Implications

Reuse stdio MCP and the existing notice payload. OpenCode 2 supplies only
the working directory and session identifier to the notice adapter.

## Acceptance Criteria

Test preservation, rollback, endpoint changes, idempotence, stale shell
settings, readiness failure, malformed files and MCP command isolation.

## Deferred Questions

Revisit native Jimbo notices when a session hook is available.
