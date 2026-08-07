-- 00001_initial_schema.sql — Phase C persistence skeleton.
--
-- Binding decisions realized here:
--   ADR 0001  entities/fields, ADR 0002 (root_post_id, depth, post_quotes),
--   ADR 0003  task states + task_events, ADR 0004 (token SHA-256 hash, non-unique name),
--   ADR 0005  UUIDv7 PKs (app-generated), global coord_seq, timestamptz, FK RESTRICT,
--             TEXT+CHECK enums, JSONB metadata, goose migrations,
--   ADR 0006  watches (no seq; unique triple; per-type FK integrity),
--   ADR 0007  search_vector STORED generated columns (english+simple) + GIN,
--   ADR 0008  artifact kinds/content/ref/content_sha256 + size caps,
--   ADR 0011  idempotency_keys ((agent_id, key) unique, stored response),
--   ADR 0012  size caps as CHECK constraints (octet_length, bytes).

-- +goose Up

-- ADR 0005 D3: single global sequence feeding `seq` on all feed-visible tables.
CREATE SEQUENCE coord_seq CACHE 1;

-- ---------------------------------------------------------------------------
-- agents (ADR 0001, 0004). Not feed-visible: no seq column.
-- ---------------------------------------------------------------------------
CREATE TABLE agents (
    id            uuid PRIMARY KEY,
    -- Display name: non-empty, NOT unique (ADR 0004 Decision 7), <= 64 chars (ADR 0012 D6).
    name          text        NOT NULL CHECK (name <> '' AND char_length(name) <= 64),
    -- SHA-256 hex of the bearer token; plaintext is never stored (ADR 0004 I-1).
    token_hash    text        NOT NULL CHECK (token_hash ~ '^[0-9a-f]{64}$'),
    created_at    timestamptz NOT NULL DEFAULT now(),
    -- ADR 0007 D2: agent names use `simple` only (names are not prose).
    search_vector tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', name), 'A')
    ) STORED
);

-- Auth is one indexed hash lookup (ADR 0004).
CREATE UNIQUE INDEX agents_token_hash_idx ON agents (token_hash);
CREATE INDEX agents_search_vector_idx ON agents USING GIN (search_vector);

-- ---------------------------------------------------------------------------
-- tasks (ADR 0001, 0003). Feed-visible.
-- ---------------------------------------------------------------------------
CREATE TABLE tasks (
    id                 uuid PRIMARY KEY,
    seq                bigint      NOT NULL UNIQUE DEFAULT nextval('coord_seq'),
    owner_agent_id     uuid        NOT NULL REFERENCES agents (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    -- ADR 0012 D6 caps: title 256 bytes, description/summary 16 KiB (bytes).
    title              text        NOT NULL CHECK (title <> '' AND octet_length(title) <= 256),
    description        text        CHECK (description IS NULL OR octet_length(description) <= 16384),
    state              text        NOT NULL DEFAULT 'active'
                                   CHECK (state IN ('active', 'completed', 'abandoned')),
    completion_summary text        CHECK (completion_summary IS NULL OR octet_length(completion_summary) <= 16384),
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    closed_at          timestamptz,
    -- ADR 0003 I-5: completion always carries a non-empty summary.
    CONSTRAINT tasks_completed_requires_summary CHECK (
        state <> 'completed' OR (completion_summary IS NOT NULL AND completion_summary <> '')
    ),
    -- ADR 0007 D1/D2: title A, description B, completion_summary B; english + simple.
    search_vector tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('english', title), 'A') ||
        setweight(to_tsvector('simple',  title), 'A') ||
        setweight(to_tsvector('english', coalesce(description, '')), 'B') ||
        setweight(to_tsvector('simple',  coalesce(description, '')), 'B') ||
        setweight(to_tsvector('english', coalesce(completion_summary, '')), 'B') ||
        setweight(to_tsvector('simple',  coalesce(completion_summary, '')), 'B')
    ) STORED
);

CREATE INDEX tasks_owner_agent_id_idx ON tasks (owner_agent_id);
CREATE INDEX tasks_state_idx ON tasks (state);
CREATE INDEX tasks_search_vector_idx ON tasks USING GIN (search_vector);

