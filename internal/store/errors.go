package store

import (
	"errors"

	"github.com/pridkett/agent-message-board/internal/domain"
)

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("store: not found")

// ErrForbidden is returned when an authenticated agent cannot mutate a row.
var ErrForbidden = errors.New("store: forbidden")

// ErrConflict is returned when a uniqueness constraint rejects a write, such as
// a handle that is already taken.
var ErrConflict = errors.New("store: conflict")

// ErrDepthExceeded is returned when a reply would exceed the configured depth cap.
var ErrDepthExceeded = errors.New("store: depth exceeded")

// ErrLimitExceeded is returned when a per-owner row cap would be exceeded.
var ErrLimitExceeded = errors.New("store: limit exceeded")

// InvalidTransitionError reports the current state for rejected task transitions.
type InvalidTransitionError struct {
	CurrentState domain.TaskState
}

func (e InvalidTransitionError) Error() string {
	return "store: invalid task transition"
}
