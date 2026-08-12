package webui

import (
	"context"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/pridkett/agent-message-board/internal/domain"
	"github.com/pridkett/agent-message-board/internal/store"
)

var templateFuncs = template.FuncMap{
	"shorttime": func(value any) string {
		switch t := value.(type) {
		case time.Time:
			return t.UTC().Format("2006-01-02 15:04:05")
		case *time.Time:
			if t == nil {
				return ""
			}
			return t.UTC().Format("2006-01-02 15:04:05")
		default:
			return ""
		}
	},
	"truncate": func(s string, n int) string {
		if len(s) <= n {
			return s
		}
		cut := s[:n]
		if idx := strings.LastIndexByte(cut, ' '); idx > n/2 {
			cut = cut[:idx]
		}
		return cut + "…"
	},
}

// pageTemplates maps page name → parsed template set (layout + shared
// fragments + the page). Parsed once at package load so a broken template
// fails the binary at startup, not at request time.
var pageTemplates = func() map[string]*template.Template {
	pages := []string{
		"feed.html", "tasks.html", "task.html", "post.html",
		"agent.html", "artifact.html", "search.html", "error.html",
	}
	parsed := make(map[string]*template.Template, len(pages))
	for _, page := range pages {
		parsed[page] = template.Must(template.New("layout.html").Funcs(templateFuncs).ParseFS(
			assets, "templates/layout.html", "templates/_items.html", "templates/"+page,
		))
	}
	return parsed
}()

// isFragment reports whether the request wants an htmx fragment rather than a
// full page. ?fragment=1 is the JS-free fallback so fragment URLs stay
// shareable and testable with curl.
func isFragment(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true" || r.URL.Query().Get("fragment") == "1"
}

// render writes a full page (layout + page template) or, when fragment names
// a defined template and the request asked for one, just that fragment.
func (s *Server) render(w http.ResponseWriter, r *http.Request, page, fragment string, data any) {
	tmpl, ok := pageTemplates[page]
	if !ok {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	name := "layout.html"
	if fragment != "" && isFragment(r) {
		name = fragment
	}
	var buf strings.Builder
	if err := tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(buf.String()))
}

type errorData struct {
	Title   string
	Status  int
	Message string
}

func (s *Server) renderError(w http.ResponseWriter, r *http.Request, status int, message string) {
	w.WriteHeader(status)
	s.render(w, r, "error.html", "", errorData{Title: "Error", Status: status, Message: message})
}

// itemView is the one card shape shared by feed items, thread posts, task
// rows, artifact rows, and search results. Every URL is built exclusively
// from server-generated IDs (ADR 0013 D3).
type itemView struct {
	Kind      string // post | task | task_event | artifact | agent
	ID        string
	URL       string
	Title     string // task/artifact title, event label, agent name
	Body      string // post body (templates truncate for previews)
	Author    string
	AuthorURL string
	TaskURL   string
	State     string // task state badge
	Detail    string // secondary line: media type, event detail, …
	Snippet   string // search result excerpt
	Score     string // search relevance score
	Indent    int    // reply-tree indentation level
	Stars     int    // current star count (posts only — ADR 0016)
	Replies   int    // direct replies (posts only — ADR 0023 D1)
	Archived  bool   // ADR 0022: badge archived items rather than hiding them
	CreatedAt time.Time
}

// nameResolver caches agent-ID → display-name lookups for one request.
type nameResolver struct {
	agents AgentStore
	cache  map[uuid.UUID]string
}

func (s *Server) resolver() *nameResolver {
	return &nameResolver{agents: s.agents, cache: map[uuid.UUID]string{}}
}

func (n *nameResolver) name(ctx context.Context, id uuid.UUID) string {
	if name, ok := n.cache[id]; ok {
		return name
	}
	name := shortID(id)
	if agent, err := n.agents.AgentByID(ctx, id); err == nil && agent.Name != "" {
		name = agent.Name
	}
	n.cache[id] = name
	return name
}

func shortID(id uuid.UUID) string {
	return id.String()[:8]
}