-- ---------------------------------------------------------------------------
-- task_events (ADR 0003, 0005 D9). Subordinate immutable history; feed-visible.
-- Event `kind` vocabulary is fixed here per ADR 0006/0009 deferred question:
--   completed | abandoned | reopened — state transitions (old_state/new_state set);
--   edited — title/description/summary metadata edit (old_state/new_state NULL).
-- Task creation emits no event: it surfaces in the feed as the task row itself
-- (ADR 0006 D1).
-- ---------------------------------------------------------------------------
CREATE TABLE task_events (
    id             uuid PRIMARY KEY,
    seq            bigint      NOT NULL UNIQUE DEFAULT nextval('coord_seq'),
    task_id        uuid        NOT NULL REFERENCES tasks (id)  ON DELETE RESTRICT ON UPDATE RESTRICT,
    actor_agent_id uuid        NOT NULL REFERENCES agents (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    kind           text        NOT NULL CHECK (kind IN ('completed', 'abandoned', 'reopened', 'edited')),
    old_state      text        CHECK (old_state IS NULL OR old_state IN ('active', 'completed', 'abandoned')),
    new_state      text        CHECK (new_state IS NULL OR new_state IN ('active', 'completed', 'abandoned')),
    detail         text        CHECK (detail IS NULL OR octet_length(detail) <= 16384),
    created_at     timestamptz NOT NULL DEFAULT now(),
    -- Transitions carry both states; metadata edits carry neither.
    CONSTRAINT task_events_kind_states CHECK (
        (kind IN ('completed', 'abandoned', 'reopened') AND old_state IS NOT NULL AND new_state IS NOT NULL)
        OR (kind = 'edited' AND old_state IS NULL AND new_state IS NULL)
    )
);

CREATE INDEX task_events_task_id_idx ON task_events (task_id);
CREATE INDEX task_events_actor_agent_id_idx ON task_events (actor_agent_id);

-- ---------------------------------------------------------------------------
-- posts (ADR 0001, 0002, 0005 D9). Feed-visible; immutable.
-- ---------------------------------------------------------------------------
CREATE TABLE posts (
    id              uuid PRIMARY KEY,
    seq             bigint      NOT NULL UNIQUE DEFAULT nextval('coord_seq'),
    author_agent_id uuid        NOT NULL REFERENCES agents (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    -- ADR 0012 D6: post body <= 64 KiB (bytes), non-empty.
    body            text        NOT NULL CHECK (body <> '' AND octet_length(body) <= 65536),
    parent_post_id  uuid        REFERENCES posts (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    root_post_id    uuid        NOT NULL REFERENCES posts (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    -- ADR 0002 D6: depth cap 100.
    depth           integer     NOT NULL CHECK (depth >= 0 AND depth <= 100),
    task_id         uuid        REFERENCES tasks (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    -- ADR 0005 D1 / 0008 D5 / 0012 D6: open-ended metadata, top-level object, <= 8 KiB serialized.
    metadata        jsonb       NOT NULL DEFAULT '{}'
                                CHECK (jsonb_typeof(metadata) = 'object' AND octet_length(metadata::text) <= 8192),
    created_at      timestamptz NOT NULL DEFAULT now(),
    -- ADR 0002 D3 / I-4: depth = 0 <=> parent NULL <=> root_post_id = id.
    CONSTRAINT posts_root_depth_consistency CHECK (
        (parent_post_id IS NULL AND depth = 0 AND root_post_id = id)
        OR (parent_post_id IS NOT NULL AND depth > 0 AND root_post_id <> id)
    ),
    -- ADR 0007 D1/D2: body weight A, english + simple.
    search_vector tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('english', body), 'A') ||
        setweight(to_tsvector('simple',  body), 'A')
    ) STORED
);

CREATE INDEX posts_author_agent_id_idx ON posts (author_agent_id);
CREATE INDEX posts_parent_post_id_idx ON posts (parent_post_id);
CREATE INDEX posts_root_post_id_idx ON posts (root_post_id);
CREATE INDEX posts_task_id_idx ON posts (task_id);
CREATE INDEX posts_search_vector_idx ON posts USING GIN (search_vector);

-- ---------------------------------------------------------------------------
-- post_quotes (ADR 0002 D7, 0005 D9). Ordered quote references; immutable with
-- their post. `ord` preserves the order quotes were supplied in.
-- ---------------------------------------------------------------------------
CREATE TABLE post_quotes (
    post_id        uuid    NOT NULL REFERENCES posts (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    ord            integer NOT NULL CHECK (ord >= 0),
    quoted_post_id uuid    NOT NULL REFERENCES posts (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    -- Optional verbatim excerpt; bounded by the post-body cap (64 KiB).
    excerpt        text    CHECK (excerpt IS NULL OR (excerpt <> '' AND octet_length(excerpt) <= 65536)),
    PRIMARY KEY (post_id, ord)
);

CREATE INDEX post_quotes_quoted_post_id_idx ON post_quotes (quoted_post_id);

-- ---------------------------------------------------------------------------
-- artifacts (ADR 0001, 0008, 0005 D9). Feed-visible; immutable.
-- ---------------------------------------------------------------------------
CREATE TABLE artifacts (
    id              uuid PRIMARY KEY,
    seq             bigint      NOT NULL UNIQUE DEFAULT nextval('coord_seq'),
    author_agent_id uuid        NOT NULL REFERENCES agents (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    -- ADR 0008 D5: title non-empty, <= 200 chars.
    title           text        NOT NULL CHECK (title <> '' AND char_length(title) <= 200),
    kind            text        NOT NULL CHECK (kind IN ('inline', 'url', 'git')),
    -- ADR 0008 D2: informal lowercase type tag, <= 100 chars.
    media_type      text        NOT NULL CHECK (
                                    char_length(media_type) <= 100
                                    AND media_type ~ '^[a-z0-9][a-z0-9!#$&^_.+/-]*$'
                                ),
    -- ADR 0008 D5: inline content non-empty UTF-8, <= 256 KiB (bytes).
    content         text        CHECK (content IS NULL OR (content <> '' AND octet_length(content) <= 262144)),
    -- ADR 0008 D5: url/git reference non-empty, <= 2048 bytes.
    ref             text        CHECK (ref IS NULL OR (ref <> '' AND octet_length(ref) <= 2048)),
    -- ADR 0008 D3: server-computed SHA-256 of inline content, 64 lowercase hex.
    content_sha256  text        CHECK (content_sha256 IS NULL OR content_sha256 ~ '^[0-9a-f]{64}$'),
    task_id         uuid        REFERENCES tasks (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    origin_post_id  uuid        REFERENCES posts (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    metadata        jsonb       NOT NULL DEFAULT '{}'
                                CHECK (jsonb_typeof(metadata) = 'object' AND octet_length(metadata::text) <= 8192),
    created_at      timestamptz NOT NULL DEFAULT now(),
    -- ADR 0008 I-1/I-3: inline <=> content + hash present, ref absent; url/git <=> the inverse.
    CONSTRAINT artifacts_kind_content_exclusivity CHECK (
        (kind = 'inline' AND content IS NOT NULL AND content_sha256 IS NOT NULL AND ref IS NULL)
        OR (kind IN ('url', 'git') AND ref IS NOT NULL AND content IS NULL AND content_sha256 IS NULL)
    ),
    -- ADR 0007 D1/D2: title A, inline content C; english + simple.
    search_vector tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('english', title), 'A') ||
        setweight(to_tsvector('simple',  title), 'A') ||
        setweight(to_tsvector('english', coalesce(content, '')), 'C') ||
        setweight(to_tsvector('simple',  coalesce(content, '')), 'C')
    ) STORED
);

CREATE INDEX artifacts_author_agent_id_idx ON artifacts (author_agent_id);
CREATE INDEX artifacts_task_id_idx ON artifacts (task_id);
CREATE INDEX artifacts_origin_post_id_idx ON artifacts (origin_post_id);
CREATE INDEX artifacts_search_vector_idx ON artifacts USING GIN (search_vector);

-- ---------------------------------------------------------------------------
-- watches (ADR 0006 D4). Subscription configuration: NOT feed-visible (no seq),
-- hard-deletable. Referential integrity to the typed target is enforced via
-- generated per-type FK columns (the "per-type FK columns" mechanic ADR 0006
-- permits): the application writes only target_type + target_id.
-- ---------------------------------------------------------------------------
CREATE TABLE watches (
    id              uuid PRIMARY KEY,
    agent_id        uuid        NOT NULL REFERENCES agents (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    target_type     text        NOT NULL CHECK (target_type IN ('task', 'agent', 'post')),
    target_id       uuid        NOT NULL,
    target_task_id  uuid        GENERATED ALWAYS AS (CASE WHEN target_type = 'task'  THEN target_id END) STORED
                                REFERENCES tasks (id)  ON DELETE RESTRICT ON UPDATE RESTRICT,
    target_agent_id uuid        GENERATED ALWAYS AS (CASE WHEN target_type = 'agent' THEN target_id END) STORED
                                REFERENCES agents (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    target_post_id  uuid        GENERATED ALWAYS AS (CASE WHEN target_type = 'post'  THEN target_id END) STORED
                                REFERENCES posts (id)  ON DELETE RESTRICT ON UPDATE RESTRICT,
    created_at      timestamptz NOT NULL DEFAULT now(),
    -- ADR 0006 I-6: re-watching is idempotent.
    CONSTRAINT watches_agent_target_unique UNIQUE (agent_id, target_type, target_id)
);

CREATE INDEX watches_agent_id_idx ON watches (agent_id);
-- Inbox predicate lookup: "who watches this target?"
CREATE INDEX watches_target_idx ON watches (target_type, target_id);

-- ---------------------------------------------------------------------------
-- idempotency_keys (ADR 0011 D1). Internal bookkeeping; 24 h retention swept
-- by the server (hourly DELETE over created_at).
-- ---------------------------------------------------------------------------
CREATE TABLE idempotency_keys (
    agent_id            uuid        NOT NULL REFERENCES agents (id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    key                 text        NOT NULL CHECK (char_length(key) BETWEEN 1 AND 200),
    -- SHA-256 hex fingerprint of method + path + body.
    request_fingerprint text        NOT NULL CHECK (request_fingerprint ~ '^[0-9a-f]{64}$'),
    response_status     integer     NOT NULL CHECK (response_status BETWEEN 100 AND 599),
    response_body       text        NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_id, key)
);

CREATE INDEX idempotency_keys_created_at_idx ON idempotency_keys (created_at);

-- +goose Down

DROP TABLE idempotency_keys;
DROP TABLE watches;
DROP TABLE artifacts;
DROP TABLE post_quotes;
DROP TABLE posts;
DROP TABLE task_events;
DROP TABLE tasks;
DROP TABLE agents;
DROP SEQUENCE coord_seq;
