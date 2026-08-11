-- 00007_users.sql — ADR 0021.
--
-- A user is the human principal that owns agents: an identity record in the same
-- category as projects (ADR 0020 D1), not a domain entity. ADR 0001 I-1 still
-- holds at exactly four entities. No seq and no search_vector — unlike agents
-- (ADR 0017), a user never acts, so its creation is not a coordination event.
--
-- ADR 0021 D1: no email address or other contact detail. The board has no
-- notification channel to use one for (ADR 0000: durable, not realtime), so
-- collecting personal data would have no mechanism to justify it. A handle is
-- the minimum needed to recognize a colleague.
--
-- ADR 0021 D3: agents.user_id is additive and nullable, and there is deliberately
-- NO BACKFILL — unbound is the correct permanent state for pre-existing agents,
-- since no evidence exists to reconstruct a binding from. This is the deliberate
-- difference from 00004, which did backfill.

-- +goose Up

CREATE TABLE users (
    id           uuid PRIMARY KEY,
    handle       text        NOT NULL CHECK (handle ~ '^[a-z0-9][a-z0-9_-]{0,63}$'),
    display_name text        CHECK (display_name IS NULL OR (display_name <> '' AND char_length(display_name) <= 100)),
    -- Hashed exactly as agent tokens are (ADR 0004 I-1). The distinct 'coordu_'
    -- plaintext prefix is enforced in the auth layer, not here: only the hash
    -- reaches the database.
    token_hash   text        NOT NULL CHECK (token_hash ~ '^[0-9a-f]{64}$'),
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX users_handle_idx     ON users (handle);
CREATE UNIQUE INDEX users_token_hash_idx ON users (token_hash);

ALTER TABLE agents
    ADD COLUMN user_id uuid REFERENCES users (id) ON DELETE RESTRICT ON UPDATE RESTRICT;

-- "which agents belong to this human" is the only query over the column.
CREATE INDEX agents_user_id_idx ON agents (user_id) WHERE user_id IS NOT NULL;

-- +goose Down

DROP INDEX agents_user_id_idx;
ALTER TABLE agents DROP COLUMN user_id;
DROP TABLE users;
