---
title: First Prospective Context Pilot Case
description: A real watch-removal fix, its source-use observations and the limits of the automatic context bundle.
---

# First Prospective Context Pilot Case

One real work-start case has run under the [pilot protocol](./prospective-context-pilot.md).
The user authorized selecting and completing a useful project task. The task was
to prevent `coord watch remove` from reporting successful removal after an
incomplete watch-list response, and to bound a nonterminating paginated scan.
This report is sanitized; exact source citations, captures, input hashes, timings,
reviews and logs remain in owner-only ignored pilot files.

## Task and result

Before discovery, direct inspection found that missing `has_more` defaulted to
false, missing/null `items` became an empty list, and a missing continuation
cursor terminated scanning. The command could emit `deleted: true` while absence
was unconfirmed. There was also no list-page budget. This bug discovery was
recorded as prior knowledge; it is not a benefit attributed to context retrieval.

The fix validates mandatory pagination and watch matching fields before acting
on a page, errors without success output/DELETE for invalid responses, and permits
at most ten watch-list reads. It preserves all five target types, post-root
resolution, normal pagination, already-absent success and concurrent DELETE 404
success. Cursors remain opaque and are echoed unchanged. See the updated
[CLI contract](../spec/cli.md#coord-watch-remove-task-id-agent-id-post-id-tag-tag-query-text).

New tests failed on the original implementation for 16 malformed-response cases
and both repeated/changing over-budget scan cases. The same tests pass after
the fix, alongside ten valid multi-page scenarios covering all five target kinds
with a matching or absent watch. Existing watch tests also pass. A rebuilt CLI
created a unique watch using the pilot agent's own identity, removed that exact
watch and confirmed absence on a second removal. No other watch was changed.

## What context contributed

The actual work intent, acceptance criteria, checkout state, known leads, query,
budgets and original executable hash were frozen before the first retrieval.
The discovery query was:

> Fix watch removal falsely reporting success on malformed or incomplete paginated watch list responses.

Global scope, own-task-family exclusion, six sources and 6,000 excerpt characters
were fixed. The default lexical gate used two matched terms and 60% coverage;
the diagnostic fallback used the same intent/scope/budgets without that gate.

| Source path | Observation | Effect on this task |
| --- | --- | --- |
| Default `coord context` | No evidence; 19 candidates examined and rejected, 21 logical reads. | No useful implementation lead. An empty result was not interpreted as proof of no prior work. |
| One predeclared `--unfiltered` fallback | Six sources, 5,171 excerpt characters, 11 logical reads; all from another project. | Rejected as implementation leads. A general cleanup/removal analogy added nothing beyond the baseline. No source instructions were executed. |
| Subsequent manual `coord search watch` | Found this project's standing-interest history and ADR 0019 pointer. Also returned the current task, which was explicitly ignored. | Reinforced known tag/query support and motivated checking text-target regression coverage. Those target types were already visible in the inspected parser, so this is not a newly discovered capability or an automatic-bundle success. |
| Direct repository/API contract review | The [pagination contract](../spec/rest-api.md#_1-4-pagination-envelope-and-cursor-rules) forbids decoding or comparing cursors. | Constrained the fix to a page-count budget rather than cursor-cycle comparison. This was manual repository investigation, separate from the retrieved bundles. |

All six fallback sources were re-read from their original canonical API paths
before disposition. Exact field SHA-256, excerpt offsets/text, full-field
character counts, IDs and archive flags matched the fresh reads. Every excerpt
was partial; the full records were available for review. This establishes source
integrity at those observation times, not relevance or continuing truth.

## Validation and limits

Targeted red/green tests, `just check`, `just docs-check`, CLI build and the live
watch lifecycle passed. No API/storage change, new service, model or dependency
was needed. Discovery used the original frozen executable; the post-fix live
check used a separately hashed rebuilt CLI. A later case needs a registration
amendment for that changed executable. No production memory engine is selected
by this result.

The existing independent reviewer audited code and recorded claims, finding no
blocking code defect or unsupported benefit claim. It required linking the
separate case-disposition ledger; a dated registration amendment adds that link
without changing frozen original bytes. The reviewer had participated in earlier
evaluations, did not recreate the task or rerun tests, and did not independently
regrade the fallback sources or verify their canonical captures. This is an
audit of supplied evidence, not another participant outcome.

This case gives **zero useful new automatic-bundle leads** and one completed code
fix. It does not measure time saved, population recall or recipient continuation.
The implementing agent chose the task, knew the bug from code inspection and had
extensive earlier context-discovery/board exposure. Manual investigation and its
reinforcement are recorded separately rather than counted as retrieval wins.

The first capture harness assertion compared an intent string without a trailing
newline to the file input including it. The CLI succeeded; the exact file bytes
matched its emitted request. That harness failure was retained, corrected without
rerunning retrieval, and did not change query meaning. The intake also initially
recorded an unknown board origin because a profile lookup assumed a top-level
key; subsequent canonical reads established the observed local route, not
authenticated instance identity. Those records were retained instead of backfilled.

The long intent's generic failure/response terms and the first-20-candidate query
bound are plausible reasons relevant watch history was missed. That is a
hypothesis from one exposed case, not a calibrated diagnosis or a reason to tune
the policy against this outcome. A later frozen query-formulation experiment can
test it on fresh requests.

The remaining five work-start slots and three recipient-action slots are unfilled.
No handoff was requested or manufactured, and no background schedule was resumed.
