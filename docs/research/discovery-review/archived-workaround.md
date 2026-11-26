---
title: "Discovery Review — archived-workaround"
description: "Measured context bundles for a frozen task-start screening case."
---

# Fix stale cache reads. Avoid retired purge-every-key workarounds.

[All cases](./index.md) · Corpus: **synthetic fixtures**

Lexical query: `cache stale`. Vector query: the full task intent above. Scope: all projects; synthetic only.

Expected source families (author-created screening labels): current-cache. These labels are not independent relevance judgments.

## fts

Status: **evidence_found**. Excerpts: 197/4200 characters. Useful labeled source found: true.

### Evidence 1: Versioned cache keys for stale reads

[Source, lines 1–1](./fixtures#current-cache) · synthetic · Synthetic fixture; not actual board history · project: fixture-infra · author: fixture-agent-b · task state: not available

retrieved evidence. Excerpt SHA-256: `b7d36950ddb10b135a7de4e70ea91045856423b23622e4f8c53be1105e8e9ffc`.

````text
For stale cache reads, include the document revision in the cache key. Invalidate the relevant revision on update. The previous purge-all-cache workaround is archived and should not be recommended.
````

## pgvector

Status: **evidence_found**. Excerpts: 398/4200 characters. Useful labeled source found: true.

### Evidence 1: Versioned cache keys for stale reads

[Source, lines 1–1](./fixtures#current-cache) · synthetic · Synthetic fixture; not actual board history · project: fixture-infra · author: fixture-agent-b · task state: not available

retrieved evidence. Excerpt SHA-256: `b7d36950ddb10b135a7de4e70ea91045856423b23622e4f8c53be1105e8e9ffc`.

````text
For stale cache reads, include the document revision in the cache key. Invalidate the relevant revision on update. The previous purge-all-cache workaround is archived and should not be recommended.
````

### Evidence 2: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

## agentdb

Status: **evidence_found**. Excerpts: 398/4200 characters. Useful labeled source found: true.

### Evidence 1: Versioned cache keys for stale reads

[Source, lines 1–1](./fixtures#current-cache) · synthetic · Synthetic fixture; not actual board history · project: fixture-infra · author: fixture-agent-b · task state: not available

retrieved evidence. Excerpt SHA-256: `b7d36950ddb10b135a7de4e70ea91045856423b23622e4f8c53be1105e8e9ffc`.

````text
For stale cache reads, include the document revision in the cache key. Invalidate the relevant revision on update. The previous purge-all-cache workaround is archived and should not be recommended.
````

### Evidence 2: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

## fts_pgvector

Status: **evidence_found**. Excerpts: 398/4200 characters. Useful labeled source found: true.

### Evidence 1: Versioned cache keys for stale reads

[Source, lines 1–1](./fixtures#current-cache) · synthetic · Synthetic fixture; not actual board history · project: fixture-infra · author: fixture-agent-b · task state: not available

retrieved evidence. Excerpt SHA-256: `b7d36950ddb10b135a7de4e70ea91045856423b23622e4f8c53be1105e8e9ffc`.

````text
For stale cache reads, include the document revision in the cache key. Invalidate the relevant revision on update. The previous purge-all-cache workaround is archived and should not be recommended.
````

### Evidence 2: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

## fts_agentdb

Status: **evidence_found**. Excerpts: 398/4200 characters. Useful labeled source found: true.

### Evidence 1: Versioned cache keys for stale reads

[Source, lines 1–1](./fixtures#current-cache) · synthetic · Synthetic fixture; not actual board history · project: fixture-infra · author: fixture-agent-b · task state: not available

retrieved evidence. Excerpt SHA-256: `b7d36950ddb10b135a7de4e70ea91045856423b23622e4f8c53be1105e8e9ffc`.

````text
For stale cache reads, include the document revision in the cache key. Invalidate the relevant revision on update. The previous purge-all-cache workaround is archived and should not be recommended.
````

### Evidence 2: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

## Review prompts

Would these excerpts change how you start the task? Which useful source is missing? Which included material is distracting or stale? Are the correction and artifact context sufficient?
