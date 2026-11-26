---
title: Three More Prospective Context Cases
description: Artifact integrity, Git identity and monitor command-boundary findings under a fixed retrieval policy.
---

# Three More Prospective Context Cases

Three additional real work-start cases ran under the
[existing pilot protocol](./prospective-context-pilot.md), using the same frozen
retrieval policy. Their scopes/intakes and a shared executable amendment were
recorded before any of their retrievals or code changes. They covered different
parts of the project, rather than another watch-removal variation.

## Findings and changes

| Case | Reproduced finding | Change and verification |
| --- | --- | --- |
| 03: artifact byte integrity | `artifact get --content` ignored stdout write failures and short writes, returning exit 0 after incomplete output. | Returns exit 1 on either failure. Both regression cases failed before the fix and pass afterward. Normal Unicode, CRLF and trailing-newline bytes remain exact; truncated input produces no raw output. Three actual board fixtures matched the server SHA-256 and raw bytes, then were archived with reasons. |
| 04: Git project identity | Fresh remote normalization lowercased repository paths, collapsing case-sensitive names; POSIX local paths could become fictitious hosted identities. Unexpected shallow-probe output also permitted root-history derivation. | Lowercases only the host, preserves path case across HTTPS/SSH/SCP forms, rejects tested POSIX/file remotes and requires explicit `false` to use the root tier. New failing regressions pass after correction. A real local-Git test also verifies the existing inherited-environment scrub. |
| 05: monitor command boundary | Sixteen synthetic connection-override paths reached a recording execution backend through typed Board calls or the real Strands adapter. | Checks untrusted profile/config/server/token-looking arguments before adding trusted operator flags or reaching the backend. Split and `--flag=value` forms are refused; normal configured identity and existing shell-operator refusals remain. Targeted tests and structural golden scenarios pass. |

Artifact output failure is not atomic: some bytes may already have been written
before the error. Consumers must check the exit status. The live artifact probes
verify normal byte preservation; failed writer behavior uses synthetic
`io.Writer` tests, not an actual full disk or broken OS pipe.

Git corrections apply to **fresh derivation**. Existing directory/server caches,
project records and historical content are not rewritten. A case-preserved URL
key can differ from a previously generated lowercase key; this does not repair
historical collisions or establish migration continuity. Root-commit keys and
already-lowercase paths are unaffected by the path-case correction. Local-path
coverage is POSIX/file URL coverage on macOS; drive-looking paths have platform
ambiguities and no Windows correctness claim is made.

Monitor probes used synthetic arguments and a recording backend: no attack
command, credential switch, provider call or exfiltration was executed. The current
CLI recognizes server/profile/config globals; `--token` refusal is preventive
reserved-argument coverage, not a demonstrated token-global exploit. Generic
binary validation stays separate from connection checks because a fully built
Board invocation legitimately includes trusted operator flags. The existing
restriction to a configured binary basename of `coord` remains unchanged.

## What retrieved context changed

| Case | Default gated result | One diagnostic fallback | Contribution |
| --- | --- | --- | --- |
| 03 | One familiar snapshot/handoff artifact, 24 logical reads. | Six sources, 4,728 excerpt characters, nine reads. | No useful new CLI artifact lead. Snapshot-integrity terminology overlapped the query but did not explain raw CLI output. The writer bug was found directly in current code. |
| 04 | No evidence, 21 reads. | Five sources, 4,500 characters, ten reads. | One useful implementation note changed the audit: check root-commit precedence, unknown shallow state and inherited Git environment before treating remote normalization as the whole identity mechanism. |
| 05 | No evidence, 21 reads. | Five sources, 4,500 characters, ten reads. | A related monitor/CLI lesson reinforced already-known program-level testing. No useful new command-boundary lead; the argument issue was found through direct code and recording-backend tests. |

For case 04, the retrieved note was re-read from its canonical post and checked
against [ADR 0020](../adr/0020-projects.md) and the implementation before use.
It led to `TestProjectUnknownShallowStateSkipsRoot`, which failed against the old
code and prompted the conservative parsing correction. It also led to the real
Git environment-override test, which passed before and after: that scrub was
already implemented. The repository-path/local-path findings came from direct
inspection and are not credited to the note.

That note was absent from the frozen baseline. Its lifetime familiarity is
unknown because the participant has extensive earlier board exposure; the claim
is a useful **new-to-baseline lead**, not a blind novelty judgment. Its diagnostic
excerpt matched only three of eleven intent terms (27%), below the default 60%
gate. A correct citation and useful constraint can therefore fail this lexical
rule. No query or threshold was changed after observing the result.

All 17 source occurrences across the six attempts were freshly checked against
canonical fields: exact SHA-256, excerpt offsets/text, full-field character count,
ID and archive state matched. These checks establish capture integrity at the
observed times, not relevance, current truth or authenticated board-instance
identity. Private captures, intakes and source-specific judgments remain outside
public documentation. All attempts retained global scope, current-task-family
exclusion and six-source/6,000-character budgets.

## Checks and remaining limits

Go formatting/lint/unit checks (`just check`) pass, as do the targeted red/green
cases, CLI build and documentation build. Monitor formatting/lint pass. The final
scoped monitor run passes **126 tests with five model tests skipped**, including
the new boundary tests, Board/allowlist/Strands tests and structural golden cases.
No model was invoked.

The broader monitor suite is **not green**: its final run records 338 passes,
five skips and five failures. Four positive macOS sandbox checks fail because
the current environment denies nested `sandbox-exec`; one terminal-color
assertion also fails, including in isolation. Its cause was not established.
This case does not certify OS confinement or arbitrary environment/subprocess
behavior. An earlier draft also broke ten golden cases by rejecting trusted
connection flags during backend revalidation; that regression was fixed and the
failed run was retained.

The existing reviewer audited the scoped code and retained evidence, finding no
material unresolved code defect. It did not rerun tests, recreate tasks, verify
kernel confinement or provide a fresh recipient outcome. Earlier reviewer
participation and implementing-agent source judgments remain limitations.

These three cases supply one useful new-to-baseline retrieval lead, through the
fallback, alongside three concrete fixes. Across all five selected work starts,
there is one such lead; the default gated bundles have supplied none. These are
related-project participant observations, not a population success rate or causal
productivity comparison. One work-start slot and all three recipient-action slots
remain unfilled. The evidence supports improving retrieval and source review;
it does not select a production memory engine.
