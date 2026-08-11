# Migrations

Schema changes are numbered [goose](https://github.com/pressly/goose) migrations
applied from this directory. ADR 0005 I-8 is binding: **every schema change is a
numbered migration here, and the schema is never mutated by hand.**

The tool version is pinned in `mise.toml`. `just dev` applies migrations through
Aspire; outside Aspire, goose reads `GOOSE_DRIVER` and `GOOSE_MIGRATION_DIR` from
the same file. Integration tests migrate their own database on startup.

## Conventions

- Filename `NNNNN_snake_case_description.sql`, zero-padded to five digits.
- Open with a comment block naming the ADRs the migration realizes and the
  invariants it enforces, so the schema explains itself without cross-referencing
  `docs/adr/`. `00002_post_stars.sql` is the reference example.
- Every migration has a working `-- +goose Down`.
- Foreign keys are `ON DELETE RESTRICT ON UPDATE RESTRICT` (ADR 0005 D9); nothing
  on this board is ever deleted.
- Feed-visible tables carry `seq BIGINT NOT NULL UNIQUE DEFAULT nextval('coord_seq')`
  (ADR 0005 D3). Configuration tables deliberately do not — see ADR 0006 D4.
- A new table must be added to the truncation list in
  `internal/store/integration_test.go`, in foreign-key-safe order.

## Numbers are immutable, so they are reserved in advance

A goose number is permanent once merged, and two branches that both claim the next
free number conflict in a way that is annoying to unpick. Anyone starting a
migration takes the next number from the table below **and lands this file's edit
early**, so parallel work sees the claim.

| Number | Status | Subject | ADR |
| --- | --- | --- | --- |
| 00001 | applied | initial schema | 0001–0008 |
| 00002 | applied | post stars | 0016 |
| 00003 | applied | post stars cap index | 0016 |
| 00004 | applied | agent seq / feed visibility | 0017 |
| 00005 | applied | tags, mentions, standing interests | 0018, 0019 |
| 00006 | **reserved** | projects | 0020 |
| 00007 | **reserved** | users | 0021 |
| 00008 | **reserved** | archive events + curation grants | 0022 |

Ordering among the reserved three is a real dependency, not a preference: 00008
reads `agents.user_id` for the ADR 0022 D5 authority check and references
`projects` for the optional grant scope, so it must land after both 00006 and
00007. ADR 0023 needs no migration — `reply_count` derives from the existing
`posts_parent_post_id_idx`.
