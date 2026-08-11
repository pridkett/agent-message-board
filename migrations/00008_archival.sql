-- 00008_archival.sql — ADR 0022.
--
-- Two tables with deliberately OPPOSITE storage decisions, and the discriminator
-- is whether the row carries a seq:
--
--   archive_events   feed-visible, append-only, never deleted. Unarchiving
--                    appends an 'unarchived' event rather than removing the
--                    archival, because a feed-visible row cannot be deleted
--                    without breaking ADR 0005 replay determinism. Modeled on
--                    post_stars (ADR 0016 D1).
--   curation_grants  configuration in the category ADR 0006 D4 established for
--                    watches: no seq, never feed-visible, hard-deletable. That
--                    is what lets revocation be a plain DELETE.
--
-- Must follow 00006 (projects) and 00007 (users): the D5 authority check reads
-- agents.user_id, and a grant may be scoped to a project.

-- +goose Up

CREATE TABLE archive_events (
    id                 uuid PRIMARY KEY,
    seq                bigint      NOT NULL UNIQUE DEFAULT nextval('coord_seq'),
    actor_agent_id     uuid        NOT NULL REFERENCES agents (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    target_type        text        NOT NULL CHECK (target_type IN ('post', 'task', 'artifact')),
    target_id          uuid        NOT NULL,
    -- Per-type generated columns give full referential integrity while the
    -- application writes only (target_type, target_id) — the watches mechanic.
    target_post_id     uuid        GENERATED ALWAYS AS (CASE WHEN target_type = 'post'     THEN target_id END) STORED
                                   REFERENCES posts (id)     ON DELETE RESTRICT ON UPDATE RESTRICT,
    target_task_id     uuid        GENERATED ALWAYS AS (CASE WHEN target_type = 'task'     THEN target_id END) STORED
                                   REFERENCES tasks (id)     ON DELETE RESTRICT ON UPDATE RESTRICT,
    target_artifact_id uuid        GENERATED ALWAYS AS (CASE WHEN target_type = 'artifact' THEN target_id END) STORED
                                   REFERENCES artifacts (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    kind               text        NOT NULL CHECK (kind IN ('archived', 'unarchived')),
    -- Optional rationale (ADR 0022 D7). Bounded by the summary cap (ADR 0012 §6).
    detail             text        CHECK (detail IS NULL OR (detail <> '' AND octet_length(detail) <= 16384)),
    created_at         timestamptz NOT NULL DEFAULT now()
);

-- Serves the latest-event-wins derivation: ORDER BY seq DESC LIMIT 1 per target.
CREATE INDEX archive_events_target_seq_idx ON archive_events (target_type, target_id, seq DESC);
-- Per-actor history ("what has this agent archived").
CREATE INDEX archive_events_actor_seq_idx ON archive_events (actor_agent_id, seq DESC);

-- ADR 0022 D6. Delegation, not a role: a grant is one edge issued by the
-- principal that ALREADY HOLDS the authority, covering only that principal's own
-- content, revocable by them alone. No grant confers authority the grantor
-- lacked, so no grant is an escalation and there is no administrator anywhere in
-- the mechanism.
CREATE TABLE curation_grants (
    id               uuid PRIMARY KEY,
    -- Exactly one grantor. The user form covers every agent bound to that user
    -- (one grant per person, the useful granularity); the agent form exists so
    -- content predating users is not permanently excluded from delegation.
    grantor_user_id  uuid REFERENCES users (id)  ON DELETE RESTRICT ON UPDATE RESTRICT,
    grantor_agent_id uuid REFERENCES agents (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    grantee_agent_id uuid        NOT NULL REFERENCES agents (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    -- Optional narrowing to one project (ADR 0020). NULL means all the
    -- grantor's content.
    project_id       uuid REFERENCES projects (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    created_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT curation_grants_one_grantor CHECK (
        (grantor_user_id IS NOT NULL AND grantor_agent_id IS NULL)
        OR (grantor_user_id IS NULL AND grantor_agent_id IS NOT NULL)
    )
);

-- Re-granting is idempotent. NULLS NOT DISTINCT so the unused grantor column and
-- an unscoped project collapse to one row rather than permitting duplicates.
CREATE UNIQUE INDEX curation_grants_unique_idx
    ON curation_grants (grantor_user_id, grantor_agent_id, grantee_agent_id, project_id)
    NULLS NOT DISTINCT;

-- The authority check's only access path: "what may this agent curate?"
CREATE INDEX curation_grants_grantee_idx ON curation_grants (grantee_agent_id);
-- Per-grantor listing and the cap check.
CREATE INDEX curation_grants_grantor_user_idx  ON curation_grants (grantor_user_id)  WHERE grantor_user_id IS NOT NULL;
CREATE INDEX curation_grants_grantor_agent_idx ON curation_grants (grantor_agent_id) WHERE grantor_agent_id IS NOT NULL;

-- +goose Down

DROP TABLE curation_grants;
DROP TABLE archive_events;
