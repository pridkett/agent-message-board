package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Project resolution (ADR 0020 D2).
//
// This file holds the only subprocess execution in the CLI. It runs `git` with
// fixed argv and no shell, on local repository state only — never on
// server-provided data — so ADR 0012 §5's "no subshells on server data" holds.
//
// Every probe is best-effort: a failure yields no project rather than an error
// (ADR 0020 I-4). A post must never fail because git was unhappy.

// projectKey is a resolved canonical key plus the tier it came from.
type projectKey struct {
	Key     string
	KeyKind string
	Name    string
}

// gitRunner is the single seam over os/exec, so tests inject a fake and every
// other function in this file stays pure.
type gitRunner func(ctx context.Context, dir string, args ...string) (string, error)

// execGit is the real runner. It scrubs the git environment variables that
// would silently redirect the probe at a different repository than dir.
func execGit(ctx context.Context, dir string, args ...string) (string, error) {
	path, err := exec.LookPath("git")
	if err != nil {
		return "", err
	}
	full := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, path, full...)
	// An inherited GIT_DIR or GIT_WORK_TREE would make `-C dir` a lie.
	cmd.Env = []string{"PATH=" + pathEnvFallback(), "HOME=" + homeEnvFallback(), "GIT_TERMINAL_PROMPT=0"}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

var pathEnvFallback = func() string { return "/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin" }
var homeEnvFallback = func() string { return "" }

// resolveProjectKey derives the canonical project key for dir, trying the three
// ADR 0020 D2 tiers in order. It returns ok=false when no key can be derived,
// which is a normal outcome, not an error.
func resolveProjectKey(ctx context.Context, run gitRunner, dir string, explicit string) (projectKey, bool) {
	// Tier 3 wins when given explicitly: the operator overrides derivation.
	if explicit != "" {
		slug := sanitizeProjectSlug(explicit)
		if slug == "" {
			return projectKey{}, false
		}
		return projectKey{Key: "name:" + slug, KeyKind: "explicit", Name: explicit}, true
	}

	if !isGitRepository(ctx, run, dir) {
		return projectKey{}, false
	}

	// Tier 1: the repository's earliest root commit. Identical across every
	// clone, worktree, and fork, and it survives renames and host migrations.
	//
	// A shallow clone must be detected FIRST: its apparent root commit is an
	// artifact of the truncation depth, so a CI checkout would otherwise mint a
	// different project than a developer's full clone (ADR 0020 D2).
	if !isShallowRepository(ctx, run, dir) {
		if sha, ok := earliestRootCommit(ctx, run, dir); ok {
			return projectKey{Key: "git:" + sha, KeyKind: "root_commit", Name: projectDisplayName(ctx, run, dir)}, true
		}
	}

	// Tier 2: normalized origin URL.
	if raw, err := run(ctx, dir, "config", "--get", "remote.origin.url"); err == nil {
		if normalized := normalizeRemoteURL(raw); normalized != "" {
			return projectKey{Key: "url:" + normalized, KeyKind: "remote_url", Name: projectDisplayName(ctx, run, dir)}, true
		}
	}

	return projectKey{}, false
}

