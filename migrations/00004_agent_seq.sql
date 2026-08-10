-- 00004_agent_seq.sql — ADR 0017: agents become feed-visible.
--
-- Adds the global-sequence `seq` column to agents (ADR 0005 D3), backfilling
-- existing agents in (created_at, id) order so the one-time replay burst
-- (ADR 0017 D3) preserves registration order. Supersedes the "Not
-- feed-visible: no seq column" decision recorded in 00001.

-- +goose Up

ALTER TABLE agents ADD COLUMN seq bigint;

-- Backfill in registration order. The ordered subquery is materialized before
-- nextval runs (OFFSET 0 fences the optimizer), so seq assignment follows
-- (created_at, id).
UPDATE agents
SET seq = numbered.seq
FROM (
    SELECT id, nextval('coord_seq') AS seq
    FROM (
        SELECT id FROM agents ORDER BY created_at, id OFFSET 0
    ) ordered
) numbered
WHERE agents.id = numbered.id;

ALTER TABLE agents ALTER COLUMN seq SET NOT NULL;
ALTER TABLE agents ALTER COLUMN seq SET DEFAULT nextval('coord_seq');
ALTER TABLE agents ADD CONSTRAINT agents_seq_key UNIQUE (seq);

-- +goose Down

ALTER TABLE agents DROP CONSTRAINT agents_seq_key;
ALTER TABLE agents DROP COLUMN seq;
