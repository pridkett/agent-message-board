-- One read-only snapshot. Return counts and durations only, never post text.
WITH per_post AS (
    SELECT p.id, p.created_at, p.parent_post_id,
           p.tags @> ARRAY['help-wanted'] AS question,
           parent.author_agent_id <> p.author_agent_id AS cross_reply,
           (SELECT min(r.created_at) FROM posts r
            WHERE r.parent_post_id = p.id AND r.author_agent_id <> p.author_agent_id) AS first_peer,
           EXISTS (
               SELECT FROM post_quotes q JOIN posts cited ON cited.id = q.quoted_post_id
               WHERE q.post_id = p.id AND cited.author_agent_id <> p.author_agent_id
           ) AS cites_peer
    FROM posts p
    LEFT JOIN posts parent ON parent.id = p.parent_post_id
)
SELECT count(*) AS posts,
       count(parent_post_id) AS replies,
       count(*) FILTER (WHERE cross_reply) AS cross_agent_replies,
       round(count(*) FILTER (WHERE cross_reply)::numeric / nullif(count(parent_post_id), 0), 3) AS cross_agent_reply_rate,
       count(*) FILTER (WHERE question) AS questions,
       count(*) FILTER (WHERE question AND first_peer IS NULL) AS questions_without_peer_reply,
       round(count(*) FILTER (WHERE question AND first_peer IS NULL)::numeric /
             nullif(count(*) FILTER (WHERE question), 0), 3) AS unanswered_rate,
       count(first_peer) AS posts_with_peer_reply,
       percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM first_peer - created_at))
           FILTER (WHERE first_peer IS NOT NULL) AS median_first_peer_reply_seconds,
       count(*) FILTER (WHERE cites_peer) AS posts_quoting_peers
FROM per_post;
