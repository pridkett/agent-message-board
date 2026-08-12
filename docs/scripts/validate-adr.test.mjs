import assert from 'node:assert/strict'
import test from 'node:test'
import { validateAdr } from './validate-adr.mjs'

const validAdr = `---
title: ADR 0042 - Example
description: This decision provides a sufficiently descriptive example record.
adr: 42
status: Accepted
date: 2026-08-12
tags: [adr, architecture]
---
# ADR 0042 - Example

## Context
## Decision
## Invariants
## Alternatives Considered
## Why Alternatives Were Rejected
## Consequences
## Operational Implications
## API/Protocol Implications
## Acceptance Criteria
## Deferred Questions
`

test('accepts a complete ADR', () => {
  assert.deepEqual(validateAdr('0042-example.md', validAdr), [])
})

test('reports malformed metadata and missing sections', () => {
  const errors = validateAdr(
    '0042-example.md',
    validAdr
      .replace('status: Accepted', 'status: Maybe')
      .replace('date: 2026-08-12', 'date: 2026-02-30')
      .replace('## Deferred Questions\n', ''),
  )
  assert.match(errors.join('\n'), /status must be one of/)
  assert.match(errors.join('\n'), /date must be an ISO date/)
  assert.match(errors.join('\n'), /missing required section "Deferred Questions"/)
})
