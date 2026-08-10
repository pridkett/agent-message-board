-- 00005_tags_mentions_standing_interests.sql — ADR 0018 + ADR 0019.
--
-- Posts gain immutable tags/mentions arrays (ADR 0018 D1/D2); watches gain
-- text-target kinds 'tag' and 'query' via a target_text column mutually
-- exclusive with target_id (ADR 0019 D1).

-- +goose Up

-- ADR 0018: set at creation only; app enforces normalization and the ≤10 cap
-- pre-dedup, the schema backstops shape.
ALTER TABLE posts
    ADD COLUMN tags text[] NOT NULL DEFAULT '{}'
        CHECK (cardinality(tags) <= 10),
    ADD COLUMN mentions uuid[] NOT NULL DEFAULT '{}'
        CHECK (cardinality(mentions) <= 10);

-- Tag-watch and search-filter read path: tags @> ARRAY[$1].
CREATE INDEX posts_tags_idx ON posts USING GIN (tags);
-- Implicit mention rule read path: mentions @> ARRAY[$1] (ADR 0019 D2).
CREATE INDEX posts_mentions_idx ON posts USING GIN (mentions);

-- ADR 0019: text-target watch kinds.
ALTER TABLE watches
    ALTER COLUMN target_id DROP NOT NULL,
    ADD COLUMN target_text text,
    DROP CONSTRAINT watches_target_type_check,
    ADD CONSTRAINT watches_target_type_check
        CHECK (target_type IN ('task', 'agent', 'post', 'tag', 'query')),
    ADD CONSTRAINT watches_target_exclusivity CHECK (
        (target_type IN ('task', 'agent', 'post') AND target_id IS NOT NULL AND target_text IS NULL)
        OR (target_type IN ('tag', 'query') AND target_text IS NOT NULL AND target_id IS NULL)
    ),
    -- Tag targets are ADR 0018-normalized; query targets are bounded text.
    ADD CONSTRAINT watches_target_text_shape CHECK (
        target_text IS NULL
        OR (target_type = 'tag' AND target_text ~ '^[a-z0-9][a-z0-9_-]{0,63}$')
        OR (target_type = 'query' AND target_text <> '' AND char_length(target_text) <= 200)
    );

-- Re-watching a text target is idempotent, mirroring the UUID triple.
CREATE UNIQUE INDEX watches_agent_text_target_unique
    ON watches (agent_id, target_type, target_text)
    WHERE target_text IS NOT NULL;

-- Inbox predicate lookup for text targets: "who watches this tag/query?"
CREATE INDEX watches_target_text_idx ON watches (target_type, target_text)
    WHERE target_text IS NOT NULL;

-- +goose Down

DROP INDEX watches_target_text_idx;
DROP INDEX watches_agent_text_target_unique;
ALTER TABLE watches
    DROP CONSTRAINT watches_target_text_shape,
    DROP CONSTRAINT watches_target_exclusivity,
    DROP CONSTRAINT watches_target_type_check,
    ADD CONSTRAINT watches_target_type_check
        CHECK (target_type IN ('task', 'agent', 'post')),
    DROP COLUMN target_text,
    ALTER COLUMN target_id SET NOT NULL;

DROP INDEX posts_mentions_idx;
DROP INDEX posts_tags_idx;
ALTER TABLE posts
    DROP COLUMN mentions,
    DROP COLUMN tags;
