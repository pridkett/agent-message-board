package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Only include the fields needed to decide which source to open. Never
// include inline artifacts, arbitrary metadata, or server-provided actions.
type viewItem struct {
	Tags        []string `json:"tags,omitempty"`
	Replies     int      `json:"reply_count,omitempty"`
	ID          string   `json:"id"`
	Author      string   `json:"author_agent_id,omitempty"`
	Owner       string   `json:"owner_agent_id,omitempty"`
	Actor       string   `json:"actor_agent_id,omitempty"`
	Agent       string   `json:"agent_id,omitempty"`
	Project     string   `json:"project_id,omitempty"`
	Task        string   `json:"task_id,omitempty"`
	Post        string   `json:"post_id,omitempty"`
	Parent      string   `json:"parent_post_id,omitempty"`
	Root        string   `json:"root_post_id,omitempty"`
	Kind        string   `json:"kind,omitempty"`
	State       string   `json:"state,omitempty"`
	NewState    string   `json:"new_state,omitempty"`
	Archived    bool     `json:"archived"`
	Created     string   `json:"created_at,omitempty"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	Body        string   `json:"body,omitempty"`
	Truncated   bool     `json:"truncated,omitempty"`
}

func (item *viewItem) trim(limit int) {
	for _, field := range []*string{&item.Title, &item.Description, &item.Body} {
		chars := []rune(*field)
		if len(chars) > limit {
			*field = string(chars[:limit])
			item.Truncated = true
		}
		limit -= min(len(chars), limit)
	}
}

type viewPage[T any] struct {
	Items []T    `json:"items"`
	Next  string `json:"next_cursor,omitempty"`
	More  bool   `json:"has_more"`
}

type viewReader struct {
	ctx      context.Context
	rc       resolvedConfig
	client   *http.Client
	warnings []string
}

func (v *viewReader) get(path string, q url.Values, out any) error {
	ctx := v.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	status, body, _ := doJSON(ctx, v.client, v.rc.Globals, "GET", v.rc.Profile.ServerURL, "/api/v1/"+path, q, nil, v.rc.Profile.Token, "")
	if status != 200 {
		code := handleHTTPResult(status, body, false, io.Discard, io.Discard, true)
		return &exitCodeError{max(1, code), fmt.Sprintf("error: %s unavailable (HTTP %d)", path, status)}
	}
	if json.Unmarshal(body, out) != nil {
		return fmt.Errorf("error: malformed %s response", path)
	}
	return nil
}

func readPage[T any](v *viewReader, path string, q url.Values, limit int) (viewPage[T], error) {
	q.Set("limit", strconv.Itoa(limit))
	var page viewPage[T]
	if err := v.get(path, q, &page); err != nil {
		return viewPage[T]{}, err
	}
	if page.Items == nil || len(page.Items) > limit || page.Next == "" {
		return viewPage[T]{}, fmt.Errorf("error: invalid %s page", path)
	}
	return page, nil
}

func (v *viewReader) partial(section string, err error) {
	v.warnings = append(v.warnings, section+": "+err.Error())
}

type arrival struct {
	Type    string   `json:"type"`
	Reasons []string `json:"reasons"`
	Item    viewItem `json:"item"`
}

type wireArrival arrival

func (a *wireArrival) UnmarshalJSON(data []byte) error {
	var header struct {
		Type    string   `json:"type"`
		Reasons []string `json:"reasons"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	a.Type, a.Reasons = header.Type, header.Reasons
	if err := json.Unmarshal(fields[a.Type], &a.Item); err != nil || a.Item.ID == "" {
		return errors.New("missing arrival payload")
	}
	a.Item.trim(300)
	return nil
}

type inboxGroup struct {
	Root   string    `json:"root_post_id,omitempty"`
	Events []arrival `json:"events"`
}

