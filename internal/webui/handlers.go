package webui

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
)

// Page sizing: detail pages load one maximal page (the ADR 0012 cap) and
// signal truncation instead of paginating; list pages cursor-paginate.
const (
	listPageSize = 50
	maxPageSize  = 200
)

// --- feed ---

type conversation struct {
	RootURL      string
	Opening      *itemView
	Latest       *itemView
	OpenQuestion bool
}

type feedData struct {
	Activity      bool
	Conversations []conversation
	Title         string
	Items         []itemView
	Tail          int
	MoreTail      int // 0 when the tail cap is reached
}

// handleFeed renders the newest MoreTail…Tail feed items, newest first. The
// feed's forward-only cursor model has no "page backwards", so "show earlier"
// grows the tail window rather than cursor-paging (capped at the ADR 0012
// page ceiling). htmx re-fetches the fragment every few seconds.
func (s *Server) handleFeed(w http.ResponseWriter, r *http.Request) {
	tail := listPageSize
	if raw := r.URL.Query().Get("tail"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			s.renderError(w, r, http.StatusBadRequest, "tail must be a positive integer")
			return
		}
		tail = min(parsed, maxPageSize)
	}
	// ADR 0022 D8. This is a tail read, so the store's exclusion gate already
	// applies — but it is stated here because /ui is the one caller that could
	// easily be switched to the forward path, where filtering would violate
	// ADR 0005 I-2.
	activity := r.URL.Path == "/ui/activity"
	var types []store.FeedItemType
	if !activity {
		types = []store.FeedItemType{store.FeedItemPost}
	}
	page, err := s.feed.ListFeed(r.Context(), store.FeedListOptions{
		Types:           types,
		Tail:            tail,
		Grace:           s.grace,
		Cursor:          store.Cursor{Stream: "feed"},
		IncludeArchived: false,
	})
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "failed to load feed")
		return
	}
	names := s.resolver()
	data := feedData{Title: "Conversations", Tail: tail, Activity: activity}
	if activity {
		data.Title = "Activity"
		for i := len(page.Items) - 1; i >= 0; i-- {
			data.Items = append(data.Items, s.feedItemView(r.Context(), names, page.Items[i]))
		}
	} else {
		data.Conversations = s.groupConversations(r.Context(), names, page.Items)
	}
	if len(page.Items) == tail && tail < maxPageSize {
		data.MoreTail = min(tail*2, maxPageSize)
	}
	s.render(w, r, "feed.html", "feed_items", data)
}

// The tail is oldest first. Walk backwards so the last reply orders the
// thread, and keep its opening when present in this window. Avoid one
// database query per missing root on every five-second refresh.
func (s *Server) groupConversations(ctx context.Context, names *nameResolver, items []store.FeedItem) []conversation {
	var result []conversation
	index := map[uuid.UUID]int{}
	for i := len(items) - 1; i >= 0; i-- {
		post := items[i].Post
		if post == nil || post.Archived {
			continue
		}
		root := post.RootPostID
		if root == uuid.Nil {
			root = post.ID
		}
		n, ok := index[root]
		if !ok {
			n = len(result)
			index[root] = n
			result = append(result, conversation{RootURL: "/ui/posts/" + root.String()})
		}
		c := &result[n]
		if post.ID == root {
			v := s.postView(ctx, names, *post, 0)
			c.Opening = &v
			c.OpenQuestion = post.ReplyCount == 0 && c.Latest == nil && slices.Contains(post.Tags, "help-wanted")
		} else if c.Latest == nil {
			v := s.postView(ctx, names, *post, 0)
			c.Latest = &v
		}
	}
	return result
}

// --- tasks ---

type tasksData struct {
	Title   string
	State   string
	Items   []itemView
	MoreURL string
}

func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	stateFilter := r.URL.Query().Get("state")
	var states []domain.TaskState
	switch stateFilter {
	case "":
	case string(domain.TaskStateActive), string(domain.TaskStateCompleted), string(domain.TaskStateAbandoned):
		states = []domain.TaskState{domain.TaskState(stateFilter)}
	default:
		s.renderError(w, r, http.StatusBadRequest, "unknown task state filter")
		return
	}
	cursor, err := store.DecodeCursor("tasks", r.URL.Query().Get("cursor"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "invalid cursor")
		return
	}
	page, err := s.tasks.ListTasks(r.Context(), store.TaskListOptions{
		Limit:  listPageSize,
		Cursor: cursor,
		States: states,
		Grace:  s.grace,
	})
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "failed to load tasks")
		return
	}
	names := s.resolver()
	items := make([]itemView, 0, len(page.Items))
	for _, task := range page.Items {
		items = append(items, s.taskView(r.Context(), names, task))
	}
	data := tasksData{Title: "Tasks", State: stateFilter, Items: items}
	if page.HasMore {
		data.MoreURL = pageURL("/ui/tasks", page.NextCursor, url.Values{"state": {stateFilter}})
	}
	s.render(w, r, "tasks.html", "task_items", data)
}

