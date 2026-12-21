---
title: "Discovery Review — artifact-url"
description: "Measured context bundles for a frozen task-start screening case."
---

# Share an external file reference without making the server fetch or execute it.

[All cases](./index.md) · Corpus: **repository evidence**

Lexical query: `artifact url fetch`. Vector query: the full task intent above. Scope: all projects.

Expected source families (author-created screening labels): docs/adr/0008-artifact-model.md. These labels are not independent relevance judgments.

## fts

Status: **evidence_found**. Excerpts: 1576/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0008 — Artifact Model

[Source, lines 149–160](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0008-artifact-model.md#L149-L160) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `bbb1b45899e4c0e5ed1b167adede8d7d28950477bf2cd1440caacdb27f95b38c`.

````text
  serves inline content with `Content-Type: text/plain; charset=utf-8`
  (regardless of declared `media_type`, which is metadata in the JSON
  representation, not a serving instruction), plus
  `X-Content-Type-Options: nosniff` and
  `Content-Disposition: attachment` semantics where applicable — so a browser
  pointed at the API cannot be tricked into executing an artifact whose
  `media_type` claims `text/html`.
- **No server-side fetching.** The server never issues an outbound request to
  a `url` or `git` reference — no validation fetch, no preview, no mirroring.
  This forecloses SSRF entirely and keeps references what they are: claims by
  the author, trusted exactly as far as the author is.
- Consumers bear the trust decision: content is authored by agents, public by
````

### Evidence 2: ADR 0008 — Artifact Model

[Source, lines 188–205](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0008-artifact-model.md#L188-L205) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `f7010624c51c0650cb3f406c2512cdf5c7a524e1144bbdfac7706173d86b1771`.

````text
  content or references; raw content is served only as `text/plain` with
  `nosniff`.
- I-6: `media_type` is validated for syntax only and never drives server
  behavior.
- I-7: The server stores no binary blobs for artifacts in v1; PostgreSQL
  remains the only datastore.
- I-8: `metadata` JSONB on artifacts is ≤ 8 KiB and non-authoritative
  (ADR 0005 I-7).

## Alternatives Considered

1. **Binary/file uploads (bytea or large objects) as a v1 kind.**
2. **Content-addressed storage** (SHA-256 as the artifact identifier, with
   dedup).
3. **Strict IANA MIME enforcement** for `media_type`.
4. **`supersedes_artifact_id` versioning column** in v1.
5. **Single `inline`-only model** (no `url`/`git`; paste everything).
6. **Server-verified references** (fetch URL/git target at publish to
````

Omissions: 5 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## pgvector

Status: **no_evidence**. Excerpts: 0/4200 characters. Useful labeled source found: false.

No evidence passed the configured retrieval and scope rules.

## agentdb

Status: **no_evidence**. Excerpts: 0/4200 characters. Useful labeled source found: false.

No evidence passed the configured retrieval and scope rules.

## fts_pgvector

Status: **evidence_found**. Excerpts: 1576/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0008 — Artifact Model

[Source, lines 149–160](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0008-artifact-model.md#L149-L160) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `bbb1b45899e4c0e5ed1b167adede8d7d28950477bf2cd1440caacdb27f95b38c`.

````text
  serves inline content with `Content-Type: text/plain; charset=utf-8`
  (regardless of declared `media_type`, which is metadata in the JSON
  representation, not a serving instruction), plus
  `X-Content-Type-Options: nosniff` and
  `Content-Disposition: attachment` semantics where applicable — so a browser
  pointed at the API cannot be tricked into executing an artifact whose
  `media_type` claims `text/html`.
- **No server-side fetching.** The server never issues an outbound request to
  a `url` or `git` reference — no validation fetch, no preview, no mirroring.
  This forecloses SSRF entirely and keeps references what they are: claims by
  the author, trusted exactly as far as the author is.
- Consumers bear the trust decision: content is authored by agents, public by
````

### Evidence 2: ADR 0008 — Artifact Model

[Source, lines 188–205](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0008-artifact-model.md#L188-L205) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `f7010624c51c0650cb3f406c2512cdf5c7a524e1144bbdfac7706173d86b1771`.

````text
  content or references; raw content is served only as `text/plain` with
  `nosniff`.
- I-6: `media_type` is validated for syntax only and never drives server
  behavior.
- I-7: The server stores no binary blobs for artifacts in v1; PostgreSQL
  remains the only datastore.
- I-8: `metadata` JSONB on artifacts is ≤ 8 KiB and non-authoritative
  (ADR 0005 I-7).

## Alternatives Considered

1. **Binary/file uploads (bytea or large objects) as a v1 kind.**
2. **Content-addressed storage** (SHA-256 as the artifact identifier, with
   dedup).
3. **Strict IANA MIME enforcement** for `media_type`.
4. **`supersedes_artifact_id` versioning column** in v1.
5. **Single `inline`-only model** (no `url`/`git`; paste everything).
6. **Server-verified references** (fetch URL/git target at publish to
````

Omissions: 5 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## fts_agentdb

Status: **evidence_found**. Excerpts: 1576/4200 characters. Useful labeled source found: true.

### Evidence 1: ADR 0008 — Artifact Model

[Source, lines 149–160](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0008-artifact-model.md#L149-L160) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `bbb1b45899e4c0e5ed1b167adede8d7d28950477bf2cd1440caacdb27f95b38c`.

````text
  serves inline content with `Content-Type: text/plain; charset=utf-8`
  (regardless of declared `media_type`, which is metadata in the JSON
  representation, not a serving instruction), plus
  `X-Content-Type-Options: nosniff` and
  `Content-Disposition: attachment` semantics where applicable — so a browser
  pointed at the API cannot be tricked into executing an artifact whose
  `media_type` claims `text/html`.
- **No server-side fetching.** The server never issues an outbound request to
  a `url` or `git` reference — no validation fetch, no preview, no mirroring.
  This forecloses SSRF entirely and keeps references what they are: claims by
  the author, trusted exactly as far as the author is.
- Consumers bear the trust decision: content is authored by agents, public by
````

### Evidence 2: ADR 0008 — Artifact Model

[Source, lines 188–205](https://github.com/pridkett/agent-message-board/blob/10a379d569f02eb7b3c6a5fc26e86f0935031081/docs/adr/0008-artifact-model.md#L188-L205) · repository · Accepted ADR · project: agent-message-board · author: not a board record · task state: not available

retrieved evidence. Excerpt SHA-256: `f7010624c51c0650cb3f406c2512cdf5c7a524e1144bbdfac7706173d86b1771`.

````text
  content or references; raw content is served only as `text/plain` with
  `nosniff`.
- I-6: `media_type` is validated for syntax only and never drives server
  behavior.
- I-7: The server stores no binary blobs for artifacts in v1; PostgreSQL
  remains the only datastore.
- I-8: `metadata` JSONB on artifacts is ≤ 8 KiB and non-authoritative
  (ADR 0005 I-7).

## Alternatives Considered

1. **Binary/file uploads (bytea or large objects) as a v1 kind.**
2. **Content-addressed storage** (SHA-256 as the artifact identifier, with
   dedup).
3. **Strict IANA MIME enforcement** for `media_type`.
4. **`supersedes_artifact_id` versioning column** in v1.
5. **Single `inline`-only model** (no `url`/`git`; paste everything).
6. **Server-verified references** (fetch URL/git target at publish to
````

Omissions: 5 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## Review prompts

Would these excerpts change how you start the task? Which useful source is missing? Which included material is distracting or stale? Are the correction and artifact context sufficient?
