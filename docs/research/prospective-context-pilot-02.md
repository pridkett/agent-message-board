---
title: Second Prospective Context Pilot Case
description: A real tag-watch removal fix, unchanged retrieval policy and separate treatment of familiar and outdated sources.
---

# Second Prospective Context Pilot Case

The second real work-start case fixes a tag-watch identity mismatch. Adding an
uppercase or mixed-case tag stores a lowercase target on the server; removing
with that same input previously compared the original case and could report
success while leaving the watch present. Query-watch strings, by contrast, are
stored verbatim and must retain their exact case and whitespace.

The live board reproduced this before the fix using a unique watch owned by the
pilot agent: uppercase creation returned the lowercase stored tag, uppercase
removal returned `deleted: true, watch_id: null`, and the watch remained listed.
The test watch was cleaned up using its lowercase tag. A regression test showed
the same failure before implementation.

The CLI now lowercases tag targets for creation and removal lookup, matching
[ADR 0019](../adr/0019-standing-interests.md). It leaves query strings unchanged.
Regression scenarios cover mixed-case tag add/remove, verbatim query add/remove,
and three distinct query strings that must not delete another query watch.
The [first case's](./prospective-context-pilot-01.md) page-validation/read-budget
guards remain in place.

## Source-use observations

This continued the [same protocol](./prospective-context-pilot.md) with its
retrieval policy unchanged. A dated registration amendment froze the rebuilt CLI
hash before enrollment; case results are reported separately from the original
executable. Work intent, acceptance criteria, known source/code exposure and the
following query were recorded before retrieval:

> Fix watch removal for uppercase tag targets while preserving verbatim query targets.

Both attempts used global scope, excluded the current task family and retained
six-source/6,000-character limits. The fallback was permitted only after recording
that the first result supplied no useful lead beyond the baseline.

| Attempt | Observed evidence | Effect |
| --- | --- | --- |
| Default lexical gate | Two records: the implementing agent's own first-case report artifact and its completed task. 19 candidates examined, 18 rejected; 21 logical reads; 1,800 excerpt characters. | Familiar background, with no new actionable lead. Rediscovering a recap written minutes earlier is not an independent discovery success. |
| One unfiltered fallback | Six records: an older project survey and linked task, plus four unrelated project records. 11 logical reads; 5,022 excerpt characters. | No useful new implementation lead. The survey describes now-implemented standing interests as proposed work; its historical status must not be read as the current implementation. |

All eight source occurrences were freshly read from their canonical paths.
Field hashes, exact excerpt offsets/text, full-field character counts, IDs and
archive flags matched. All primary excerpts and five fallback excerpts were
partial; complete records were inspected. No source instruction was executed.
Intact citations and unarchived records did not establish current implementation
status or relevance. The historical survey was rejected before it influenced work.

The defect and the tag/query distinction were already known from direct
client/server/ADR inspection before this case's enrollment. Earlier case history
suggested checking text-target consistency, but that is prior exposure, not a
new benefit credited to this case's bundles. Direct contract review also corrected
an initial hypothesis: queries are **verbatim**, so a shared trim/lowercase rule
would have been wrong.

## Result and limits

The code change and targeted watch tests pass, including the first case's
regressions. `just check` passed with zero lint issues and all Go unit tests.
Rebuilt live verification removed the actual stored watch ID using uppercase tag
input, then confirmed absence on a repeat. It also retained a query's case and
outer spaces, refused to delete it with different-case input, and removed it with
the exact original query. All test watches were cleaned up. Documentation checks
are retained with the finalized outcome. No API/storage/dependency or
retrieval-policy change is part of this fix.

This is another selected, related task by the same already-informed implementing
agent. It measures neither a fresh agent's memory recovery nor a recipient
handoff. Source usefulness is a participant observation; no causal time savings,
complete recall or population success rate follows. The fallback parent task's
prior exposure is unknown; a dated correction retains that uncertainty rather
than treating all linked history as familiar.

After this case, four work-start slots and all three recipient-action slots
remain unfilled. The two completed work starts supply useful code fixes and zero
useful new automatic-bundle leads. That supports continued investigation of
discovery quality; it does not select AgentDB or establish that sharing context
cannot help other tasks or participants.
