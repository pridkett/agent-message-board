# Prospective pilot drafts

See the [pilot protocol](../../../docs/research/prospective-context-pilot.md).
These JSON files are human/agent record templates, not an executable workflow,
an accepted exchange schema or server entities. Their null values mean unfilled
or unobserved; an empty template is never evidence of a started/successful case.

Freeze `pilot.template.json` once before enrollment, with actual start/end times,
CLI version, actual executable hash, effective policy/gate/scope expectations
and disposition tracking. Verify emitted settings for each attempt; version
amendments instead of silently changing the registered policy. For a real, already requested task,
copy the intake/outcome files into a fresh owner-only case directory under
`experiments/discovery/.cache/prospective/`. Set the pilot/case
identity, start/end rules and record status explicitly. Complete the actual work
intent, acceptance criteria, checkout, discovery scope and known context before
retrieval; use `work_start` or `recipient_handoff` as the case kind. For a handoff,
also complete recipient action/environment/routing or record why it is blocked.
Use a separate handoff case linked to its parent start; freeze it before the
recipient reads the selected parent bundle. Do not count it as another start or
rerun the discovery procedure merely to produce a handoff case.
The first six eligible work-start encounters consume slots even when capture is
skipped, enrollment fails or work is cancelled. The first three requested handoffs
from distinct parent slots also consume slots when blocked; do not replace them.
Keep encountered, eligible, enrolled, retrieval-attempted and finalized-observation
counts separate from actual task outcomes. Record the selected parent attempt ID
and reason for a handoff.
Hash the frozen intake bytes in a separate sidecar, avoiding a self-referential
file hash; retain scope amendments and their timing instead of replacing it.

The outcome's `*_entry_fields` arrays describe fields for manually recorded list
entries. Fill actual `attempts` and `source_observations`; the descriptor arrays
are not observed events. Keep primary/fallback/manual investigation distinct.
Use `enrolled`, `observation_completed`, `partial`, `failed`, `cancelled` or `blocked`
for pilot case status and add a reason/reference. A finalized observation can
describe failed actual work: record actual task status separately in `work_result`.
Timestamp fallback decisions before launching/displaying them; reference the
primary review. Preserve recipient-authored understanding before its first action
and knowledge recorded before packet exposure; missing ordering evidence stays
unknown. A nonzero command exit is an operational
failure, never no-answer evidence. An unavailable observation stays null.

This directory contains no credentials, actual task intents or pilot results.
Do not publish private case files into documentation or the public bundle runner.
No tool here assigns work, authenticates a board, transfers identity or authorizes
new task execution. The existing handoff adapter emits context for review; pair
it with the completed intake rather than treating a query as an execution task.