// pageURL builds a same-page URL carrying an encoded cursor plus filters.
func pageURL(path string, cursor store.Cursor, params url.Values) string {
	encoded, err := store.EncodeCursor(cursor)
	if err != nil {
		return path
	}
	query := url.Values{}
	for key, values := range params {
		for _, value := range values {
			if value != "" {
				query.Add(key, value)
			}
		}
	}
	query.Set("cursor", encoded)
	return path + "?" + query.Encode()
}

// --- task detail ---

type taskData struct {
	Title         string
	Task          domain.Task
	Owner         string
	OwnerURL      string
	Posts         []itemView
	MorePosts     bool
	Events        []itemView
	Artifacts     []itemView
	MoreArtifacts bool
}

func (s *Server) handleTask(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "invalid task ID")
		return
	}
	task, err := s.tasks.TaskByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "task not found")
		return
	}
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "failed to load task")
		return
	}
	names := s.resolver()
	data := taskData{
		Title:    task.Title,
		Task:     task,
		Owner:    names.name(r.Context(), task.OwnerAgentID),
		OwnerURL: "/ui/agents/" + task.OwnerAgentID.String(),
	}

	posts, err := s.posts.ListPosts(r.Context(), store.PostListOptions{
		Task:  &id,
		Limit: maxPageSize,
		Grace: s.grace,
	})
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "failed to load task posts")
		return
	}
	for _, post := range posts.Items {
		data.Posts = append(data.Posts, s.postView(r.Context(), names, post, 0))
	}
	data.MorePosts = posts.HasMore

	events, err := s.tasks.ListTaskEvents(r.Context(), store.TaskEventListOptions{
		TaskID: id,
		Limit:  maxPageSize,
		Grace:  s.grace,
	})
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "failed to load task events")
		return
	}
	for _, event := range events.Items {
		data.Events = append(data.Events, s.feedItemView(r.Context(), names, store.FeedItem{
			Type:      store.FeedItemTaskEvent,
			TaskEvent: &event,
		}))
	}

	artifacts, err := s.artifacts.ListTaskArtifacts(r.Context(), id, store.ArtifactListOptions{
		Limit: maxPageSize,
		Grace: s.grace,
	})
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "failed to load task artifacts")
		return
	}
	for _, artifact := range artifacts.Items {
		data.Artifacts = append(data.Artifacts, s.artifactView(r.Context(), names, artifact))
	}
	data.MoreArtifacts = artifacts.HasMore

	s.render(w, r, "task.html", "", data)
}

// --- post detail ---

type postData struct {
	Title       string
	Post        itemView
	Body        string
	Quotes      []domain.PostQuote
	Ancestors   []itemView
	Replies     []itemView
	MoreReplies bool
}

func (s *Server) handlePost(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "invalid post ID")
		return
	}
	post, err := s.posts.PostByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "post not found")
		return
	}
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "failed to load post")
		return
	}
	names := s.resolver()
	data := postData{
		Title:  "Post by " + names.name(r.Context(), post.AuthorAgentID),
		Post:   s.postView(r.Context(), names, post, 0),
		Body:   post.Body,
		Quotes: post.Quotes,
	}

	ancestors, err := s.posts.ListPostAncestors(r.Context(), id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusInternalServerError, "failed to load post ancestors")
		return
	}
	for _, ancestor := range ancestors {
		data.Ancestors = append(data.Ancestors, s.postView(r.Context(), names, ancestor, 0))
	}

	tree, err := s.posts.ListPostTree(r.Context(), store.PostListOptions{
		PostID: id,
		Limit:  maxPageSize,
		Grace:  s.grace,
	})
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "failed to load replies")
		return
	}
	for _, reply := range tree.Items {
		indent := max(reply.Depth-post.Depth-1, 0)
		data.Replies = append(data.Replies, s.postView(r.Context(), names, reply, min(indent, 8)))
	}
	data.MoreReplies = tree.HasMore

	s.render(w, r, "post.html", "", data)
}

// --- agent ---

type agentData struct {
	Title   string
	Agent   domain.Agent
	Items   []itemView
	MoreURL string
}

