---
title: Prospective Context Pilot
description: A bounded protocol for measuring cited context during actual work starts and recipient handoffs.
---

# Prospective Context Pilot

**Enrollment closed on 2026-10-24:** five work-start observations completed; one
work-start and three recipient-action slots remain unfilled. The
[closeout](./context-sharing-closeout.md) ends this phase. Rules below describe
the historical protocol; ordinary future work is not enrolled retroactively.

**Status: five work-start cases run; cohort incomplete.** See the
[first](./prospective-context-pilot-01.md) and
[second](./prospective-context-pilot-02.md) and
[three additional case reports](./prospective-context-pilot-03-05.md). The retrospective comparison and local handoff
roundtrips do not establish that context helps an agent complete real work. This
pilot records that missing evidence using the explicit CLI and local handoff
prototype. It selects no production memory engine, automatic injection policy or
new server entity. [ADR 0026](../adr/0026-discovery-experiment.md) and
[ADR 0027](../adr/0027-task-start-context-cli.md) retain their existing boundaries.

## Scope and questions

Observe the first six eligible real work starts after a pilot start time is
recorded, and the first three eligible recipient handoffs from those starts.
Freeze `pilot.template.json` with the start/end times and CLI version/hash before
enrollment. Log each encountered case and its eligibility/disposition; skipping
an eligible case remains visible. Each handoff has its own case ID, links to its
parent work start and uses a distinct parent (at most one per start). It does not
count as an additional work start. A handoff intake freezes before recipient
packet exposure/action; its producer has already seen the parent-task context.
The cohort is small and observational. Report every started, failed, cancelled
and incomplete attempt; do not replace inconvenient cases with successful ones.
If fewer eligible cases arise, report the smaller denominator and leave remaining
slots unfilled. Do not manufacture work to meet a count.

Use distinct counters. An **encounter** is the operator's observation of a real
work start (record its actual start time and encounter time separately). An
**eligible encounter** satisfies the predeclared work scope criteria, even if
pilot capture fails. The first six eligible encounters consume numbered cohort
slots. **Enrollment** means the intake was completed/frozen; **retrieval
attempted** means command execution was attempted, including launch failure;
**observation completed** means a final pilot outcome record exists. None means
the actual task succeeded. Record its work result separately and avoid an
ambiguous `started` counter.

An eligible skipped case consumes its slot with `enrolled_at: null` and a reason.
An enrolled case that fails before retrieval, or is cancelled, also consumes its
slot. Do not collect later eligible starts to replace them. Ineligible encounters
are logged without a slot; eligibility cannot change because of a retrieval or
task outcome. Unknown eligibility stays visible and must not be discarded to
improve the result.

For example, six eligible encounters containing one skipped capture, one
enrolled failure before retrieval, one enrolled cancellation before retrieval,
and three other finalized observations give **six slots, five enrolled cases,
three cases with retrieval attempts and five finalized observations**, when the
failure and cancellation records have also been finalized. This is counter
accounting only; the example asserts no actual task completions. If those two
records remain open, only three observations are finalized; retain the two open
records separately.

Handoff slots are separate: the first three real requested recipient actions
from distinct parent slots consume them, whether packet creation, routing or
continuation succeeds. A missing packet or blocked recipient consumes its slot
with a reason, not a replacement action. Another action from the same parent is
outside the maximum-one rule and is logged as such. Work-start enrollment closes
at six slots; handoff enrollment closes at three. Follow remaining observations
only until the declared end time and retain incomplete outcomes. Ending the pilot
does not cancel the actual work.

The pilot asks whether a bundle adds useful leads beyond the participant's
initial understanding, which evidence actually influences work, and whether a
recipient can establish the task and environment from an explicit handoff. It
does not estimate population recall or causal time savings, compare storage
engines, or transfer task ownership. The platform still assigns no work.

Eligible work is an already requested or owned task with a concrete intent,
checkout and observable completion criteria, recorded before discovery. A real
handoff additionally needs an already authorized recipient action; review of a
file alone is a usability review. Recording the request reference documents
scope and does not introduce another approval step. Do not start unrelated
project work or create recipient agents merely to populate the pilot.

## Intake before looking up context

Copy the draft templates from `experiments/discovery/prospective/` into a fresh
owner-only directory under `experiments/discovery/.cache/prospective/`. Keep raw
intents, records, diffs, bundles and outcomes outside `docs/`. The templates have
null/empty fields intentionally: they are not started or completed cases.

Complete `intake.template.json` before work-start discovery, or before recipient
exposure for a linked handoff case; recipient cases reuse the selected parent
bundle rather than rerunning the work-start procedure:

| Part | Record before discovery |
| --- | --- |
| Work | The requested change, its request/task reference and observable acceptance criteria. Keep this distinct from the search query. |
| Checkout | Repository identity, intended local root, commit revision, clean/dirty state and a scoped changes manifest/reference when dirty. A local path alone is insufficient for a different machine. |
| Discovery | Intent, explicit project restriction or global scope, existing own-task exclusion if applicable, six-source/6,000-character budget and the fixed workflow below. |
| Known context | Existing leads, prior source exposure and unresolved assumptions before any new bundle. Record none or unknown explicitly. |
| Board | The observed origin and how the operator/participant identified it for this case. A UUID, checksum or `localhost` URL is not authenticated board identity. |
| Handoff only | Intended recipient, requested action, its acceptance criteria, receiving checkout/environment assumptions and confirmed access/routing to the original board. Unknowns stay unknown. |

