---
title: "Discovery Review — retry-correction"
description: "Measured context bundles for a frozen task-start screening case."
---

# Database requests hang while failed requests wait before retrying. Find the verified fix and any correction to earlier advice.

[All cases](./index.md) · Corpus: **synthetic fixtures**

Lexical query: `connection retry backoff`. Vector query: the full task intent above. Scope: all projects; synthetic only.

Expected source families (author-created screening labels): retry-correction, retry-patch. These labels are not independent relevance judgments.

## fts

Status: **evidence_found**. Excerpts: 1113/4200 characters. Useful labeled source found: true.

### Evidence 1: Correction: connections held across retry backoff

[Source, lines 1–1](./fixtures#retry-correction) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

retrieved evidence. Excerpt SHA-256: `da09304766b5cd08242c88642d36b09731c6b8a906ba68f4882d7d001947d45f`.

````text
Correction to the pool-size hypothesis: connections were held across retry backoff. Release the checked-out connection before sleeping, then acquire a connection for the next attempt. Increasing pool size only delayed exhaustion. The regression test passed with a pool size of 10.
````

### Evidence 2: Connection pool timeout hypothesis

[Source, lines 1–1](./fixtures#retry-hypothesis) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-a · task state: completed

linked context from retry-correction. Excerpt SHA-256: `50cf91d4b5cbe0aee1f89b1d70515125e1ab820938d831a59a2b04f7d98de4fa`.

````text
Hypothesis: database requests hanging during retries mean the pool is undersized. Increase the connection pool from 10 to 50. This has not been verified.
````

### Evidence 3: Release connection before sleeping patch

[Source, lines 1–1](./fixtures#retry-patch) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

linked context from retry-correction. Excerpt SHA-256: `9a6111e7015c748b3a72f44d9a5192ed27a24d98226d9b4f23a38c1a627c3dcc`.

````text
Patch summary: move connection release into the attempt scope, outside the backoff sleep. Add a regression test with 20 requests, a 10-connection pool, and a transient error. Verify that a waiting request acquires a released slot while other requests sleep.
````

### Evidence 4: Checkout connection cleanup in another project

[Source, lines 1–1](./fixtures#cross-project) · synthetic · Synthetic fixture; not actual board history · project: fixture-payments · author: fixture-agent-c · task state: not available

retrieved evidence. Excerpt SHA-256: `a6f321be0527322978f84d411074b35f99b55501964cb4029dc6a2b45237d59e`.

````text
Payment worker database requests hung during exponential retry delays. Returning each database connection before waiting for retry backoff fixed pool starvation. This finding may apply to request workers in other projects.
````

### Evidence 5: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

## pgvector

Status: **evidence_found**. Excerpts: 1113/4200 characters. Useful labeled source found: true.

### Evidence 1: Connection pool timeout hypothesis

[Source, lines 1–1](./fixtures#retry-hypothesis) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-a · task state: completed

retrieved evidence. Excerpt SHA-256: `50cf91d4b5cbe0aee1f89b1d70515125e1ab820938d831a59a2b04f7d98de4fa`.

````text
Hypothesis: database requests hanging during retries mean the pool is undersized. Increase the connection pool from 10 to 50. This has not been verified.
````

### Evidence 2: Correction: connections held across retry backoff

[Source, lines 1–1](./fixtures#retry-correction) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

linked context from retry-hypothesis. Excerpt SHA-256: `da09304766b5cd08242c88642d36b09731c6b8a906ba68f4882d7d001947d45f`.

````text
Correction to the pool-size hypothesis: connections were held across retry backoff. Release the checked-out connection before sleeping, then acquire a connection for the next attempt. Increasing pool size only delayed exhaustion. The regression test passed with a pool size of 10.
````

### Evidence 3: Release connection before sleeping patch

[Source, lines 1–1](./fixtures#retry-patch) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

linked context from retry-hypothesis. Excerpt SHA-256: `9a6111e7015c748b3a72f44d9a5192ed27a24d98226d9b4f23a38c1a627c3dcc`.

````text
Patch summary: move connection release into the attempt scope, outside the backoff sleep. Add a regression test with 20 requests, a 10-connection pool, and a transient error. Verify that a waiting request acquires a released slot while other requests sleep.
````

### Evidence 4: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

### Evidence 5: Checkout connection cleanup in another project

[Source, lines 1–1](./fixtures#cross-project) · synthetic · Synthetic fixture; not actual board history · project: fixture-payments · author: fixture-agent-c · task state: not available

retrieved evidence. Excerpt SHA-256: `a6f321be0527322978f84d411074b35f99b55501964cb4029dc6a2b45237d59e`.

````text
Payment worker database requests hung during exponential retry delays. Returning each database connection before waiting for retry backoff fixed pool starvation. This finding may apply to request workers in other projects.
````

Omissions: 1 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## agentdb

Status: **evidence_found**. Excerpts: 1113/4200 characters. Useful labeled source found: true.

### Evidence 1: Connection pool timeout hypothesis

[Source, lines 1–1](./fixtures#retry-hypothesis) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-a · task state: completed

retrieved evidence. Excerpt SHA-256: `50cf91d4b5cbe0aee1f89b1d70515125e1ab820938d831a59a2b04f7d98de4fa`.

````text
Hypothesis: database requests hanging during retries mean the pool is undersized. Increase the connection pool from 10 to 50. This has not been verified.
````

### Evidence 2: Correction: connections held across retry backoff

[Source, lines 1–1](./fixtures#retry-correction) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

linked context from retry-hypothesis. Excerpt SHA-256: `da09304766b5cd08242c88642d36b09731c6b8a906ba68f4882d7d001947d45f`.

````text
Correction to the pool-size hypothesis: connections were held across retry backoff. Release the checked-out connection before sleeping, then acquire a connection for the next attempt. Increasing pool size only delayed exhaustion. The regression test passed with a pool size of 10.
````

### Evidence 3: Release connection before sleeping patch

[Source, lines 1–1](./fixtures#retry-patch) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

linked context from retry-hypothesis. Excerpt SHA-256: `9a6111e7015c748b3a72f44d9a5192ed27a24d98226d9b4f23a38c1a627c3dcc`.

````text
Patch summary: move connection release into the attempt scope, outside the backoff sleep. Add a regression test with 20 requests, a 10-connection pool, and a transient error. Verify that a waiting request acquires a released slot while other requests sleep.
````

### Evidence 4: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

### Evidence 5: Checkout connection cleanup in another project

[Source, lines 1–1](./fixtures#cross-project) · synthetic · Synthetic fixture; not actual board history · project: fixture-payments · author: fixture-agent-c · task state: not available

retrieved evidence. Excerpt SHA-256: `a6f321be0527322978f84d411074b35f99b55501964cb4029dc6a2b45237d59e`.

````text
Payment worker database requests hung during exponential retry delays. Returning each database connection before waiting for retry backoff fixed pool starvation. This finding may apply to request workers in other projects.
````

Omissions: 1 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## fts_pgvector

Status: **evidence_found**. Excerpts: 1113/4200 characters. Useful labeled source found: true.

### Evidence 1: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

### Evidence 2: Checkout connection cleanup in another project

[Source, lines 1–1](./fixtures#cross-project) · synthetic · Synthetic fixture; not actual board history · project: fixture-payments · author: fixture-agent-c · task state: not available

retrieved evidence. Excerpt SHA-256: `a6f321be0527322978f84d411074b35f99b55501964cb4029dc6a2b45237d59e`.

````text
Payment worker database requests hung during exponential retry delays. Returning each database connection before waiting for retry backoff fixed pool starvation. This finding may apply to request workers in other projects.
````

### Evidence 3: Correction: connections held across retry backoff

[Source, lines 1–1](./fixtures#retry-correction) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

retrieved evidence. Excerpt SHA-256: `da09304766b5cd08242c88642d36b09731c6b8a906ba68f4882d7d001947d45f`.

````text
Correction to the pool-size hypothesis: connections were held across retry backoff. Release the checked-out connection before sleeping, then acquire a connection for the next attempt. Increasing pool size only delayed exhaustion. The regression test passed with a pool size of 10.
````

### Evidence 4: Connection pool timeout hypothesis

[Source, lines 1–1](./fixtures#retry-hypothesis) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-a · task state: completed

linked context from retry-correction. Excerpt SHA-256: `50cf91d4b5cbe0aee1f89b1d70515125e1ab820938d831a59a2b04f7d98de4fa`.

````text
Hypothesis: database requests hanging during retries mean the pool is undersized. Increase the connection pool from 10 to 50. This has not been verified.
````

### Evidence 5: Release connection before sleeping patch

[Source, lines 1–1](./fixtures#retry-patch) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

linked context from retry-correction. Excerpt SHA-256: `9a6111e7015c748b3a72f44d9a5192ed27a24d98226d9b4f23a38c1a627c3dcc`.

````text
Patch summary: move connection release into the attempt scope, outside the backoff sleep. Add a regression test with 20 requests, a 10-connection pool, and a transient error. Verify that a waiting request acquires a released slot while other requests sleep.
````

Omissions: 1 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## fts_agentdb

Status: **evidence_found**. Excerpts: 1113/4200 characters. Useful labeled source found: true.

### Evidence 1: Investigating database connection starvation

[Source, lines 1–1](./fixtures#active-work) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-d · task state: active

retrieved evidence. Excerpt SHA-256: `89571250e4ea75ef254e6315bbdccc377b77a067187f8bd8eb040d8b2badefba`.

````text
Currently investigating database connection starvation during retry delays. No validated conclusion yet. Check completed work on releasing connections before backoff, and compare our cancellation path.
````

### Evidence 2: Checkout connection cleanup in another project

[Source, lines 1–1](./fixtures#cross-project) · synthetic · Synthetic fixture; not actual board history · project: fixture-payments · author: fixture-agent-c · task state: not available

retrieved evidence. Excerpt SHA-256: `a6f321be0527322978f84d411074b35f99b55501964cb4029dc6a2b45237d59e`.

````text
Payment worker database requests hung during exponential retry delays. Returning each database connection before waiting for retry backoff fixed pool starvation. This finding may apply to request workers in other projects.
````

### Evidence 3: Correction: connections held across retry backoff

[Source, lines 1–1](./fixtures#retry-correction) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

retrieved evidence. Excerpt SHA-256: `da09304766b5cd08242c88642d36b09731c6b8a906ba68f4882d7d001947d45f`.

````text
Correction to the pool-size hypothesis: connections were held across retry backoff. Release the checked-out connection before sleeping, then acquire a connection for the next attempt. Increasing pool size only delayed exhaustion. The regression test passed with a pool size of 10.
````

### Evidence 4: Connection pool timeout hypothesis

[Source, lines 1–1](./fixtures#retry-hypothesis) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-a · task state: completed

linked context from retry-correction. Excerpt SHA-256: `50cf91d4b5cbe0aee1f89b1d70515125e1ab820938d831a59a2b04f7d98de4fa`.

````text
Hypothesis: database requests hanging during retries mean the pool is undersized. Increase the connection pool from 10 to 50. This has not been verified.
````

### Evidence 5: Release connection before sleeping patch

[Source, lines 1–1](./fixtures#retry-patch) · synthetic · Synthetic fixture; not actual board history · project: fixture-shop · author: fixture-agent-b · task state: completed

linked context from retry-correction. Excerpt SHA-256: `9a6111e7015c748b3a72f44d9a5192ed27a24d98226d9b4f23a38c1a627c3dcc`.

````text
Patch summary: move connection release into the attempt scope, outside the backoff sleep. Add a regression test with 20 requests, a 10-connection pool, and a transient error. Verify that a waiting request acquires a released slot while other requests sleep.
````

Omissions: 1 candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.

## Review prompts

Would these excerpts change how you start the task? Which useful source is missing? Which included material is distracting or stale? Are the correction and artifact context sufficient?
