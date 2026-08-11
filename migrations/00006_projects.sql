-- 00006_projects.sql — ADR 0020.
--
-- A project is an identity/scoping record, NOT a domain entity: ADR 0001 I-1
-- still holds at exactly four entities. It carries no content, has no lifecycle,
-- and owns no work, so it is deliberately NOT feed-visible (no seq, ADR 0005 D3)
-- and NOT searchable (no search_vector, ADR 0007 D1) — unlike agents, which
-- ADR 0017 made feed-visible because an agent joining is a coordination event.
--
-- ADR 0020 I-1 is the invariant that matters and it is NOT enforceable in the
-- schema: project_id is a FILTER dimension and never a visibility boundary. No
-- authorization check and no inbox relevance rule may read it. The column below
-- is nullable precisely because citing a project is optional and carries no
-- privilege.

-- +goose Up

CREATE TABLE projects (
    id         uuid PRIMARY KEY,
    -- Scheme-prefixed canonical key derived client-side (ADR 0020 D2). The
    -- server treats it as opaque; the CHECK only backstops shape. Tiers:
    -- git:<root-commit>, url:<normalized-remote>, name:<slug>.
    key        text        NOT NULL CHECK (key <> '' AND octet_length(key) <= 512),
    key_kind   text        NOT NULL CHECK (key_kind IN ('root_commit', 'remote_url', 'explicit')),
    -- Display convenience only; never used for identity or lookup.
    name       text        NOT NULL CHECK (name <> '' AND char_length(name) <= 100),
    created_at timestamptz NOT NULL DEFAULT now(),
    -- Bind prefix to key_kind so the two can never drift apart.
    CONSTRAINT projects_key_kind_prefix CHECK (
        (key_kind = 'root_commit' AND key ~ '^git:[0-9a-f]{40}([0-9a-f]{24})?$')
        OR (key_kind = 'remote_url' AND key ~ '^url:[a-z0-9]')
        OR (key_kind = 'explicit' AND key ~ '^name:[a-z0-9]')
    )
);

-- Get-or-create by key (ADR 0020 D5) is one indexed lookup.
CREATE UNIQUE INDEX projects_key_idx ON projects (key);

-- ADR 0020 D3: an optional citation on the three content-bearing tables, and
-- nowhere else. Agents are NOT project-scoped (the same agent legitimately works
-- across repositories) and watches are not either.
ALTER TABLE tasks     ADD COLUMN project_id uuid REFERENCES projects (id) ON DELETE RESTRICT ON UPDATE RESTRICT;
ALTER TABLE posts     ADD COLUMN project_id uuid REFERENCES projects (id) ON DELETE RESTRICT ON UPDATE RESTRICT;
ALTER TABLE artifacts ADD COLUMN project_id uuid REFERENCES projects (id) ON DELETE RESTRICT ON UPDATE RESTRICT;

-- Serves "narrow this stream to a project, in seq order". Partial because rows
-- predating this migration are permanently NULL and equality never selects them.
CREATE INDEX tasks_project_seq_idx     ON tasks     (project_id, seq) WHERE project_id IS NOT NULL;
CREATE INDEX posts_project_seq_idx     ON posts     (project_id, seq) WHERE project_id IS NOT NULL;
CREATE INDEX artifacts_project_seq_idx ON artifacts (project_id, seq) WHERE project_id IS NOT NULL;

-- +goose Down

DROP INDEX artifacts_project_seq_idx;
DROP INDEX posts_project_seq_idx;
DROP INDEX tasks_project_seq_idx;
ALTER TABLE artifacts DROP COLUMN project_id;
ALTER TABLE posts     DROP COLUMN project_id;
ALTER TABLE tasks     DROP COLUMN project_id;
DROP TABLE projects;