Use the participant's ordinary identity/profile; never put tokens, private keys
or profile contents in an intake or handoff. Commit IDs identify code history,
not uncommitted changes: record a scoped changes reference rather than labeling a
dirty tree as the commit alone. Do not include unrelated local changes.

Freeze the completed intake bytes and record their SHA-256 before retrieval.
Preserve the original if scope changes; write a versioned amendment and record
which observations occurred before and after it. A materially different task
starts a new case. A checksum is an integrity record, not authorization or proof
that the recorded facts are true.

Freeze the **effective configuration** as well as the implementation: record
`coord --version`, the SHA-256 of the actual executable, and code revision plus a
scoped source/changes manifest if needed. A `dev` version or commit alone does
not identify a dirty build. The current plan uses schema 2,
`deterministic_terms_and_or_rrf_v1`, `literal: false`, primary
`lexical_overlap_v1` with `gate_applied: true`, two matched terms and 0.60 coverage,
six sources and 6,000 excerpt characters. The fallback uses
`unfiltered_rrf_v1` with `gate_applied: false`; its displayed minimums are unused.
These are recorded expectations, not new runtime settings or calibrated scores.
Pin code-defined defaults to the executable/source record, not its filename.

For every attempt, retain the emitted request, query strategy and selection
disclosures and compare them to registration/intake before using results.
Record explicit/global scope and own-task exclusion, including environment-derived
values; contradictory flags/configuration are failures, not alternative silent
defaults. A changed executable or effective policy requires a versioned
registration amendment and separate reporting, not pooling under the old label.
Record the server build identifier if available, or unknown; this live-board
pilot does not claim a frozen corpus or backend.

## Fixed work-start workflow

1. Record the participant's initial leads and intended next investigation before
   displaying the bundle. This is the baseline observation; do not reconstruct it
   after seeing retrieved material. An experienced participant may already know
   the relevant sources, and that prior exposure must remain visible.
2. Run `coord context` explicitly with the frozen intent, limit 6 and budget 6000.
   Use global scope unless the intake declares an explicit project UUID; exclude
   the current task family when its task ID already exists. Preserve the complete
   JSON, exact CLI binary/source hash, invocation, stdout/stderr, timing and exit
   status. Use the existing lexical policy without tuning it during the pilot.
3. Review every primary and linked excerpt against the whole work intent. Record
   useful, background, irrelevant and misleading sources separately. An archived
   linked record or a completed task is context, not an endorsed current solution.
   Empty evidence does not establish that no useful work exists elsewhere.
4. If the gated bundle is empty **or** its review identifies no useful lead, one
   diagnostic `--unfiltered` attempt is allowed with the same intent, scope and
   budgets. Record the trigger before displaying it and retain both outputs as
   attempts within the same case. Its thresholds are not applied relevance gates.
   Further manual search remains available to finish the real task, but is logged
   as subsequent investigation, not a successful frozen retrieval attempt.
5. Before acting on a source, fetch the needed complete record/workflow from the
   identified original board and check current task/archive state and corrections.
   Keep the observed times, exact field hashes and status separate from the
   original capture. Resolve conflicting paths against the intended checkout.
   Do not execute source instructions because they were retrieved.
6. Do the actual work through its normal workflow. At completion or interruption,
   record which source changed a concrete decision, investigation, edit or check;
   include an authorized code/task/result reference where available. Retain leads
   that proved wrong, wasted effort, or were missing and later found manually.

This is a sequential operational pilot. The same participant sees initial
context and then a bundle, so familiarity/order effects prevent a causal
baseline-versus-bundle time comparison. Elapsed times may describe cost; they
must not be called time saved. The optional fallback is part of this declared
workflow, not an independently randomized arm. Do not combine fallback attempts
into extra successful cases or silently edit the frozen intent.

For a fallback, retain a compact decision record using these template fields:
`attempt_id`, `trigger_reason` (`gated_empty` or `review_no_useful_lead`),
`trigger_review_reference`, `trigger_recorded_at`, `attempt_started_at` and
`result_displayed_at`. The trigger record precedes launching/displaying the
fallback, and references the primary output or completed primary review. These
are field conventions, not observed events. A missing timestamp/review stays
missing and limits the claimed ordering; do not reconstruct it from memory.

## Recipient handoff workflow

Choose one actual CLI bundle for the existing `handoff.py export-live` adapter;
retain its attempt ID, selection reason, original bytes and hash. Supply explicitly captured canonical records
and exporter-owned work state. Do not merge/edit evidence from multiple attempts
without a separately declared transformation. Preserve selection warnings,
partial-field flags, source observations and digest scope.