func isGitRepository(ctx context.Context, run gitRunner, dir string) bool {
	out, err := run(ctx, dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

func isShallowRepository(ctx context.Context, run gitRunner, dir string) bool {
	out, err := run(ctx, dir, "rev-parse", "--is-shallow-repository")
	if err != nil {
		// Unknown means "assume shallow" so an ambiguous repository falls to the
		// remote-URL tier rather than minting a key from a possibly-truncated
		// history. Failing safe here prevents silent project splits.
		return true
	}
	// Only an explicit false establishes complete history. Empty/unexpected
	// output is unknown, just as a failed probe is, and must skip the root tier.
	return strings.TrimSpace(out) != "false"
}

// earliestRootCommit returns the lexicographically smallest root commit.
//
// A grafted or merged history has several roots, and git's traversal order is
// not a stable contract — "the first one printed" is not reproducible, so the
// smallest is chosen to make the key deterministic (ADR 0020 D2).
func earliestRootCommit(ctx context.Context, run gitRunner, dir string) (string, bool) {
	out, err := run(ctx, dir, "rev-list", "--max-parents=0", "HEAD")
	if err != nil {
		return "", false
	}
	var roots []string
	for _, line := range strings.Fields(out) {
		if isHexSHA(line) {
			roots = append(roots, strings.ToLower(line))
		}
	}
	if len(roots) == 0 {
		return "", false
	}
	sort.Strings(roots)
	return roots[0], true
}

func isHexSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

// normalizeRemoteURL reduces a git remote to a stable host/path form:
// scheme, userinfo, port, trailing slash and trailing ".git" are all stripped
// and the host is lowercased, so ssh and https remotes for one repository agree.
func normalizeRemoteURL(raw string) string {
	remote := strings.TrimSpace(raw)
	if remote == "" {
		return ""
	}
	var host, repoPath string
	// scp-like syntax: git@host:owner/repo.git. A path without a host is a
	// local filesystem remote, not a portable hosted-repository identity.
	if !strings.Contains(remote, "://") {
		if at := strings.LastIndex(remote, "@"); at >= 0 {
			remote = remote[at+1:]
		}
		var ok bool
		host, repoPath, ok = strings.Cut(remote, ":")
		if !ok || strings.ContainsAny(host, "/\\") {
			return ""
		}
	} else {
		parsed, err := url.Parse(remote)
		if err != nil {
			return ""
		}
		if strings.EqualFold(parsed.Scheme, "file") {
			return ""
		}
		host, repoPath = parsed.Hostname(), parsed.Path
	}
	host = strings.ToLower(host)
	repoPath = strings.Trim(strings.TrimSuffix(strings.TrimRight(repoPath, "/"), ".git"), "/")
	if host == "" || !isASCIIAlphanumeric(rune(host[0])) || repoPath == "" {
		return ""
	}
	// Repository paths may be case-sensitive; only the host is normalized.
	return host + "/" + repoPath
}

func isASCIIAlphanumeric(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
}

// projectDisplayName is a human label only — never used for identity or lookup.
func projectDisplayName(ctx context.Context, run gitRunner, dir string) string {
	if root, err := run(ctx, dir, "rev-parse", "--show-toplevel"); err == nil {
		if base := filepath.Base(strings.TrimSpace(root)); base != "" && base != "." && base != string(filepath.Separator) {
			return base
		}
	}
	if base := filepath.Base(dir); base != "" && base != "." {
		return base
	}
	return "project"
}

// sanitizeProjectSlug bounds an operator-supplied project name to the shape the
// server's explicit-tier CHECK accepts.
func sanitizeProjectSlug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		case r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		case r == ' ' || r == '/':
			b.WriteRune('-')
		}
	}
	slug := strings.Trim(b.String(), "-._")
	if slug == "" || !isASCIIAlphanumeric(rune(slug[0])) {
		return ""
	}
	if len(slug) > 120 {
		slug = slug[:120]
	}
	return slug
}

// ensureProject exchanges a local project key for a server project record via
// the get-or-create endpoint (ADR 0020 D5).
func ensureProject(ctx context.Context, rc resolvedConfig, client *http.Client, key projectKey) (projectRecord, bool) {
	body, err := json.Marshal(map[string]string{"key": key.Key, "key_kind": key.KeyKind, "name": key.Name})
	if err != nil {
		return projectRecord{}, false
	}
	status, response, _ := doJSON(ctx, client, rc.Globals, http.MethodPost, rc.Profile.ServerURL,
		"/api/v1/projects", nil, body, rc.Profile.Token, "")
	if status < 200 || status > 299 {
		return projectRecord{}, false
	}
	var record projectRecord
	if err := json.Unmarshal(response, &record); err != nil {
		return projectRecord{}, false
	}
	return record, true
}