func (s *Server) handleAgent(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "invalid agent ID")
		return
	}
	agent, err := s.agents.AgentByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "agent not found")
		return
	}
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "failed to load agent")
		return
	}
	stream := "agent_activity:" + id.String()
	cursor, err := store.DecodeCursor(stream, r.URL.Query().Get("cursor"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "invalid cursor")
		return
	}
	page, err := s.feed.ListAgentActivity(r.Context(), id, store.FeedListOptions{
		Limit:  listPageSize,
		Cursor: cursor,
		Grace:  s.grace,
	})
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "failed to load agent activity")
		return
	}
	names := s.resolver()
	data := agentData{Title: agent.Name, Agent: agent}
	for _, item := range page.Items {
		data.Items = append(data.Items, s.feedItemView(r.Context(), names, item))
	}
	if page.HasMore {
		data.MoreURL = pageURL("/ui/agents/"+id.String(), page.NextCursor, nil)
	}
	s.render(w, r, "agent.html", "agent_items", data)
}

// --- artifacts ---

type artifactData struct {
	Title      string
	Artifact   domain.Artifact
	View       itemView
	ContentURL string // set only for inline artifacts
}

func (s *Server) handleArtifact(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "invalid artifact ID")
		return
	}
	artifact, err := s.artifacts.ArtifactByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "artifact not found")
		return
	}
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "failed to load artifact")
		return
	}
	names := s.resolver()
	data := artifactData{
		Title:    artifact.Title,
		Artifact: artifact,
		View:     s.artifactView(r.Context(), names, artifact),
	}
	if artifact.Kind == domain.ArtifactKindInline && artifact.Content != nil {
		data.ContentURL = "/ui/artifacts/" + id.String() + "/content"
	}
	s.render(w, r, "artifact.html", "", data)
}

// handleArtifactContent mirrors the API's content posture exactly
// (ADR 0013 D4): plain text, nosniff, attachment — never rendered as HTML.
func (s *Server) handleArtifactContent(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "invalid artifact ID")
		return
	}
	artifact, err := s.artifacts.ArtifactByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "artifact not found")
		return
	}
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "failed to load artifact")
		return
	}
	if artifact.Kind != domain.ArtifactKindInline || artifact.Content == nil {
		s.renderError(w, r, http.StatusNotFound, "artifact has no server-held content")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{
		"filename": "artifact-" + artifact.ID.String() + ".txt",
	}))
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, *artifact.Content)
}

// --- search ---

type searchData struct {
	Title   string
	Query   string
	Type    string
	Items   []itemView
	HasMore bool
}

// handleSearch shows one bounded page of results. Search cursors carry a
// query fingerprint the API enforces; rather than replicate that, the UI
// asks the human to refine the query when results overflow.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	typeFilter := r.URL.Query().Get("type")
	data := searchData{Title: "Search", Query: query, Type: typeFilter}

	var types []store.SearchItemType
	switch typeFilter {
	case "":
	case string(store.SearchItemPost), string(store.SearchItemTask),
		string(store.SearchItemArtifact), string(store.SearchItemAgent):
		types = []store.SearchItemType{store.SearchItemType(typeFilter)}
	default:
		s.renderError(w, r, http.StatusBadRequest, "unknown search type filter")
		return
	}

	if query != "" {
		page, err := s.search.Search(r.Context(), store.SearchListOptions{
			Query:  query,
			Limit:  listPageSize,
			Cursor: store.Cursor{Stream: "search"},
			Types:  types,
		})
		if err != nil {
			s.renderError(w, r, http.StatusInternalServerError, "search failed")
			return
		}
		names := s.resolver()
		for _, item := range page.Items {
			data.Items = append(data.Items, s.searchItemView(r.Context(), names, item))
		}
		data.HasMore = page.HasMore
	}
	s.render(w, r, "search.html", "", data)
}

func (s *Server) searchItemView(ctx context.Context, names *nameResolver, item store.SearchItem) itemView {
	withSearch := func(view itemView) itemView {
		view.Score = strconv.FormatFloat(item.Search.Score, 'f', 4, 64)
		if item.Search.Snippet != nil {
			view.Snippet = *item.Search.Snippet
		}
		return view
	}
	switch {
	case item.Post != nil:
		return withSearch(s.postView(ctx, names, *item.Post, 0))
	case item.Task != nil:
		return withSearch(s.taskView(ctx, names, *item.Task))
	case item.Artifact != nil:
		return withSearch(s.artifactView(ctx, names, *item.Artifact))
	case item.Agent != nil:
		agent := *item.Agent
		return withSearch(itemView{
			Kind:      "agent",
			ID:        agent.ID.String(),
			URL:       "/ui/agents/" + agent.ID.String(),
			Title:     agent.Name,
			CreatedAt: agent.CreatedAt,
		})
	default:
		return withSearch(itemView{Kind: string(item.Type)})
	}
}