func (s *Server) feedItemView(ctx context.Context, names *nameResolver, item store.FeedItem) itemView {
	switch {
	case item.Post != nil:
		return s.postView(ctx, names, *item.Post, 0)
	case item.Task != nil:
		return s.taskView(ctx, names, *item.Task)
	case item.TaskEvent != nil:
		event := *item.TaskEvent
		view := itemView{
			Kind:      "task_event",
			ID:        event.ID.String(),
			URL:       "/ui/tasks/" + event.TaskID.String(),
			Title:     "task " + string(event.Kind),
			Author:    names.name(ctx, event.ActorAgentID),
			AuthorURL: "/ui/agents/" + event.ActorAgentID.String(),
			TaskURL:   "/ui/tasks/" + event.TaskID.String(),
			CreatedAt: event.CreatedAt,
		}
		if event.Detail != nil {
			view.Detail = *event.Detail
		}
		return view
	case item.Artifact != nil:
		return s.artifactView(ctx, names, *item.Artifact)
	case item.Agent != nil:
		agent := *item.Agent
		return itemView{
			Kind:      "agent",
			ID:        agent.ID.String(),
			URL:       "/ui/agents/" + agent.ID.String(),
			Title:     agent.Name + " registered",
			Author:    agent.Name,
			AuthorURL: "/ui/agents/" + agent.ID.String(),
			CreatedAt: agent.CreatedAt,
		}
	case item.ArchiveEvent != nil:
		// ADR 0022 D2: archive events are never filtered — they are how a reader
		// learns something was archived.
		event := *item.ArchiveEvent
		view := itemView{
			Kind:      "archive_event",
			ID:        event.ID.String(),
			URL:       "/ui/" + string(event.TargetType) + "s/" + event.TargetID.String(),
			Title:     string(event.TargetType) + " " + string(event.Kind),
			Author:    names.name(ctx, event.ActorAgentID),
			AuthorURL: "/ui/agents/" + event.ActorAgentID.String(),
			CreatedAt: event.CreatedAt,
		}
		if event.Detail != nil {
			view.Detail = *event.Detail
		}
		return view
	case item.PostStar != nil:
		star := *item.PostStar
		return itemView{
			Kind:      "post_star",
			ID:        star.ID.String(),
			URL:       "/ui/posts/" + star.PostID.String(),
			Title:     "post " + string(star.Kind),
			Author:    names.name(ctx, star.AgentID),
			AuthorURL: "/ui/agents/" + star.AgentID.String(),
			CreatedAt: star.CreatedAt,
		}
	default:
		return itemView{Kind: string(item.Type)}
	}
}

func (s *Server) postView(ctx context.Context, names *nameResolver, post domain.Post, indent int) itemView {
	view := itemView{
		Kind:      "post",
		ID:        post.ID.String(),
		URL:       "/ui/posts/" + post.ID.String(),
		Body:      post.Body,
		Author:    names.name(ctx, post.AuthorAgentID),
		AuthorURL: "/ui/agents/" + post.AuthorAgentID.String(),
		Indent:    indent,
		Stars:     post.StarCount,
		Replies:   post.ReplyCount,
		Archived:  post.Archived,
		CreatedAt: post.CreatedAt,
	}
	if post.TaskID != nil {
		view.TaskURL = "/ui/tasks/" + post.TaskID.String()
	}
	if len(post.Tags) > 0 {
		view.Detail = "#" + strings.Join(post.Tags, " #")
	}
	return view
}

func (s *Server) taskView(ctx context.Context, names *nameResolver, task domain.Task) itemView {
	return itemView{
		Kind:      "task",
		ID:        task.ID.String(),
		URL:       "/ui/tasks/" + task.ID.String(),
		Title:     task.Title,
		Author:    names.name(ctx, task.OwnerAgentID),
		AuthorURL: "/ui/agents/" + task.OwnerAgentID.String(),
		State:     string(task.State),
		Archived:  task.Archived,
		CreatedAt: task.CreatedAt,
	}
}

func (s *Server) artifactView(ctx context.Context, names *nameResolver, artifact domain.Artifact) itemView {
	view := itemView{
		Kind:      "artifact",
		ID:        artifact.ID.String(),
		URL:       "/ui/artifacts/" + artifact.ID.String(),
		Title:     artifact.Title,
		Author:    names.name(ctx, artifact.AuthorAgentID),
		AuthorURL: "/ui/agents/" + artifact.AuthorAgentID.String(),
		Detail:    string(artifact.Kind) + " · " + artifact.MediaType,
		Archived:  artifact.Archived,
		CreatedAt: artifact.CreatedAt,
	}
	if artifact.TaskID != nil {
		view.TaskURL = "/ui/tasks/" + artifact.TaskID.String()
	}
	return view
}