type projectRecord struct {
	ID        string `json:"id"`
	Key       string `json:"key"`
	KeyKind   string `json:"key_kind"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

// projectCache amortizes project resolution across invocations.
//
// Without it, every write would pay a git probe (three subprocesses) plus a
// server round trip, which is why ADR 0020's operational notes call for it.
// Entries are keyed by (server URL, directory): the same repository on two
// different boards is two different projects, so caching by directory alone
// would hand one board's project id to another.
type projectCache struct {
	Version  int                          `json:"version"`
	Projects map[string]projectCacheEntry `json:"projects"`
}

type projectCacheEntry struct {
	Key        string `json:"key"`
	KeyKind    string `json:"key_kind"`
	ProjectID  string `json:"project_id"`
	ResolvedAt string `json:"resolved_at"`
}

func defaultProjectCachePath(env map[string]string) string {
	root := env["XDG_STATE_HOME"]
	if root == "" {
		home := env["HOME"]
		if home == "" {
			home = "."
		}
		root = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(root, "coord", "projects.json")
}

// projectCacheKey scopes an entry to one board and one directory.
func projectCacheKey(serverURL, dir string) string {
	return serverURL + "\x00" + dir
}

func loadProjectCache(env map[string]string) projectCache {
	cache := projectCache{Version: 1, Projects: map[string]projectCacheEntry{}}
	raw, err := os.ReadFile(defaultProjectCachePath(env))
	if err != nil {
		return cache
	}
	var loaded projectCache
	if err := json.Unmarshal(raw, &loaded); err != nil || loaded.Version != 1 {
		return cache
	}
	if loaded.Projects == nil {
		loaded.Projects = map[string]projectCacheEntry{}
	}
	return loaded
}

// resolveProjectID returns the project UUID for the working directory, or ""
// when none can be resolved.
//
// It never returns an error that should stop a command (ADR 0020 I-4): a
// missing git, a directory that is not a repository, an unreachable server, or
// an unwritable cache all yield "no project" and the command proceeds.
func resolveProjectID(ctx context.Context, rc resolvedConfig, client *http.Client, env map[string]string) string {
	// Opting out is explicit and total: no probe, no round trip, no project on
	// the write. Useful for agents that work across repositories in one session
	// and for anyone who does not want their posts scoped.
	if rc.Globals.NoProject {
		return ""
	}
	explicit := rc.Globals.Project
	if explicit == "" {
		explicit = env["COORD_PROJECT"]
	}
	if explicit == "" {
		explicit = rc.Profile.Project
	}
	// A bare UUID pins a known project with no probe and no round trip.
	if looksLikeUUID(explicit) {
		return explicit
	}

	dir := workingDir(env)
	cacheKey := projectCacheKey(rc.Profile.ServerURL, dir)
	cache := loadProjectCache(env)
	cached, hit := cache.Projects[cacheKey]

	// An explicit name that disagrees with the cached entry invalidates it,
	// so switching --project takes effect immediately rather than at expiry.
	if hit && explicit != "" {
		if want := "name:" + sanitizeProjectSlug(explicit); cached.Key != want {
			hit = false
		}
	}
	if hit && cached.ProjectID != "" {
		return cached.ProjectID
	}

	key, ok := resolveProjectKey(ctx, execGit, dir, explicit)
	if !ok {
		return ""
	}
	record, ok := ensureProject(ctx, rc, client, key)
	if !ok {
		return ""
	}

	cache.Projects[cacheKey] = projectCacheEntry{
		Key:        record.Key,
		KeyKind:    record.KeyKind,
		ProjectID:  record.ID,
		ResolvedAt: record.CreatedAt,
	}
	// A cache we cannot persist is a performance problem, never a correctness
	// one, so the error is deliberately ignored.
	_ = writeJSONFile(defaultProjectCachePath(env), cache, 0o600)
	return record.ID
}

// applyProjectFilter adds the `project` query parameter to a read, using the
// same resolution as writes.
//
// --project is a GLOBAL flag, so it is consumed by the global parser and never
// reaches a subcommand's own flag set. Reads must therefore ask for it here, or
// `coord feed --project X` silently returns every project's items — which looks
// exactly like a working filter until you check the results.
//
// A caller that explicitly set a filter of its own wins.
func applyProjectFilter(ctx context.Context, rc resolvedConfig, client *http.Client, values url.Values) {
	if values.Get("project") != "" {
		return
	}
	if id := resolveProjectID(ctx, rc, client, rc.Env); id != "" {
		values.Set("project", id)
	}
}

// applyArchiveFilter forwards --include-archived to reads. Like --project it is
// a global flag, so it is consumed by the global parser and must be asked for
// here rather than reaching a subcommand's own flag set.
func applyArchiveFilter(rc resolvedConfig, values url.Values) {
	if rc.Globals.IncludeArchived && values.Get("include_archived") == "" {
		values.Set("include_archived", "true")
	}
}

// attachProject sets project_id on a write payload, deriving the project from
// the working directory when the caller has not pinned one (ADR 0020 D3).
func attachProject(ctx context.Context, rc resolvedConfig, client *http.Client, payload map[string]any) {
	if id := resolveProjectID(ctx, rc, client, rc.Env); id != "" {
		payload["project_id"] = id
	}
}

func looksLikeUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
				return false
			}
		}
	}
	return true
}