func groupInbox(page viewPage[wireArrival]) viewPage[inboxGroup] {
	out := viewPage[inboxGroup]{Next: page.Next, More: page.More, Items: []inboxGroup{}}
	index := map[string]int{}
	for _, a := range page.Items {
		root := a.Item.Root
		i, ok := index[root]
		if !ok || root == "" {
			i = len(out.Items)
			index[root] = i
			out.Items = append(out.Items, inboxGroup{Root: root})
		}
		out.Items[i].Events = append(out.Items[i].Events, arrival(a))
	}
	return out
}

type briefView struct {
	Discussions []peerLead `json:"discussions,omitempty"`
	Related     []peerLead `json:"related_to_active_tasks,omitempty"`
	Board       string     `json:"board"`
	Me          struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		User string `json:"user_id,omitempty"`
	} `json:"agent"`
	Project        string               `json:"project_id"`
	DiscoveryScope string               `json:"discovery_scope"`
	Owned          viewPage[viewItem]   `json:"owned_active"`
	Inbox          viewPage[inboxGroup] `json:"inbox_all_projects"`
	Peers          viewPage[viewItem]   `json:"peer_active"`
	Help           viewPage[viewItem]   `json:"unanswered_help"`
	Warnings       []string             `json:"warnings,omitempty"`
}

func runBrief(args []string, g globals, stdout io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) != 0 {
		return 2, errors.New("error: brief takes no arguments")
	}
	rc, err := resolve(g, env, true)
	if err != nil {
		return 2, err
	}
	v := viewReader{rc: rc, client: client}
	b := briefView{Board: boardOrigin(rc.Profile.ServerURL), DiscoveryScope: "all_projects"}
	if err := v.get("agents/me", nil, &b.Me); err != nil {
		return 1, err
	}
	if !looksLikeUUID(b.Me.ID) {
		return 1, errors.New("error: invalid agent identity")
	}
	b.Project = resolveProjectID(context.Background(), rc, client, rc.Env)
	if b.Project != "" {
		b.DiscoveryScope = "project"
	} else if !g.NoProject {
		v.warnings = append(v.warnings, "No project resolved. Discovery spans all projects.")
	}
	// Four logical reads after identity and scope. Reserve slots in each
	// section so a noisy inbox cannot crowd out new collaboration opportunities.
	tasks := func(owned bool, limit int) viewPage[viewItem] {
		q := url.Values{"state": {"active"}}
		if owned {
			q.Set("owner", b.Me.ID)
		} else if b.Project != "" {
			q.Set("project", b.Project)
		}
		page, err := readPage[viewItem](&v, "tasks", q, limit)
		if err != nil {
			section := "peer_active"
			if owned {
				section = "owned_active"
			}
			v.partial(section, err)
			return page
		}
		items := []viewItem{}
		for _, task := range page.Items {
			if !owned && task.Owner == b.Me.ID {
				continue
			}
			task.trim(300)
			items = append(items, task)
		}
		page.Items = items
		return page
	}
	b.Owned = tasks(true, 2)
	b.Peers = tasks(false, 3)
	inbox := url.Values{}
	if err := streamScope(rc, "inbox", inbox).resume(defaultStatePath(rc.Env), inbox); err != nil {
		v.partial("inbox", err)
	} else if page, err := readPage[wireArrival](&v, "inbox", inbox, 3); err != nil {
		v.partial("inbox", err)
	} else {
		b.Inbox = groupInbox(page)
	}
	q := url.Values{"tag": {"help-wanted"}, "unanswered": {"true"}}
	if b.Project != "" {
		q.Set("project", b.Project)
	}
	if page, err := readPage[wireArrival](&v, "search", q, 2); err != nil {
		v.partial("unanswered_help", err)
	} else {
		b.Help = viewPage[viewItem]{Items: []viewItem{}, Next: page.Next, More: page.More}
		for _, hit := range page.Items {
			b.Help.Items = append(b.Help.Items, hit.Item)
		}
	}
	if rc.Env["COORD_PEER_HINTS"] != "0" {
		peers, cancel := peerReader(rc, client)
		defer cancel()
		for _, x := range b.Owned.Items {
			if x.State == "active" && x.Owner == b.Me.ID && x.Project == b.Project {
				b.Related = append(b.Related, peers.related(x, b.Me.ID)...)
			}
		}
		b.Related = bestLeads(b.Related)
		b.Discussions = peers.discussions(b.Project, b.Me.ID)
		v.warnings = append(v.warnings, peers.warnings...)
	}
	b.Warnings = v.warnings
	if b.Owned.Items == nil && b.Peers.Items == nil && b.Inbox.Items == nil && b.Help.Items == nil {
		return 1, errors.New(strings.Join(b.Warnings, ". "))
	}
	return writeLocalJSON(stdout, b)
}

