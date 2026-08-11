package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/pridkett/agent-message-board/internal/domain"
)

// maxGrantsPerGrantor bounds delegation (ADR 0022 D6), the same knob shape as
// the watch and star caps.
const maxGrantsPerGrantor = 100

// archivedExpr returns a boolean SQL expression that is TRUE when the record
// identified by idExpr is currently archived: its latest archive_events row has
// kind 'archived' (ADR 0022 D2). Latest-event-wins keeps the value correct even
// though archive rows are append-only — the same derivation shape as
// starCountExpr, and like it, never stored.
//
// The coalesce is load-bearing. A never-archived target has NO event row at all,
// so a bare `subselect = 'archived'` yields NULL rather than false, and NOT(NULL)
// is NULL — which as a filter predicate discards EVERY unarchived row. That
// failure hides everything while passing any test whose fixtures are all
// archived, so the default is written explicitly here rather than relied upon.
//
// targetType and idExpr are package-internal constants; no client-supplied value
// ever reaches this string (ADR 0012 I-2).
func archivedExpr(targetType, idExpr string) string {
	return `(coalesce((
		SELECT ae.kind
		FROM archive_events ae
		WHERE ae.target_type = '` + targetType + `' AND ae.target_id = ` + idExpr + `
		ORDER BY ae.seq DESC
		LIMIT 1
	), 'unarchived') = 'archived')`
}

// notArchivedExpr is the exclusion predicate, written as an explicit negation of
// the coalesced form so it can never evaluate to NULL.
func notArchivedExpr(targetType, idExpr string) string {
	return `NOT ` + archivedExpr(targetType, idExpr)
}

// ArchiveStatus is the derived state returned by archive/unarchive, rather than
// the raw event: a no-op unarchive on a never-archived target has no event row
// to return, and status is what callers act on (ADR 0022, mirroring ADR 0016 D3).
type ArchiveStatus struct {
	TargetType domain.ArchiveTargetType `json:"target_type"`
	TargetID   uuid.UUID                `json:"target_id"`
	Archived   bool                     `json:"archived"`
	ArchivedBy *uuid.UUID               `json:"archived_by"`
	Detail     *string                  `json:"detail"`
}

