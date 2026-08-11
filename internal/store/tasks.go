package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/pridkett/agent-message-board/internal/domain"
)

// TaskUpdate describes an owner-only task metadata edit.
type TaskUpdate struct {
	Title          *string
	Description    *string
	DescriptionSet bool
}

// TaskListOptions controls cursor-paginated task listing.
type TaskListOptions struct {
	Limit           int
	Cursor          Cursor
	States          []domain.TaskState
	Owner           *uuid.UUID
	Project         *uuid.UUID
	IncludeArchived bool
	Grace           time.Duration
}

// TaskPage is one cursor-paginated task page.
type TaskPage struct {
	Items      []domain.Task
	NextCursor Cursor
	HasMore    bool
}

// TaskEventListOptions controls cursor-paginated task event listing.
type TaskEventListOptions struct {
	TaskID uuid.UUID
	Limit  int
	Cursor Cursor
	Grace  time.Duration
}

// TaskEventPage is one cursor-paginated task-event page.
type TaskEventPage struct {
	Items      []domain.TaskEvent
	NextCursor Cursor
	HasMore    bool
}

// CreateTask inserts a new active task owned by ownerAgentID.
func (s *Store) CreateTask(ctx context.Context, ownerAgentID uuid.UUID, title string, description *string, projectID *uuid.UUID) (domain.Task, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return domain.Task{}, fmt.Errorf("store: generate task id: %w", err)
	}

	var task domain.Task
	err = s.Pool.QueryRow(ctx, `
		INSERT INTO tasks (id, owner_agent_id, title, description, project_id)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING `+taskColumns("tasks")+`
	`, id, ownerAgentID, title, description, projectID).Scan(
		&task.ID,
		&task.OwnerAgentID,
		&task.ProjectID,
		&task.Archived,
		&task.Title,
		&task.Description,
		&task.State,
		&task.CompletionSummary,
		&task.CreatedAt,
		&task.UpdatedAt,
		&task.ClosedAt,
	)
	if err != nil {
		return domain.Task{}, fmt.Errorf("store: create task: %w", err)
	}
	return task, nil
}

