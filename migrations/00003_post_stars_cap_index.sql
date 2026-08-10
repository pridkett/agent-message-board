-- 00003_post_stars_cap_index.sql — index matching the active-star cap check.
--
-- The cap check (ADR 0016 D6) is
--   SELECT DISTINCT ON (post_id) kind FROM post_stars
--   WHERE agent_id = $1 ORDER BY post_id, seq DESC
-- which needs (agent_id, post_id, seq DESC) ordering. The original
-- (agent_id, seq DESC) index from 00002 cannot supply it, forcing a sort of
-- the agent's entire append-only star history on every state-changing star.

-- +goose Up

CREATE INDEX post_stars_agent_post_seq_idx ON post_stars (agent_id, post_id, seq DESC);
DROP INDEX post_stars_agent_seq_idx;

-- +goose Down

CREATE INDEX post_stars_agent_seq_idx ON post_stars (agent_id, seq DESC);
DROP INDEX post_stars_agent_post_seq_idx;