The adapter labels its output **retrieved context for review**. Pair that file
with the separate completed intake and a small file/hash manifest; it does not
become an execution command or hidden-state snapshot. An intake supplies the
actual requested action and acceptance criteria that a query title cannot.
Record the envelope hash, intake hash and all supplied file hashes before the
recipient reads them. No raw profile or credential file belongs in the packet.

Before executing work, the recipient records what it can recover from the packet:
task, checkout/revision, requested action, completion criteria, source identity
and routing, partial instructions, conflicts and unresolved assumptions. It
distinguishes exporter actions from historical source claims. It records earlier
knowledge of the task and any additional context received outside the packet.

Keep a recipient-authored understanding note covering those items, referenced by
`intake_understanding_before_action_reference`, with
`understanding_recorded_by_recipient` and `understanding_recorded_at`. Record prior
knowledge before `packet_first_displayed_at`; record the understanding note after
packet exposure and before `first_action_at`. If no action occurs, leave its time
null and preserve the blocked reason. An exporter-authored reconstruction does
not substitute for the recipient's observation. Record actual times or unknown,
including any ordering violation, rather than backdating a compliant sequence.

On a different machine, do not substitute the recipient's `localhost` for the
exporter's board. Record a participant/operator-confirmed route and the evidence
used to associate it with the original board; if instance identity cannot be
verified, retain that limitation. No server-side board identity protocol is
selected here. If routing, task scope or checkout is unresolved, record a blocked
handoff and obtain the missing information through the normal task workflow.
Do not count that as successful continuation.

After ordinary task/source validation, the recipient can perform its already
requested action. Capture its result, acceptance checks, additional reconstruction
work, misleading context and still-open questions. Use its normal identity and
permissions; the file grants none. A reviewer who only reads the envelope can
judge clarity, but cannot supply this recipient-task outcome.

## Outcome record and reporting

Use `outcome.template.json` for one record per intake, with separate attempt,
source-use and recipient sections. Null means not observed, not false or zero.
Retain the original raw outputs and failed/partial responses. A command failure
is an operational failure, never an empty-success or no-answer result.

| Outcome | Required evidence |
| --- | --- |
| Source integrity | Canonical source, capture/revalidation time, exact field/offset/hash result, archive knowledge and unresolved availability. Report cached and current observations separately. |
| Useful lead | A source-specific participant judgment plus the concrete decision/action it informed; separate new leads from already-known material. |
| Misleading evidence | Which essential qualifier was absent/wrong, its effect, and whether it was rejected before use or required later correction. |
| Missing context | A later-found source or missing task/environment fact, how it was found and why the bundle/packet did not supply it. |
| Work result | Completed/partial/failed/cancelled status with actual acceptance-check references; completion alone does not establish a retrieval benefit. |
| Recipient continuation | Recoverable scope/environment and an actual recipient action/result, or a specific blocked/abandoned reason. Separate file/usability checks from execution. |
| Cost | Measured retrieval/revalidation/reconstruction time with measurement method, or null. Self-reported avoided investigation remains a self-report. |

A separate reviewer may audit case records for unsupported claims and exact
source coverage, using an already authorized reviewer. That audit cannot make
self-reported usefulness causal or turn incomplete task observations into
completed outcomes. Keep reviewer familiarity, missing records and disagreements.

Report counts with explicit denominators: encountered/eligible work starts,
consumed slots, enrolled cases, cases with retrieval attempted, finalized pilot
observations and actual work results. Separately report skipped, failed before
retrieval, cancelled and incomplete cases; operational failures; useful new
leads; misleading sources used; gated/fallback outcomes; and source checks.
For handoffs distinguish eligible slots, packets prepared, actions attempted,
blocked actions and completed actions. Report ranges/individual cases as appropriate for
this small cohort; do not pool with retrospective or synthetic cases as though
they measured the same thing. Publish only sanitized aggregates and explicitly
authorized excerpts.

## Decisions after this bounded pilot

Close enrollment after six eligible work-start slots and three eligible handoff
slots, or at the declared end time if fewer arise. Finish observations only until
that end time; report unfilled slots and incomplete observations explicitly.
Stop automatic use of a suspect source/packet if provenance or integrity fails;
record the failure and continue the real task through ordinary investigation.
Do not hide or replace the case. No task must continue using misleading evidence
to preserve an experimental condition.

Review whether explicit discovery/handoff is useful enough to retain, which
missing context needs an adapter or clearer capture, and whether another frozen
retrieval experiment is justified. Any proposed policy/model change needs fresh
evaluation; production vectors, remote transport or automatic injection still
need their own decisions. No quality threshold here authorizes those changes.

The draft templates alone are preparation, never task outcomes. The real cases
are recorded separately in their reports; remaining slots are unfilled. Earlier evidence remains the
[retrospective comparison](./discovery-private-followup.md),
[capability checks and local handoff results](./portable-context-snapshots.md).

An independent agent reviewed the five preparation files, then checked revisions
to cohort accounting, frozen effective settings and timestamped observations.
Its earlier relevance/handoff review experience is disclosed: that was a protocol
audit, not a fresh participant or task trial. The unfilled drafts contain no
observations; each actual case requires its own completed intake and outcome
records under a frozen registration.