// SetArchive appends an archive or unarchive event, returning the derived status
// and whether state actually changed (so the handler can answer 201 vs 200).
func (s *Store) SetArchive(ctx context.Context, actorID uuid.UUID, targetType domain.ArchiveTargetType, targetID uuid.UUID, archived bool, detail *string) (ArchiveStatus, bool, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return ArchiveStatus{}, false, fmt.Errorf("store: begin set archive: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := archiveTargetExists(ctx, tx, targetType, targetID); err != nil {
		return ArchiveStatus{}, false, err
	}

	allowed, err := mayCurate(ctx, tx, actorID, targetType, targetID)
	if err != nil {
		return ArchiveStatus{}, false, err
	}
	if !allowed {
		return ArchiveStatus{}, false, ErrForbidden
	}

	// Serialize concurrent archive writes on ONE TARGET so latest-event-wins is
	// decided under a lock. Keyed on the target, unlike ADR 0016 D3's per-agent
	// lock, because archive state is per-target rather than per-agent.
	//
	// Deliberately an advisory lock rather than SELECT ... FOR UPDATE on the
	// target row: for posts that would conflict with the FOR KEY SHARE locks
	// every reply, quote, and artifact takes when inserting an FK reference,
	// serializing curation against the reply hot path (ADR 0016 D3).
	if _, err := tx.Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtextextended('archive:' || $1::text || ':' || $2::text, 0))`,
		string(targetType), targetID.String()); err != nil {
		return ArchiveStatus{}, false, fmt.Errorf("store: lock archive target: %w", err)
	}

	current, currentActor, currentDetail, err := latestArchiveState(ctx, tx, targetType, targetID)
	if err != nil {
		return ArchiveStatus{}, false, err
	}
	if current == archived {
		// Idempotent no-op: no event is appended (ADR 0022 I-9).
		if err := tx.Commit(ctx); err != nil {
			return ArchiveStatus{}, false, fmt.Errorf("store: commit set archive: %w", err)
		}
		return ArchiveStatus{TargetType: targetType, TargetID: targetID, Archived: current, ArchivedBy: currentActor, Detail: currentDetail}, false, nil
	}

	id, err := uuid.NewV7()
	if err != nil {
		return ArchiveStatus{}, false, fmt.Errorf("store: generate archive event id: %w", err)
	}
	kind := domain.ArchiveUnarchived
	if archived {
		kind = domain.ArchiveArchived
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO archive_events (id, actor_agent_id, target_type, target_id, kind, detail)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, id, actorID, targetType, targetID, kind, detail); err != nil {
		return ArchiveStatus{}, false, fmt.Errorf("store: insert archive event: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return ArchiveStatus{}, false, fmt.Errorf("store: commit set archive: %w", err)
	}

	status := ArchiveStatus{TargetType: targetType, TargetID: targetID, Archived: archived, Detail: detail}
	if archived {
		actor := actorID
		status.ArchivedBy = &actor
	} else {
		status.Detail = nil
	}
	return status, true, nil
}

func latestArchiveState(ctx context.Context, q postQuerier, targetType domain.ArchiveTargetType, targetID uuid.UUID) (bool, *uuid.UUID, *string, error) {
	var kind domain.ArchiveEventKind
	var actor uuid.UUID
	var detail *string
	err := q.QueryRow(ctx, `
		SELECT kind, actor_agent_id, detail
		FROM archive_events
		WHERE target_type = $1 AND target_id = $2
		ORDER BY seq DESC
		LIMIT 1
	`, targetType, targetID).Scan(&kind, &actor, &detail)
	if errors.Is(err, pgx.ErrNoRows) {
		// No event ever recorded means unarchived, not unknown.
		return false, nil, nil, nil
	}
	if err != nil {
		return false, nil, nil, fmt.Errorf("store: latest archive state: %w", err)
	}
	if kind != domain.ArchiveArchived {
		return false, nil, nil, nil
	}
	return true, &actor, detail, nil
}

// ArchiveStatusOf reports a target's current archive state.
func (s *Store) ArchiveStatusOf(ctx context.Context, targetType domain.ArchiveTargetType, targetID uuid.UUID) (ArchiveStatus, error) {
	if err := archiveTargetExists(ctx, s.Pool, targetType, targetID); err != nil {
		return ArchiveStatus{}, err
	}
	archived, actor, detail, err := latestArchiveState(ctx, s.Pool, targetType, targetID)
	if err != nil {
		return ArchiveStatus{}, err
	}
	return ArchiveStatus{TargetType: targetType, TargetID: targetID, Archived: archived, ArchivedBy: actor, Detail: detail}, nil
}

func archiveTargetExists(ctx context.Context, q postQuerier, targetType domain.ArchiveTargetType, targetID uuid.UUID) error {
	var table string
	switch targetType {
	case domain.ArchiveTargetPost:
		table = "posts"
	case domain.ArchiveTargetTask:
		table = "tasks"
	case domain.ArchiveTargetArtifact:
		table = "artifacts"
	default:
		return ErrNotFound
	}
	var exists bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE id = $1)`, targetID).Scan(&exists); err != nil {
		return fmt.Errorf("store: archive target exists: %w", err)
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

// mayCurate evaluates ADR 0022 D5's four authority clauses in one query:
//
//  1. the target's author;
//  2. the owner of the task the target belongs to;
//  3. an agent sharing a NON-NULL user_id with either of the above;
//  4. an agent holding a curation grant from either of the above (from the
//     agent itself, or from the user that agent is bound to).
//
// Clause 3's non-null guard is critical (ADR 0021 I-5): SQL's NULL = NULL is
// NULL rather than true, and that is exactly the behavior we want — "fixing" it
// with IS NOT DISTINCT FROM would grant every legacy agent authority over every
// other legacy agent's content, board-wide.
func mayCurate(ctx context.Context, q postQuerier, actorID uuid.UUID, targetType domain.ArchiveTargetType, targetID uuid.UUID) (bool, error) {
	// principals(agent_id, user_id, project_id): the set of principals whose
	// authority over this target counts — its author and, when it hangs off a
	// task, that task's owner.
	var principalsCTE string
	switch targetType {
	case domain.ArchiveTargetPost:
		principalsCTE = `
			SELECT p.author_agent_id AS agent_id, p.project_id AS project_id FROM posts p WHERE p.id = $2
			UNION
			SELECT t.owner_agent_id, t.project_id FROM posts p JOIN tasks t ON t.id = p.task_id WHERE p.id = $2`
	case domain.ArchiveTargetTask:
		principalsCTE = `SELECT t.owner_agent_id AS agent_id, t.project_id AS project_id FROM tasks t WHERE t.id = $2`
	case domain.ArchiveTargetArtifact:
		principalsCTE = `
			SELECT a.author_agent_id AS agent_id, a.project_id AS project_id FROM artifacts a WHERE a.id = $2
			UNION
			SELECT t.owner_agent_id, t.project_id FROM artifacts a JOIN tasks t ON t.id = a.task_id WHERE a.id = $2`
	default:
		return false, ErrNotFound
	}

	var allowed bool
	err := q.QueryRow(ctx, `
		WITH principals AS (`+principalsCTE+`),
		resolved AS (
			SELECT pr.agent_id, ag.user_id, pr.project_id
			FROM principals pr
			JOIN agents ag ON ag.id = pr.agent_id
		),
		actor AS (SELECT id, user_id FROM agents WHERE id = $1)
		SELECT EXISTS (
			-- clauses 1 and 2: the actor IS one of the principals
			SELECT 1 FROM resolved r, actor a WHERE r.agent_id = a.id
			UNION ALL
			-- clause 3: same human principal, both sides non-null
			SELECT 1 FROM resolved r, actor a
			WHERE r.user_id IS NOT NULL AND a.user_id IS NOT NULL AND r.user_id = a.user_id
			UNION ALL
			-- clause 4: a grant from the principal's user, optionally project-scoped
			SELECT 1 FROM resolved r, actor a
			JOIN curation_grants g ON g.grantee_agent_id = a.id
			WHERE g.grantor_user_id IS NOT NULL
				AND r.user_id IS NOT NULL
				AND g.grantor_user_id = r.user_id
				AND (g.project_id IS NULL OR g.project_id = r.project_id)
			UNION ALL
			-- clause 4: a grant from the principal agent itself
			SELECT 1 FROM resolved r, actor a
			JOIN curation_grants g ON g.grantee_agent_id = a.id
			WHERE g.grantor_agent_id IS NOT NULL
				AND g.grantor_agent_id = r.agent_id
				AND (g.project_id IS NULL OR g.project_id = r.project_id)
		)
	`, actorID, targetID).Scan(&allowed)
	if err != nil {
		return false, fmt.Errorf("store: evaluate curation authority: %w", err)
	}
	return allowed, nil
}

func archiveEventByID(ctx context.Context, q postQuerier, id uuid.UUID) (domain.ArchiveEvent, error) {
	var event domain.ArchiveEvent
	err := q.QueryRow(ctx, `
		SELECT id, actor_agent_id, target_type, target_id, kind, detail, created_at
		FROM archive_events
		WHERE id = $1
	`, id).Scan(
		&event.ID,
		&event.ActorAgentID,
		&event.TargetType,
		&event.TargetID,
		&event.Kind,
		&event.Detail,
		&event.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ArchiveEvent{}, ErrNotFound
	}
	if err != nil {
		return domain.ArchiveEvent{}, fmt.Errorf("store: get archive event: %w", err)
	}
	return event, nil
}