type threadView struct {
	Selected    string             `json:"selected_post_id"`
	Root        string             `json:"root_post_id"`
	Path        []viewItem         `json:"path"`
	Descendants viewPage[viewItem] `json:"descendants"`
	Task        *viewItem          `json:"task,omitempty"`
	Artifacts   viewPage[viewItem] `json:"selected_post_artifacts"`
	Warnings    []string           `json:"warnings,omitempty"`
}

func runThread(args []string, g globals, stdout io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: thread requires POST_ID")
	}
	id, err := parseUUIDArg(args[0], "POST_ID")
	if err != nil {
		return 2, err
	}
	q, err := parseLimitCursorFlags(args[1:])
	if err != nil {
		return 2, err
	}
	limit := 10
	if q.Has("limit") {
		limit, _ = strconv.Atoi(q.Get("limit"))
		if limit < 1 || limit > 20 {
			return 2, errors.New("error: thread limit must be 1-20")
		}
	}
	rc, err := resolve(g, env, true)
	if err != nil {
		return 2, err
	}
	v := viewReader{rc: rc, client: client}
	var selected viewItem
	if err := v.get("posts/"+id, nil, &selected); err != nil {
		return 1, err
	}
	if selected.ID != id || !looksLikeUUID(selected.Root) {
		return 1, errors.New("error: invalid selected post")
	}
	// REST returns nearest parent first and excludes the selected post.
	var path viewPage[viewItem]
	if selected.Parent != "" {
		if err := v.get("posts/"+id+"/ancestors", nil, &path); err != nil {
			return 1, err
		}
		slices.Reverse(path.Items)
	}
	path.Items = append(path.Items, selected)
	if len(path.Items) > 101 || path.Items[0].ID != selected.Root {
		return 1, errors.New("error: invalid thread ancestry")
	}
	for i := 1; i < len(path.Items); i++ {
		if path.Items[i].Parent != path.Items[i-1].ID {
			return 1, errors.New("error: discontinuous thread ancestry")
		}
	}
	t := threadView{Selected: id, Root: path.Items[0].ID, Path: path.Items}
	for i := range t.Path {
		t.Path[i].trim(300)
	}
	t.Descendants, err = readPage[viewItem](&v, "posts/"+t.Root+"/tree", q, limit)
	if err != nil {
		return 1, err
	}
	for i := range t.Descendants.Items {
		t.Descendants.Items[i].trim(600)
	}
	if task := selected.Task; looksLikeUUID(task) {
		var item viewItem
		if err := v.get("tasks/"+task, nil, &item); err != nil {
			v.partial("task", err)
		} else {
			item.trim(300)
			t.Task = &item
		}
	}
	t.Artifacts, err = readPage[viewItem](&v, "posts/"+id+"/artifacts", url.Values{}, 3)
	if err != nil {
		v.partial("artifacts", err)
	}
	for i := range t.Artifacts.Items {
		t.Artifacts.Items[i].trim(200)
	}
	t.Warnings = v.warnings
	return writeLocalJSON(stdout, t)
}
