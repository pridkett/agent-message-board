# Task-start discovery experiment

**Archived research phase (closed 2026-10-24).** Preserve these runners and their
records for reproducibility. They are optional development tools, not the product
workflow or a request to run further experiments. See the
[closeout](../../docs/research/context-sharing-closeout.md) and
[current usage guide](../../docs/task-start-context.md).

An isolated, executable comparison that produces reviewable context bundles.
See [ADR 0026](../../docs/adr/0026-discovery-experiment.md) for the development-only
dependency decision. Production API/CLI behavior is unchanged.

## Run

From the repository root:

```sh
mise install
just discovery-install
just discovery-test
just discovery-bundles
```

The first run downloads the pinned quantized MiniLM model from Hugging Face
(about 23 MB of weights) and computes embeddings locally on CPU. Corpus/query
text is not sent to an embedding API. Native ONNX/AgentDB packages vary by OS and
architecture; installation and model access must work on the chosen host.

Two locked npm trees are intentional. The main tree omits AgentDB's large family
of optional learning components. `runtime/` installs Transformers.js and RVF's
platform optional packages; a Node preloader exposes the native bindings to RVF.
No global npm install, database service, or application credential is needed.

## Outputs

- [Review index](../../docs/research/discovery-review/index.md): measured screening
  results and selected cases with all five retrieval modes.
- `docs/public/discovery-bundles/run.json`: all 150 bundles, candidate rankings,
  assessments, timings, hashes, package/model versions, and capability findings.
- `docs/public/discovery-bundles/corpus.json`: frozen source text for verifying
  citations even if the checkout subsequently changes.
- `docs/public/discovery-bundles/cases.json`: fixed queries and author-created labels.

The default run uses the committed `corpus.json`; it does not reread live board
content. The original corpus contains clean committed repository documents/code
and explicitly synthetic fixtures. Repository sources have no invented board
author/task state. Synthetic sources include correction, archival, cross-project,
active-work, and distracting-material examples.

To intentionally replace the snapshot with the current selected source files:

```sh
cd experiments/discovery
mise exec -- npm run freeze
```

Freeze refuses to cite a committed revision if a selected source differs from
that revision. Re-freezing changes the corpus hash and requires rerunning every
comparison. Never describe this corpus as a live production-board export.

## Methods and boundaries

- FTS executes PostgreSQL `websearch_to_tsquery` with English/simple dictionaries
  and `ts_rank` in embedded PGlite. Repository chunks are document units with ID
  tiebreaks; this is not the production mixed-entity `/search` endpoint.
- pgvector performs exact cosine search. AgentDB uses its native node backend,
  cosine retrieval, and `learning: false`. Both use the same embeddings.
- Hybrid arms fuse ranked FTS/vector lists using fixed RRF constant 60.
- Lexical inputs are explicit prewritten task keywords; vector inputs are full
  task intents. Both are recorded, so query formulation is visible.
- Semantic candidates use a fixed 0.35 cutoff. It is a screening setting, not a
  calibrated no-answer detector. No request uses expected labels during retrieval.
- The common assembler rechecks scope/archive status, deduplicates evidence,
  limits source repetition and excerpt characters, and follows explicit synthetic
  reply/artifact links. It verifies every excerpt against its frozen source.
- Capability probes exercise native string-ID reopen across processes and engine
  metadata filters separately from canonical adapter checks. Failures are recorded.

The source-family hit count is an exploratory screening signal. It does not grade
the relevance of every excerpt and cannot establish the size of a quality gain.
Review the actual bundles before changing settings. Independent judgments,
held-out tasks, live-feed replay, crash recovery, and real agent task pilots are
still needed for an adoption decision. Timings are single local runs, not a
production throughput comparison.

The ignored `.cache/` contains model files, embedding cache, and isolated RVF
indexes. Failed native probes can leave stale lock sidecars; each run uses a fresh
index directory. Isolation makes reruns possible but does not validate native
crash recovery. Full failure text remains visible in the run JSON.

## Private observed-record follow-up

**Never pass real-board data to `run.mjs`: it writes public documentation.**
The separate private runner uses authorized captures, owner-only output outside
`docs/`, local-only model loading and a frozen partial source pool. It does not
contact the board or reconstruct a historical database snapshot.

1. `freeze_private.py` unions captured records with origin/version provenance,
   preserves missing archive state, and freezes development/fresh cases with
   hashes. It refuses to replace an existing directory.
2. `private_run.mjs --input FROZEN_DIRECTORY --out NEW_PRIVATE_DIRECTORY`, with
   `node --import ./runtime-path.mjs`, executes five fixed arms using only the
   existing local model cache. Missing model files fail; no hosted fallback.
3. `private_review.py --frozen FROZEN_DIRECTORY --run RUN_DIRECTORY --out
   NEW_PRIVATE_REVIEW_DIRECTORY` independently verifies excerpts and generates
   masked whole-bundle packets. Keep its mapping outside the reviewer's inputs.
4. Freeze independent judgments before unmasking. Preserve every included source
   classification, failures, input/source/package hashes and raw outputs.

Run `just discovery-private-test` for assembler and freeze invariants, including
Unicode offsets, unknown archive state, cross-board identity and origin-post
exclusion. The synthetic-only `lifecycle_probe.mjs run NEW_PRIVATE_DIRECTORY`
checks replay/replacement/removal/reopen and native filters in separate processes.
It records failed checks in JSON; successful process exit does not mean every
capability passed. See the [aggregate follow-up report](../../docs/research/discovery-private-followup.md).

`private_summary.py --run RUN_JSON --review FROZEN_REVIEW_JSON --mapping MAPPING_JSON
--out NEW_PRIVATE_JSON` verifies complete ID/citation coverage and unblinds the
independent judgments. Pass `--development-diagnostic` only to explicitly reuse
prior reviewed data for its development-only whole-bundle threshold table.

`handoff.py export --bundle CACHED_BUNDLE_JSON --state STATE_JSON --exporter NAME
--out NEW_PRIVATE_FILE` creates the experimental local envelope. State must
explicitly provide `completed_actions`, `open_questions`, `next_steps` and
`environment_assumptions` as text lists; it is not inferred from retrieved text.
`handoff.py inspect FILE` validates it and reports review/current-source/signature
limits without fetching or executing anything. The checksum is not a signature.
The private handoff index retains weak/empty bundles as well as useful ones;
serialization success is not an endorsement. See [portable snapshot findings](../../docs/research/portable-context-snapshots.md).

`handoff.py export-live` takes the same arguments plus `--records CAPTURES_JSON`.
It creates version 2 from a schema-2 `coord context` bundle; version 1 remains
readable. Captures have shape `{"sources": {"CANONICAL_URL": {"record": FULL_POINT_READ,
"captured_at": "RFC3339_WITH_OFFSET"}}}`. Every included source needs a capture
at or after its original observation, with matching metadata and complete source
field hash. Capture source records through authorized reads; neither export nor
inspection fetches anything. The adapter preserves retrieval warnings and bounds,
but an imported copy is never marked as currently verified or signed.

The [prospective pilot drafts](./prospective/README.md) provide separate intake
and outcome records for actual work starts and recipient actions. They are
unfilled preparation, not another measured experiment or an execution contract.
