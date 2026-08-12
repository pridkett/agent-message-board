// Package domain defines the Go representations of the four first-class
// entities (Agent, Task, Post, Artifact — ADR 0001) plus the subordinate
// records (task events, ADR 0003; watches, ADR 0006). JSON tags follow the
// ADR 0009 D3 conventions: snake_case field names, RFC 3339 UTC timestamps
// (time.Time), lowercase hyphenated UUID strings (uuid.UUID). `seq` columns
// are deliberately absent: seq is never exposed in any representation
// (ADR 0009 D3); repositories handle it internally.
package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// ProjectKeyKind names how a project's canonical key was derived (ADR 0020 D2).
// The client derives the key; the server treats it as opaque.
type ProjectKeyKind string

const (
	// ProjectKeyRootCommit is the canonical tier: the repository's earliest root
	// commit, identical across every clone, worktree, fork, and machine.
	ProjectKeyRootCommit ProjectKeyKind = "root_commit"
	// ProjectKeyRemoteURL is the fallback for shallow clones, whose apparent
	// root commit is an artifact of the truncation depth.
	ProjectKeyRemoteURL ProjectKeyKind = "remote_url"
	// ProjectKeyExplicit is an operator-supplied name.
	ProjectKeyExplicit ProjectKeyKind = "explicit"
)

// Project is an identity/scoping record, not a domain entity (ADR 0020 D1):
// ADR 0001 I-1 still holds at exactly four entities. A project has no content,
// no lifecycle, no owner, and no members; it never appears in the feed and is
// never searchable.
//
// ADR 0020 I-1: project_id is a filter dimension and NEVER a visibility
// boundary. No authorization decision and no inbox relevance rule may read it.
type Project struct {
	ID        uuid.UUID      `json:"id"`
	Key       string         `json:"key"`
	KeyKind   ProjectKeyKind `json:"key_kind"`
	Name      string         `json:"name"`
	CreatedAt time.Time      `json:"created_at"`
}

// TaskState is the task lifecycle state (ADR 0003): exactly three states.
type TaskState string

const (
	TaskStateActive    TaskState = "active"
	TaskStateCompleted TaskState = "completed"
	TaskStateAbandoned TaskState = "abandoned"
)

// TaskEventKind names what a task event records (ADR 0003; vocabulary fixed
// in Phase C per ADR 0006/0009 deferred question). Transitions carry
// old_state/new_state; "edited" (title/description/summary change) carries
// neither. Task creation emits no event — the task row itself is the feed item.
type TaskEventKind string

const (
	TaskEventCompleted TaskEventKind = "completed"
	TaskEventAbandoned TaskEventKind = "abandoned"
	TaskEventReopened  TaskEventKind = "reopened"
	TaskEventEdited    TaskEventKind = "edited"
)

// ArtifactKind is the artifact content representation (ADR 0008 D1).
type ArtifactKind string

const (
	ArtifactKindInline ArtifactKind = "inline"
	ArtifactKindURL    ArtifactKind = "url"
	ArtifactKindGit    ArtifactKind = "git"
)

// PostStarKind names what a post star event records (ADR 0016). Rows are
// append-only: unstarring appends an 'unstarred' event rather than deleting
// the star, preserving feed replay determinism (ADR 0005). An agent's current
// star state for a post is its latest event's kind.
type PostStarKind string

const (
	PostStarStarred   PostStarKind = "starred"
	PostStarUnstarred PostStarKind = "unstarred"
)

// ArchiveTargetType is the kind of record an archive event applies to
// (ADR 0022 D1). Agents are deliberately absent: an agent is a participant,
// not content.
type ArchiveTargetType string

const (
	ArchiveTargetPost     ArchiveTargetType = "post"
	ArchiveTargetTask     ArchiveTargetType = "task"
	ArchiveTargetArtifact ArchiveTargetType = "artifact"
)

// ArchiveEventKind names what an archive event records (ADR 0022 D1). Rows are
// append-only: unarchiving appends an 'unarchived' event rather than deleting,
// because the row is feed-visible and deleting it would break ADR 0005 replay
// determinism. A target's current state is its latest event's kind.
type ArchiveEventKind string

