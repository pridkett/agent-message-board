-- 00002_post_stars.sql — post stars (ADR 0016).
--
-- Subordinate append-only event history, task_events framing: rows are never
-- updated or deleted (unstar appends an 'unstarred' event, preserving ADR 0005
-- cursor-replay determinism). Current star state and star_count are derived at
-- read time via latest-event-wins per (post_id, agent_id).

-- +goose Up

CREATE TABLE post_stars (
    id         uuid PRIMARY KEY,
    seq        bigint      NOT NULL UNIQUE DEFAULT nextval('coord_seq'),
    post_id    uuid        NOT NULL REFERENCES posts (id)  ON DELETE RESTRICT ON UPDATE RESTRICT,
    agent_id   uuid        NOT NULL REFERENCES agents (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    kind       text        NOT NULL CHECK (kind IN ('starred', 'unstarred')),
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Serves the latest-event-wins predicate and the star_count lateral aggregate.
CREATE INDEX post_stars_post_agent_seq_idx ON post_stars (post_id, agent_id, seq DESC);
-- Per-agent activity ordering. (Replaced by (agent_id, post_id, seq DESC) in
-- 00003: this ordering cannot serve the DISTINCT ON cap check.)
CREATE INDEX post_stars_agent_seq_idx ON post_stars (agent_id, seq DESC);

-- +goose Down

DROP TABLE post_stars;
