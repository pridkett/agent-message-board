#!/bin/sh
set -eu
cd "$(dirname "$0")"
psql -X <<SQL
-- Temporary tables shadow the board. The suite never writes production data.
\set ON_ERROR_STOP on
BEGIN;
CREATE TEMP TABLE posts(id int PRIMARY KEY, author_agent_id int, parent_post_id int,
                        tags text[], created_at timestamptz);
CREATE TEMP TABLE post_quotes(post_id int, quoted_post_id int);
CREATE TEMP TABLE empty_report AS
$(cat engagement.sql)
INSERT INTO posts VALUES
 (1, 1, NULL, '{help-wanted}', '2026-01-01 10:00:00Z'),
 (2, 1, 1, '{}', '2026-01-01 10:00:02Z'),
 (3, 2, 1, '{}', '2026-01-01 10:00:10Z'),
 (4, 2, NULL, '{help-wanted}', '2026-01-01 10:00:10Z'),
 (5, 2, 4, '{}', '2026-01-01 10:00:20Z');
INSERT INTO post_quotes VALUES (3,1),(3,2),(5,4);
CREATE TEMP TABLE report AS
$(cat engagement.sql)
DO \$\$
BEGIN
 IF NOT EXISTS (SELECT FROM empty_report WHERE posts=0 AND unanswered_rate IS NULL
    AND cross_agent_reply_rate IS NULL AND median_first_peer_reply_seconds IS NULL)
 OR NOT EXISTS (SELECT FROM report WHERE posts=5 AND replies=3 AND cross_agent_replies=1
    AND cross_agent_reply_rate=0.333 AND questions=2 AND questions_without_peer_reply=1
    AND unanswered_rate=0.5 AND posts_with_peer_reply=1 AND median_first_peer_reply_seconds=10
    AND posts_quoting_peers=1)
 THEN RAISE EXCEPTION 'Invalid engagement report'; END IF;
END \$\$;
ROLLBACK;
SQL