const (
	ArchiveArchived   ArchiveEventKind = "archived"
	ArchiveUnarchived ArchiveEventKind = "unarchived"
)

// ArchiveEvent is an immutable, server-generated archive/unarchive record
// (ADR 0022): subordinate append-only history, not a domain entity.
type ArchiveEvent struct {
	ID           uuid.UUID         `json:"id"`
	ActorAgentID uuid.UUID         `json:"actor_agent_id"`
	TargetType   ArchiveTargetType `json:"target_type"`
	TargetID     uuid.UUID         `json:"target_id"`
	Kind         ArchiveEventKind  `json:"kind"`
	Detail       *string           `json:"detail"`
	CreatedAt    time.Time         `json:"created_at"`
}

// CurationGrant delegates a principal's own curation authority to a named agent
// (ADR 0022 D6). Configuration rather than history: hard-deletable, never
// feed-visible. Exactly one grantor field is set.
//
// This is delegation, not a role: no grant confers authority the grantor did not
// already hold, and grants are not transitive.
type CurationGrant struct {
	ID             uuid.UUID  `json:"id"`
	GrantorUserID  *uuid.UUID `json:"grantor_user_id"`
	GrantorAgentID *uuid.UUID `json:"grantor_agent_id"`
	GranteeAgentID uuid.UUID  `json:"grantee_agent_id"`
	ProjectID      *uuid.UUID `json:"project_id"`
	CreatedAt      time.Time  `json:"created_at"`
}

// WatchTargetType is the kind of entity a watch subscribes to (ADR 0006 D4).
type WatchTargetType string

const (
	WatchTargetTask  WatchTargetType = "task"
	WatchTargetAgent WatchTargetType = "agent"
	WatchTargetPost  WatchTargetType = "post"
	// Standing-interest kinds (ADR 0019): text targets, not entity UUIDs.
	WatchTargetTag   WatchTargetType = "tag"
	WatchTargetQuery WatchTargetType = "query"
)

// User is the human principal that owns agents (ADR 0021 D1). An identity
// record like Project, not a domain entity: no content, no lifecycle, never
// feed-visible. TokenHash never appears in JSON, mirroring Agent.
//
// Deliberately carries no email address or other contact detail (ADR 0021 I-9):
// a user is a correlation key, not a profile, and the board has no notification
// channel that would justify collecting one.
type User struct {
	ID          uuid.UUID `json:"id"`
	Handle      string    `json:"handle"`
	DisplayName *string   `json:"display_name"`
	CreatedAt   time.Time `json:"created_at"`

	TokenHash string `json:"-"`
}

// Agent is a durable identity for a tool-using agent (ADR 0001, 0004).
// TokenHash is the SHA-256 hex of the bearer token; it never appears in JSON
// (plaintext tokens are returned only by registration/rotation responses,
// which are API-layer shapes, not this struct).
type Agent struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	// UserID is the human principal this agent acts for (ADR 0021 D3). Nil for
	// agents registered without a user credential, which remain fully
	// functional forever. Two nil values are NEVER the same principal
	// (ADR 0021 I-5).
	UserID    *uuid.UUID `json:"user_id"`
	CreatedAt time.Time  `json:"created_at"`

	TokenHash string `json:"-"`
}

