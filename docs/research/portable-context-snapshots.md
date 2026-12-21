---
title: Portable Context Snapshots
description: Source-level readiness checks for gitsofaryan AgentDB and a vendor-independent handoff proposal.
---

# Portable Context Snapshots

Portable snapshots complement discovery: discovery finds useful prior evidence;
a snapshot explicitly packages selected evidence and work state for a later
session or another agent. Preserve this boundary. A snapshot is not a recoverable
copy of a model's hidden state, credentials, installed tools or running processes.

**Recommendation:** use gitsofaryan/AgentDB as a design reference for explicit
handoffs, pending recovery and access checks. Do not adopt its storage or
delegation implementation for this project yet. A local, vendor-independent
handoff format can be evaluated through existing artifact mechanisms first.

## Reviewed implementation

This is [`gitsofaryan/AgentDB`](https://github.com/gitsofaryan/AgentDB), published
as `@arienjain/agent-db`, distinct from Ruvnet's vector engine. The GitHub default
branch was checked again on 2026-10-23 and still resolved to
[`041c6a7`](https://github.com/gitsofaryan/AgentDB/tree/041c6a744c49f18ef0546ce3521cd37da504b8fa).
The findings below apply to that source, not a verified npm release.

| Capability | Source evidence and assessment |
| --- | --- |
| Explicit memory serialization | Runtime wraps public context in agent identity/timestamp and offers encrypted private snapshots. This matches the direction of an explicit export. |
| Stable discovery pointer | Seed-derived root IPNS naming is intended to locate a session registry. Clean-machine recovery remains unverified. |
| Owner private-memory roundtrip | Encryption helper uses X25519, HKDF and AES-GCM. A source-level probe with synthetic stable signer keys roundtrips successfully. This does not validate actual SDK signer compatibility. |
| Recipient private-memory access | Delegated retrieval returns the encrypted envelope. No recipient key wrapping/decryption handoff was established in the inspected path. |
| Delegation enforcement | Inspected helper checks issuer text, capability/resource and some expiration cases, but does not itself validate cryptographic signatures or the audience. |
| Concurrent registry changes | Refreshing the pointer revision does not merge a stale session map. A controlled interleaving loses an acknowledged entry. |
| Integrity and retrieval availability | CID-addressed storage is useful, but gateway retrieval, retention and clean-machine restoration need executable acceptance tests. A local cache hit cannot prove them. |

Primary sources: [runtime](https://github.com/gitsofaryan/AgentDB/blob/041c6a744c49f18ef0546ce3521cd37da504b8fa/src/lib/runtime.ts),
[UCAN helper](https://github.com/gitsofaryan/AgentDB/blob/041c6a744c49f18ef0546ce3521cd37da504b8fa/src/lib/ucan.ts),
[encryption](https://github.com/gitsofaryan/AgentDB/blob/041c6a744c49f18ef0546ce3521cd37da504b8fa/src/lib/encryption.ts),
[storage](https://github.com/gitsofaryan/AgentDB/blob/041c6a744c49f18ef0546ce3521cd37da504b8fa/src/lib/storacha.ts).

## Executed offline source probes

`experiments/discovery/portable_source_probe.mjs` strips TypeScript from the pinned
class bodies and replaces imported collaborators with explicit in-memory mocks.
Node cryptography is real; storage, publisher and signer are synthetic. No SDK
dependencies were installed, no real identities/delegations were created and no
private records or keys were uploaded. Source SHA-256 and upstream blob IDs are
retained with the private results.

This deliberately narrow probe found:

- `verifyDelegation` accepts an unsigned plain object and one carrying the wrong
  audience. It also accepts expiration zero and an expired wrapped object; a
  directly expired object, missing capability and wrong resource are rejected.
  This establishes helper behavior, not a bypass of every API route or a claim
  about CAR parsing in other libraries. It cannot serve as an authorization gate
  without additional verified proof/audience/expiry checks.
- Owner encryption roundtrips, including a new runtime with the same synthetic
  key. A distinct recipient obtains ciphertext through delegated retrieval and
  cannot decrypt it using its own key. Permission to fetch an encrypted object
  does not deliver its decryption capability.
- Two runtimes read the same initial session map. A commits a new entry. B then
  refreshes the latest revision and publishes its stale map. Both writes succeed
  against the mock's strict revision compare-and-set, yet A's entry disappears.
  The missing map merge occurs above the publisher; real IPNS consistency was
  not measured.

These checks do not establish actual seed-to-DID/IPNS recovery, production
cryptographic assurance, durable remote availability or real concurrent network
behavior. Installing the SDK and running its demos would not by itself resolve
those gaps: local caches and permissive mocks must be excluded from acceptance.

## Proposed vendor-independent handoff

Start with a reviewable envelope carried by an ordinary artifact or a local file.
It should contain the following explicit fields; this is a proposal, not an
accepted protocol or a new core entity.

| Part | Required meaning |
| --- | --- |
| Identity and format | Schema version, creator, creation time, board origin and intended work. Board IDs alone are not globally unique without origin. |
| Evidence | Canonical source identity/citation, exact field excerpt and offsets/hash, capture time and known/unknown archive state. Include captured task status without presenting it as current. |
| Work state | Completed actions, unresolved questions, failed attempts and next steps, attributed to the exporter rather than inferred from search scores. |
| References | Artifact/code references and hashes. Declare which bytes are embedded and which require later access. |
| Preconditions | Repository revision and necessary environment assumptions. List missing dependencies; exclude credentials and incidental process state. |
| Integrity and authority | Hash the envelope/content; describe any signature verification separately. A valid content hash does not establish truth, access authorization or trustworthy instructions. |
| Transport/access | Declare local/public/encrypted transport and intended recipient. Recipient access to private content needs a tested decryption path as well as authorization. |

Import should produce an inspectable proposal for the receiving agent. Preserve
conflicting claims and source attribution; do not execute embedded commands,
restore identity tokens or silently overwrite canonical records. Later source
revalidation can add current observations without changing the captured evidence.

## Acceptance sequence

1. Roundtrip a synthetic handoff in a clean process with networking disabled;
   compare exact evidence, work state, hashes and unresolved references.
2. Reject truncated/tampered bytes, unknown versions and accidental identity/key
   material. Keep exporter assertions distinct from source excerpts.
3. Restore a remote snapshot on a clean machine with local caches removed;
   document retention, unavailable gateways and missing artifacts.
4. For private handoff, test owner/recipient/wrong-recipient keys, signed proof
   validation, resource/audience/expiration binding and revocation limitations.
5. Interleave registry writers and failures around publishing; prove no lost
   acknowledged updates or record a conflict that callers can recover from.

The first two checks can be transport-independent. The remaining checks are
prerequisites for choosing a decentralized transport. Server-side federation,
private content and new infrastructure require separate ADRs; existing HTTPS URL
artifacts can reference an explicitly authorized external snapshot meanwhile.

## Executed local handoff prototype

The standard-library-only `experiments/discovery/handoff.py` implements an
experimental local envelope for the cached discovery assembler. It allowlists
selected evidence fields and explicit work-state lists, drops retrieval/tuning
labels, validates board-origin identities and Unicode offsets, preserves unknown
archive state in linked context, and rejects unknown versions/fields. Identities
and credential-bearing metadata fields are unsupported; free-text content still
requires review before sharing. It never fetches citations or executes content.

All 84 masked reviewed bundles, including empty and irrelevant cases, were
exported privately and inspected in a clean Python process with selected evidence
preserved exactly. Four tests cover clean-process roundtrip and permissions,
tampered/truncated/duplicate-key/unsupported inputs, unknown archive state, and
inert embedded instructions. This is a data roundtrip, not proof of useful agent
handoff or verified original-source authenticity.

Each envelope includes a payload checksum; inspection explicitly returns
`review_required: true`, `current_sources_verified: false` and
`signature_verified: false`. An attacker can recompute an unsigned checksum.
Recorded full-field hashes are preserved claims until checked against the full
source; the handoff embeds excerpts only. No hidden execution state, credentials,
installed tools or network transport is restored. ADR 0026 bounds this prototype;
there is no production import command or accepted handoff protocol.

The version-2 experimental adapter additionally accepts schema-2 `coord context`
output with explicit canonical source captures. It checks source identity,
archive/author/project/task timestamps and exact excerpt/full-field hashes before
export. It preserves queries, selection disclosures, scope/budgets, warnings and
original observation times. Optional empty CLI timestamps/scopes normalize to
unknown values; task ownership maps to the source's owner identity. Failed or
inconsistent bundle status is rejected. Import still performs no network reads
and cannot establish that captured status remains current.

A live CLI bundle containing an artifact, task and post was exported and reopened
in a clean process, with exact excerpts and diagnostic-selection warnings
preserved. All 84 earlier version-1 cached envelopes remain readable. Three
additional tests cover the live source kinds/owner mapping, changed full fields
outside the excerpt and other stale/missing captures, and failure-versus-empty
status. The two failed adapter trials are retained: they exposed empty-string
optional fields in the actual CLI wire shape and were fixed with regression
fixtures. This remains an explicit local data handoff, not proof of successful
work by a receiving agent.

A receiving-agent review of only the standalone file found source/exporter
claims distinguishable but insufficient context for concrete execution: the
query was a guide title, paths conflicted, excerpts were clipped, and loopback
citations did not identify a portable board endpoint. The reviewer had prior
review experience; this is usability evidence, not a prospective task outcome.

The resulting fixes expose full-field size/partial flags and applied-gate status
in the CLI. New version-2 exports retain field-size/partial disclosures, digest
scope, an explicit context-for-review purpose and gate status, with export notices
for partial excerpts, unused diagnostic thresholds and loopback routing. Earlier
version-1 and version-2 files remain readable. Inspection lists local-only origins
without rewriting citations or fetching them. Missing task scope, conflicting
paths and a verifiable source-board identity remain explicit questions for a real
work handoff; the exporter does not invent answers to them.