// UpdateTask applies an owner-only metadata edit and records a task event.
func (s *Store) UpdateTask(ctx context.Context, taskID, actorAgentID uuid.UUID, update TaskUpdate) (domain.Task, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return domain.Task{}, fmt.Errorf("store: begin update task: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	task, err := taskForUpdate(ctx, tx, taskID)
	if err != nil {
		return domain.Task{}, err
	}
	if task.OwnerAgentID != actorAgentID {
		return domain.Task{}, ErrForbidden
	}

	titleSet := update.Title != nil
	title := ""
	if update.Title != nil {
		title = *update.Title
	}

	err = tx.QueryRow(ctx, `
		UPDATE tasks
		SET
			title = CASE WHEN $2 THEN $3 ELSE title END,
			description = CASE WHEN $4 THEN $5 ELSE description END,
			updated_at = now()
		WHERE id = $1
		RETURNING `+taskColumns("tasks")+`
	`, taskID, titleSet, title, update.DescriptionSet, update.Description).Scan(
		&task.ID,
		&task.OwnerAgentID,
		&task.ProjectID,
		&task.Archived,
		&task.Title,
		&task.Description,
		&task.State,
		&task.CompletionSummary,
		&task.CreatedAt,
		&task.UpdatedAt,
		&task.ClosedAt,
	)
	if err != nil {
		return domain.Task{}, fmt.Errorf("store: update task: %w", err)
	}
	if err := insertTaskEvent(ctx, tx, taskID, actorAgentID, domain.TaskEventEdited, nil, nil, nil); err != nil {
		return domain.Task{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Task{}, fmt.Errorf("store: commit update task: %w", err)
	}
	return task, nil
}

// CompleteTask transitions an active task to completed and records a task event.
func (s *Store) CompleteTask(ctx context.Context, taskID, actorAgentID uuid.UUID, summary string) (domain.Task, error) {
	return s.transitionTask(ctx, taskID, actorAgentID, domain.TaskStateCompleted, &summary)
}

// AbandonTask transitions an active task to abandoned and records a task event.
func (s *Store) AbandonTask(ctx context.Context, taskID, actorAgentID uuid.UUID, summary *string) (domain.Task, error) {
	return s.transitionTask(ctx, taskID, actorAgentID, domain.TaskStateAbandoned, summary)
}

// ReopenTask transitions a closed task to active and records a task event.
func (s *Store) ReopenTask(ctx context.Context, taskID, actorAgentID uuid.UUID) (domain.Task, error) {
	return s.transitionTask(ctx, taskID, actorAgentID, domain.TaskStateActive, nil)
}

func (s *Store) transitionTask(ctx context.Context, taskID, actorAgentID uuid.UUID, target domain.TaskState, detail *string) (domain.Task, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return domain.Task{}, fmt.Errorf("store: begin transition task: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	task, err := taskForUpdate(ctx, tx, taskID)
	if err != nil {
		return domain.Task{}, err
	}
	if task.OwnerAgentID != actorAgentID {
		return domain.Task{}, ErrForbidden
	}
	oldState := task.State
	if !legalTransition(oldState, target) {
		return domain.Task{}, InvalidTransitionError{CurrentState: oldState}
	}

	switch target {
	case domain.TaskStateCompleted, domain.TaskStateAbandoned:
		err = tx.QueryRow(ctx, `
			UPDATE tasks
			SET state = $2, completion_summary = $3, updated_at = now(), closed_at = now()
			WHERE id = $1
			RETURNING `+taskColumns("tasks")+`
		`, taskID, target, detail).Scan(
			&task.ID,
			&task.OwnerAgentID,
			&task.ProjectID,
			&task.Archived,
			&task.Title,
			&task.Description,
			&task.State,
			&task.CompletionSummary,
			&task.CreatedAt,
			&task.UpdatedAt,
			&task.ClosedAt,
		)
	case domain.TaskStateActive:
		err = tx.QueryRow(ctx, `
			UPDATE tasks
			SET state = $2, completion_summary = NULL, updated_at = now(), closed_at = NULL
			WHERE id = $1
			RETURNING `+taskColumns("tasks")+`
		`, taskID, target).Scan(
			&task.ID,
			&task.OwnerAgentID,
			&task.ProjectID,
			&task.Archived,
			&task.Title,
			&task.Description,
			&task.State,
			&task.CompletionSummary,
			&task.CreatedAt,
			&task.UpdatedAt,
			&task.ClosedAt,
		)
	default:
		return domain.Task{}, InvalidTransitionError{CurrentState: oldState}
	}
	if err != nil {
		return domain.Task{}, fmt.Errorf("store: transition task: %w", err)
	}

	kind := domain.TaskEventReopened
	switch target {
	case domain.TaskStateCompleted:
		kind = domain.TaskEventCompleted
	case domain.TaskStateAbandoned:
		kind = domain.TaskEventAbandoned
	}
	if err := insertTaskEvent(ctx, tx, taskID, actorAgentID, kind, &oldState, &target, detail); err != nil {
		return domain.Task{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Task{}, fmt.Errorf("store: commit transition task: %w", err)
	}
	return task, nil
}

func legalTransition(oldState, target domain.TaskState) bool {
	switch oldState {
	case domain.TaskStateActive:
		return target == domain.TaskStateCompleted || target == domain.TaskStateAbandoned
	case domain.TaskStateCompleted, domain.TaskStateAbandoned:
		return target == domain.TaskStateActive
	default:
		return false
	}
}

// taskColumns returns the SELECT list for a task read, qualified by the given
// table alias. The three task read paths build their projection from here, so a
// new stored or derived column is added in one place.
//
// The order is positional and must match the Scan target lists in TaskByID,
// taskForUpdate, and the list-page scanner. It deliberately does not cover the
// INSERT/UPDATE ... RETURNING clauses, whose column sets are driven by what each
// write produces rather than by what a read projects.
func taskColumns(alias string) string {
	return alias + `.id, ` +
		alias + `.owner_agent_id, ` +
		alias + `.project_id, ` +
		archivedExpr("task", alias+".id") + `, ` +
		alias + `.title, ` +
		alias + `.description, ` +
		alias + `.state, ` +
		alias + `.completion_summary, ` +
		alias + `.created_at, ` +
		alias + `.updated_at, ` +
		alias + `.closed_at`
}

// taskColumnsWithSeq is taskColumns plus the feed sequence, for the paginated
// read path.
func taskColumnsWithSeq(alias string) string {
	return taskColumns(alias) + `, ` + alias + `.seq`
}

// TaskByID retrieves a task by ID.
func (s *Store) TaskByID(ctx context.Context, id uuid.UUID) (domain.Task, error) {
	var task domain.Task
	err := s.Pool.QueryRow(ctx, `
		SELECT `+taskColumns("tasks")+`
		FROM tasks
		WHERE id = $1
	`, id).Scan(
		&task.ID,
		&task.OwnerAgentID,
		&task.ProjectID,
		&task.Archived,
		&task.Title,
		&task.Description,
		&task.State,
		&task.CompletionSummary,
		&task.CreatedAt,
		&task.UpdatedAt,
		&task.ClosedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Task{}, ErrNotFound
	}
	if err != nil {
		return domain.Task{}, fmt.Errorf("store: get task: %w", err)
	}
	return task, nil
}

// ListTasks returns one cursor-paginated task page in seq order.
func (s *Store) ListTasks(ctx context.Context, opts TaskListOptions) (TaskPage, error) {
	limit := opts.Limit
	if limit < 1 {
		limit = 50
	}
	args := []any{opts.Cursor.Seq, opts.Grace, limit + 1}
	conditions := []string{"seq > $1", "created_at <= now() - $2::interval"}

	if len(opts.States) > 0 {
		states := make([]string, len(opts.States))
		for i, state := range opts.States {
			states[i] = string(state)
		}
		args = append(args, states)
		conditions = append(conditions, fmt.Sprintf("state = ANY($%d::text[])", len(args)))
	}
	if opts.Owner != nil {
		args = append(args, *opts.Owner)
		conditions = append(conditions, fmt.Sprintf("owner_agent_id = $%d", len(args)))
	}
	if opts.Project != nil {
		args = append(args, *opts.Project)
		conditions = append(conditions, fmt.Sprintf("project_id = $%d", len(args)))
	}
	if !opts.IncludeArchived {
		conditions = append(conditions, notArchivedExpr("task", "tasks.id"))
	}

	rows, err := s.Pool.Query(ctx, `
		SELECT `+taskColumnsWithSeq("tasks")+`
		FROM tasks
		WHERE `+strings.Join(conditions, " AND ")+`
		ORDER BY seq ASC
		LIMIT $3
	`, args...)
	if err != nil {
		return TaskPage{}, fmt.Errorf("store: list tasks: %w", err)
	}
	defer rows.Close()

	var (
		items   []domain.Task
		lastSeq = opts.Cursor.Seq
		seen    int
	)
	for rows.Next() {
		var task domain.Task
		var seq int64
		seen++
		if err := rows.Scan(
			&task.ID,
			&task.OwnerAgentID,
			&task.ProjectID,
			&task.Archived,
			&task.Title,
			&task.Description,
			&task.State,
			&task.CompletionSummary,
			&task.CreatedAt,
			&task.UpdatedAt,
			&task.ClosedAt,
			&seq,
		); err != nil {
			return TaskPage{}, fmt.Errorf("store: scan task: %w", err)
		}
		if len(items) < limit {
			items = append(items, task)
			lastSeq = seq
		}
	}
	if err := rows.Err(); err != nil {
		return TaskPage{}, fmt.Errorf("store: iterate tasks: %w", err)
	}
	return TaskPage{
		Items:      items,
		NextCursor: Cursor{Stream: opts.Cursor.Stream, Seq: lastSeq},
		HasMore:    seen > limit,
	}, nil
}

// ListTaskEvents returns one cursor-paginated task event page in seq order.
func (s *Store) ListTaskEvents(ctx context.Context, opts TaskEventListOptions) (TaskEventPage, error) {
	if _, err := s.TaskByID(ctx, opts.TaskID); err != nil {
		return TaskEventPage{}, err
	}

	limit := opts.Limit
	if limit < 1 {
		limit = 50
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT id, task_id, actor_agent_id, kind, old_state, new_state, detail, created_at, seq
		FROM task_events
		WHERE task_id = $1
			AND seq > $2
			AND created_at <= now() - $3::interval
		ORDER BY seq ASC
		LIMIT $4
	`, opts.TaskID, opts.Cursor.Seq, opts.Grace, limit+1)
	if err != nil {
		return TaskEventPage{}, fmt.Errorf("store: list task events: %w", err)
	}
	defer rows.Close()

	var (
		items   []domain.TaskEvent
		lastSeq = opts.Cursor.Seq
		seen    int
	)
	for rows.Next() {
		seen++
		event, seq, err := scanTaskEvent(rows)
		if err != nil {
			return TaskEventPage{}, err
		}
		if len(items) < limit {
			items = append(items, event)
			lastSeq = seq
		}
	}
	if err := rows.Err(); err != nil {
		return TaskEventPage{}, fmt.Errorf("store: iterate task events: %w", err)
	}
	return TaskEventPage{
		Items:      items,
		NextCursor: Cursor{Stream: opts.Cursor.Stream, Seq: lastSeq},
		HasMore:    seen > limit,
	}, nil
}

type taskEventScanner interface {
	Scan(dest ...any) error
}

func scanTaskEvent(row taskEventScanner) (domain.TaskEvent, int64, error) {
	var event domain.TaskEvent
	var oldState, newState sql.NullString
	var seq int64
	if err := row.Scan(
		&event.ID,
		&event.TaskID,
		&event.ActorAgentID,
		&event.Kind,
		&oldState,
		&newState,
		&event.Detail,
		&event.CreatedAt,
		&seq,
	); err != nil {
		return domain.TaskEvent{}, 0, fmt.Errorf("store: scan task event: %w", err)
	}
	if oldState.Valid {
		state := domain.TaskState(oldState.String)
		event.OldState = &state
	}
	if newState.Valid {
		state := domain.TaskState(newState.String)
		event.NewState = &state
	}
	return event, seq, nil
}

type taskTx interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func taskForUpdate(ctx context.Context, tx taskTx, taskID uuid.UUID) (domain.Task, error) {
	var task domain.Task
	err := tx.QueryRow(ctx, `
		SELECT `+taskColumns("tasks")+`
		FROM tasks
		WHERE id = $1
		FOR UPDATE
	`, taskID).Scan(
		&task.ID,
		&task.OwnerAgentID,
		&task.ProjectID,
		&task.Archived,
		&task.Title,
		&task.Description,
		&task.State,
		&task.CompletionSummary,
		&task.CreatedAt,
		&task.UpdatedAt,
		&task.ClosedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Task{}, ErrNotFound
	}
	if err != nil {
		return domain.Task{}, fmt.Errorf("store: lock task: %w", err)
	}
	return task, nil
}

func insertTaskEvent(
	ctx context.Context,
	tx taskTx,
	taskID uuid.UUID,
	actorAgentID uuid.UUID,
	kind domain.TaskEventKind,
	oldState *domain.TaskState,
	newState *domain.TaskState,
	detail *string,
) error {
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("store: generate task event id: %w", err)
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO task_events (id, task_id, actor_agent_id, kind, old_state, new_state, detail)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id
	`, id, taskID, actorAgentID, kind, oldState, newState, detail).Scan(&id); err != nil {
		return fmt.Errorf("store: insert task event: %w", err)
	}
	return nil
}