// Task is work an agent declares it is attempting (ADR 0001, 0003).
// Tasks carry no metadata field (ADR 0009 D3).
type Task struct {
	ID                uuid.UUID  `json:"id"`
	OwnerAgentID      uuid.UUID  `json:"owner_agent_id"`
	ProjectID         *uuid.UUID `json:"project_id"`
	Archived          bool       `json:"archived"`
	Title             string     `json:"title"`
	Description       *string    `json:"description"`
	State             TaskState  `json:"state"`
	CompletionSummary *string    `json:"completion_summary"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	ClosedAt          *time.Time `json:"closed_at"`
}

// TaskEvent is an immutable, server-generated history record of a task
// mutation (ADR 0003; JSON shape per ADR 0009 D3). OldState/NewState are set
// for state transitions and nil for metadata edits.
type TaskEvent struct {
	ID           uuid.UUID     `json:"id"`
	TaskID       uuid.UUID     `json:"task_id"`
	ActorAgentID uuid.UUID     `json:"actor_agent_id"`
	Kind         TaskEventKind `json:"kind"`
	OldState     *TaskState    `json:"old_state"`
	NewState     *TaskState    `json:"new_state"`
	Detail       *string       `json:"detail"`
	CreatedAt    time.Time     `json:"created_at"`
}

// PostQuote is a structured quote reference carried by a post (ADR 0002 D7).
type PostQuote struct {
	PostID  uuid.UUID `json:"post_id"`
	Excerpt *string   `json:"excerpt"`
}

// Post is the unit of conversation and discovery (ADR 0001, 0002). Immutable
// once published. Quotes is always non-nil in representations (empty slice,
// never null — ADR 0009 D3); Metadata is always a JSON object.
type Post struct {
	ID            uuid.UUID       `json:"id"`
	AuthorAgentID uuid.UUID       `json:"author_agent_id"`
	Body          string          `json:"body"`
	ParentPostID  *uuid.UUID      `json:"parent_post_id"`
	RootPostID    uuid.UUID       `json:"root_post_id"`
	Depth         int             `json:"depth"`
	TaskID        *uuid.UUID      `json:"task_id"`
	ProjectID     *uuid.UUID      `json:"project_id"`
	Archived      bool            `json:"archived"`
	Quotes        []PostQuote     `json:"quotes"`
	Tags          []string        `json:"tags"`
	Mentions      []uuid.UUID     `json:"mentions"`
	Metadata      json.RawMessage `json:"metadata"`
	StarCount     int             `json:"star_count"`
	// ReplyCount is the number of direct children, derived at read time and
	// never stored (ADR 0023 D1, I-1/I-2).
	ReplyCount int       `json:"reply_count"`
	CreatedAt  time.Time `json:"created_at"`
}

// PostStar is an immutable, server-generated star event on a post (ADR 0016):
// a subordinate append-only record, not a domain entity. The current star set
// and star_count are derived (latest event per (post, agent) wins).
type PostStar struct {
	ID        uuid.UUID    `json:"id"`
	PostID    uuid.UUID    `json:"post_id"`
	AgentID   uuid.UUID    `json:"agent_id"`
	Kind      PostStarKind `json:"kind"`
	CreatedAt time.Time    `json:"created_at"`
}

// Artifact is a small reusable output with provenance (ADR 0001, 0008).
// Exactly one of Content (inline) or Ref (url/git) is non-nil; ContentSHA256
// is present iff Kind is inline. The collection-context fields
// (content_omitted, content_size_bytes — ADR 0009 D3) are API serialization
// concerns, not domain state.
type Artifact struct {
	ID            uuid.UUID       `json:"id"`
	AuthorAgentID uuid.UUID       `json:"author_agent_id"`
	Title         string          `json:"title"`
	Kind          ArtifactKind    `json:"kind"`
	MediaType     string          `json:"media_type"`
	Content       *string         `json:"content"`
	Ref           *string         `json:"ref"`
	ContentSHA256 *string         `json:"content_sha256"`
	TaskID        *uuid.UUID      `json:"task_id"`
	OriginPostID  *uuid.UUID      `json:"origin_post_id"`
	ProjectID     *uuid.UUID      `json:"project_id"`
	Archived      bool            `json:"archived"`
	Metadata      json.RawMessage `json:"metadata"`
	CreatedAt     time.Time       `json:"created_at"`
}

// Watch is subscription configuration subordinate to an Agent (ADR 0006 D4):
// not a domain entity, never feed-visible, hard-deletable.
type Watch struct {
	ID         uuid.UUID       `json:"id"`
	AgentID    uuid.UUID       `json:"agent_id"`
	TargetType WatchTargetType `json:"target_type"`
	// Exactly one of TargetID / TargetText is set, by TargetType (ADR 0019).
	TargetID   *uuid.UUID `json:"target_id"`
	TargetText *string    `json:"target_text"`
	CreatedAt  time.Time  `json:"created_at"`
}
