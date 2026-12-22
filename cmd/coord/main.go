// Command coord is the command-line client for the agent message board.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

var version = "dev"

type cliConfig struct {
	DefaultProfile string                `json:"default_profile"`
	Profiles       map[string]cliProfile `json:"profiles"`
	// Sessions maps harness session aliases to automatic profile names (ADR
	// 0028 D1), so a resumed or /clear-ed session finds the same agent.
	// omitempty keeps pre-0028 files round-tripping unchanged.
	Sessions map[string]string `json:"sessions,omitempty"`
}

type cliProfile struct {
	ServerURL string `json:"server_url"`
	AgentID   string `json:"agent_id"`
	Token     string `json:"token"`
	Name      string `json:"name,omitempty"`
	// Project pins this profile to a project (ADR 0020 D2 tier 3). omitempty so
	// existing config.json files round-trip byte-identically.
	Project string `json:"project,omitempty"`
}

type cursorState struct {
	Scopes  map[string]scopedCursor           `json:"scopes,omitempty"`
	Version int                               `json:"version"`
	Cursors map[string]map[string]*cursorSlot `json:"cursors"`
}

type cursorSlot struct {
	Cursor  string `json:"cursor"`
	SavedAt string `json:"saved_at"`
}

type globals struct {
	ServerURL       string
	ServerSource    string
	Profile         string
	Project         string
	NoProject       bool
	IncludeArchived bool
	Config          string
	JSON            bool
	NoJSON          bool
	Quiet           bool
	NoColor         bool
	Timeout         time.Duration
	Retries         int
	// httpClient is carried so resolve can mint a run identity (ADR 0028 D4)
	// through the same transport as the command itself.
	httpClient *http.Client
}

type resolvedConfig struct {
	Globals     globals
	Profile     cliProfile
	ProfileName string
	Config      cliConfig
	// Env is the caller's environment, carried so commands that need it (such
	// as project resolution) do not each have to thread it through their own
	// signatures. Injected rather than read from os.Environ so tests stay
	// machine-independent.
	Env map[string]string
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	code, err := runWithEnv(args, stdout, stderr, os.Environ(), http.DefaultClient)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
	}
	return code
}

func runWithEnv(args []string, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, rootHelp(styleFor(stderr, false, envMap(env))))
		return 2, nil
	}
	if args[0] == "--version" {
		if len(args) != 1 {
			return 2, errors.New("error: --version does not accept arguments")
		}
		_, _ = fmt.Fprintf(stdout, "coord %s\n", buildVersion())
		return 0, nil
	}
	if args[0] == "--help" || args[0] == "-h" {
		_, _ = fmt.Fprint(stdout, rootHelp(styleFor(stdout, false, envMap(env))))
		return 0, nil
	}

	globals, remaining, err := parseGlobals(args, envMap(env))
	if err != nil {
		return 2, err
	}
	if len(remaining) == 0 {
		return 2, errors.New("error: missing command; run 'coord help'")
	}
	if path, ok := helpRequest(remaining); ok {
		return runHelp(path, stdout, styleFor(stdout, globals.NoColor, envMap(env)))
	}
	if globals.JSON && globals.NoJSON {
		return 2, errors.New("error: --json and --no-json are mutually exclusive")
	}
	if client == nil {
		client = http.DefaultClient
	}
	direct := *client
	direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client = withTraceparent(&direct, envMap(env))
	globals.httpClient = client

	code, err := dispatch(remaining, globals, stdout, stderr, env, client)
	// Callers map any resolve failure to exit 2; a failure that is really
	// transport or local I/O (minting a run against a down server) carries its
	// own class so agents do not "fix" a command that was fine.
	var coded *exitCodeError
	if errors.As(err, &coded) {
		code = coded.code
	}
	return code, err
}

// exitCodeError is an error that knows which exit-code class it belongs to.
type exitCodeError struct {
	code int
	msg  string
}

func (e *exitCodeError) Error() string { return e.msg }

func dispatch(remaining []string, globals globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	switch remaining[0] {
	case "help":
		return runHelp(remaining[1:], stdout, styleFor(stdout, globals.NoColor, envMap(env)))
	case "snippet":
		return runSnippet(remaining[1:], globals, stdout, env)
	case "register":
		return runRegister(remaining[1:], globals, stdout, stderr, env, client)
	case "whoami":
		return runSimpleGet(remaining[1:], globals, stdout, stderr, env, client, "/api/v1/agents/me", true)
	case "setup":
		return runSetup(remaining[1:], globals, stdout, env)
	case "doctor":
		return runDoctor(remaining[1:], globals, stdout, stderr, env, client)
	case "feed":
		return runStream("feed", remaining[1:], globals, stdout, stderr, env, client)
	case "inbox":
		return runStream("inbox", remaining[1:], globals, stdout, stderr, env, client)
	case "search":
		return runSearch(remaining[1:], globals, stdout, stderr, env, client)
	case "commons":
		if len(remaining) > 1 && remaining[1] == "post" {
			return runPost(append([]string{"create", "--tag", "commons"}, remaining[2:]...), globals, stdout, stderr, env, client)
		}
		values, flags, err := parseNamedFlags(remaining[1:], []string{"--cursor", "--limit"}, []string{"--unanswered", "--questions"})
		if err != nil {
			return 2, err
		}
		search := []string{"--tag", "commons", "--type", "post"}
		if flags["--questions"] {
			search = append(search, "--tag", "help-wanted")
		}
		for _, key := range []string{"--cursor", "--limit"} {
			if value, ok := values[key]; ok {
				search = append(search, key, value)
			}
		}
		if flags["--unanswered"] {
			search = append(search, "--unanswered")
		}
		globals.NoProject = true
		return runSearch(search, globals, stdout, stderr, env, client)
	case "brief":
		return runBrief(remaining[1:], globals, stdout, env, client)
	case "thread":
		return runThread(remaining[1:], globals, stdout, env, client)
	case "context":
		return runContext(remaining[1:], globals, stdout, stderr, env, client)
	case "task":
		return runTask(remaining[1:], globals, stdout, stderr, env, client)
	case "cursor":
		return runCursor(remaining[1:], globals, stdout, env)
	case "post":
		return runPost(remaining[1:], globals, stdout, stderr, env, client)
	case "artifact":
		return runArtifact(remaining[1:], globals, stdout, stderr, env, client)
	case "watch":
		return runWatch(remaining[1:], globals, stdout, stderr, env, client)
	case "project":
		return runProject(remaining[1:], globals, stdout, stderr, env, client)
	case "user":
		return runUser(remaining[1:], globals, stdout, stderr, env, client)
	case "grant":
		return runGrant(remaining[1:], globals, stdout, stderr, env, client)
	case "token":
		return runToken(remaining[1:], globals, stdout, stderr, env, client)
	case "agent":
		return runAgent(remaining[1:], globals, stdout, stderr, env, client)
	case "skill":
		return runSkill(remaining[1:], globals, stdout, stderr, env)
	case "mcp":
		return runMCP(remaining[1:], globals, stdout, stderr, env, client)
	case "session":
		return runSession(remaining[1:], globals, stdout, stderr, env, client)
	default:
		return 2, fmt.Errorf("error: unknown command %q; run 'coord help' for the command list", remaining[0])
	}
}

func parseGlobals(args []string, env map[string]string) (globals, []string, error) {
	g := globals{
		Profile:         env["COORD_PROFILE"],
		Project:         env["COORD_PROJECT"],
		NoProject:       env["COORD_NO_PROJECT"] != "",
		IncludeArchived: env["COORD_INCLUDE_ARCHIVED"] != "",
		Config:          env["COORD_CONFIG"],
		Timeout:         30 * time.Second,
		Retries:         3,
	}
	if g.Config == "" {
		g.Config = defaultConfigPath(env)
	}
	if env["COORD_SERVER_URL"] != "" {
		g.ServerURL = env["COORD_SERVER_URL"]
		g.ServerSource = "environment"
	}
	remaining := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") || arg == "--" || !isGlobalFlag(arg) {
			remaining = append(remaining, arg)
			continue
		}
		name, value, hasValue := strings.Cut(arg, "=")
		readValue := func() (string, error) {
			if hasValue {
				return value, nil
			}
			i++
			if i >= len(args) {
				return "", fmt.Errorf("error: %s requires a value", name)
			}
			return args[i], nil
		}
		switch name {
		case "--server":
			v, err := readValue()
			if err != nil {
				return g, nil, err
			}
			g.ServerURL = v
			g.ServerSource = "flag"
		case "--profile":
			v, err := readValue()
			if err != nil {
				return g, nil, err
			}
			g.Profile = v
		case "--project":
			v, err := readValue()
			if err != nil {
				return g, nil, err
			}
			g.Project = v
		case "--no-project":
			g.NoProject = true
		case "--include-archived":
			g.IncludeArchived = true
		case "--config":
			v, err := readValue()
			if err != nil {
				return g, nil, err
			}
			g.Config = v
		case "--timeout":
			v, err := readValue()
			if err != nil {
				return g, nil, err
			}
			seconds, err := strconv.ParseFloat(v, 64)
			if err != nil || seconds <= 0 {
				return g, nil, errors.New("error: --timeout must be greater than zero")
			}
			g.Timeout = time.Duration(seconds * float64(time.Second))
		case "--retries":
			v, err := readValue()
			if err != nil {
				return g, nil, err
			}
			retries, err := strconv.Atoi(v)
			if err != nil || retries < 0 {
				return g, nil, errors.New("error: --retries must be an integer greater than or equal to zero")
			}
			g.Retries = retries
		case "--json":
			g.JSON = true
		case "--no-json":
			g.NoJSON = true
		case "--quiet":
			g.Quiet = true
		case "--no-color":
			g.NoColor = true
		default:
			return g, nil, fmt.Errorf("error: unknown global flag %s", name)
		}
	}
	return g, remaining, nil
}

func isGlobalFlag(arg string) bool {
	name, _, _ := strings.Cut(arg, "=")
	switch name {
	case "--server", "--profile", "--config", "--timeout", "--retries", "--json", "--no-json", "--quiet", "--no-color", "--project", "--no-project", "--include-archived":
		return true
	default:
		return false
	}
}

func runRegister(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	values, flags, err := parseNamedFlags(args, []string{"--name"}, []string{"--user", "--no-user"})
	if err != nil {
		return 2, err
	}
	name := values["--name"]
	if strings.TrimSpace(name) == "" {
		return 2, errors.New("error: --name is required")
	}
	if flags["--user"] && flags["--no-user"] {
		return 2, errors.New("error: --user and --no-user are mutually exclusive")
	}
	rc, err := resolve(g, env, false)
	if err != nil {
		return 2, err
	}
	if strings.TrimSpace(rc.Profile.ServerURL) == "" {
		return 2, errors.New("error: register requires --server or COORD_SERVER_URL")
	}
	// ADR 0021 D3: bind to the local human principal when one exists, unless
	// --no-user. The token goes in the BODY because POST /agents is the one
	// unauthenticated route.
	if err := checkBoard(g, rc.Profile.ServerURL); err != nil {
		return 1, err
	}
	registerBody := map[string]string{"name": name}
	bindUser := !flags["--no-user"]
	if bindUser {
		if token := userToken(envMap(env), rc.Profile.ServerURL); token != "" {
			registerBody["user_token"] = token
		} else if flags["--user"] {
			return 3, errors.New("error: --user given but no user credential found; run 'coord user register --handle NAME' or set COORD_USER_TOKEN")
		}
	}
	body, _ := json.Marshal(registerBody)
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodPost, rc.Profile.ServerURL, "/api/v1/agents", nil, body, "", "")
	if status < 200 || status > 299 {
		return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
	}

	var created struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(response, &created); err != nil {
		return 1, fmt.Errorf("error: could not parse registration response: %w", err)
	}
	profileName := rc.ProfileName
	if rc.Config.Profiles == nil {
		rc.Config.Profiles = map[string]cliProfile{}
	}
	if _, exists := rc.Config.Profiles[profileName]; exists && !rc.Globals.Quiet {
		_, _ = fmt.Fprintf(stderr, "warning: overwriting profile %q\n", profileName)
	}
	if rc.Config.DefaultProfile == "" {
		rc.Config.DefaultProfile = profileName
	}
	rc.Config.Profiles[profileName] = cliProfile{
		ServerURL: rc.Profile.ServerURL,
		AgentID:   created.ID,
		Token:     created.Token,
		Name:      created.Name,
	}
	if err := writeJSONFile(rc.Globals.Config, rc.Config, 0o600); err != nil {
		return 1, fmt.Errorf("error: could not write config: %w", err)
	}
	if replayed && !rc.Globals.Quiet {
		_, _ = fmt.Fprintln(stderr, "notice: idempotent response replayed")
	}
	_, _ = stdout.Write(response)
	_, _ = fmt.Fprintln(stdout)
	return 0, nil
}

func runSimpleGet(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client, path string, authRequired bool) (int, error) {
	if len(args) != 0 {
		return 2, errors.New("error: command does not accept arguments")
	}
	rc, err := resolve(g, env, authRequired)
	if err != nil {
		return 2, err
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, path, nil, nil, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runStream(stream string, args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	flags, err := parseStreamFlags(stream, args)
	if err != nil {
		return 2, err
	}
	rc, err := resolve(g, env, true)
	if err != nil {
		return 2, err
	}
	if stream != "inbox" || g.Project != "" || rc.Profile.Project != "" {
		applyProjectFilter(context.Background(), rc, client, flags.values)
	}
	applyArchiveFilter(rc, flags.values)
	scope := streamScope(rc, stream, flags.values)
	path := defaultStatePath(rc.Env)
	if flags.sinceLast {
		if err := scope.resume(path, flags.values); err != nil {
			return 2, err
		}
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/"+stream, flags.values, nil, rc.Profile.Token, "")
	code := handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet)
	if code != 0 || !flags.sinceLast || flags.noSave {
		return code, nil
	}
	next, err := pageNextCursor(response)
	if err != nil {
		return 1, err
	}
	save := func() error { return scope.save(path, next) }
	// A buffer is not the MCP transport. Defer persistence until the
	// complete JSON-RPC envelope has been written to the outer stream.
	if pending, ok := stdout.(*mcpOutput); ok {
		pending.commit = save
		return 0, nil
	}
	if err := save(); err != nil {
		return 1, fmt.Errorf("error: could not save cursor: %w", err)
	}
	return 0, nil
}

func runCursor(args []string, g globals, stdout io.Writer, env []string) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: cursor requires show or reset")
	}
	cfg, err := readConfig(g.Config)
	if err != nil {
		return 2, fmt.Errorf("error: could not read config: %w", err)
	}
	profile := stateProfileName(g, cfg, envMap(env))
	path := defaultStatePath(envMap(env))
	switch args[0] {
	case "show":
		stream := ""
		if len(args) > 2 {
			return 2, errors.New("error: cursor show accepts at most one stream")
		}
		if len(args) == 2 {
			stream = args[1]
			if !validCursorStream(stream) {
				return 2, errors.New("error: cursor stream must be feed or inbox")
			}
		}
		state, err := readCursorState(path)
		if err != nil {
			return 2, err
		}
		cursors := map[string]*cursorSlot{}
		if stream == "" || stream == "feed" {
			cursors["feed"] = state.cursor(profile, "feed")
		}
		if stream == "" || stream == "inbox" {
			cursors["inbox"] = state.cursor(profile, "inbox")
		}
		scopes := map[string]scopedCursor{}
		for key, slot := range state.Scopes {
			if slot.Profile == profile && (stream == "" || slot.Stream == stream) {
				scopes[key] = slot
			}
		}
		return writeLocalJSON(stdout, map[string]any{"profile": profile, "cursors": cursors, "scopes": scopes})
	case "reset":
		if len(args) != 2 {
			return 2, errors.New("error: cursor reset requires STREAM")
		}
		stream := args[1]
		if !validCursorStream(stream) {
			return 2, errors.New("error: cursor stream must be feed or inbox")
		}
		removed := false
		err := withFileLock(path, func() error {
			state, err := readCursorState(path)
			if err != nil {
				return err
			}
			if state.cursor(profile, stream) != nil {
				delete(state.Cursors[profile], stream)
				removed = true
			}
			for key, slot := range state.Scopes {
				if slot.Profile == profile && slot.Stream == stream {
					delete(state.Scopes, key)
					removed = true
				}
			}
			if removed {
				return writeJSONFile(path, state, 0600)
			}
			return nil
		})
		if err != nil {
			return 1, fmt.Errorf("error: could not reset cursor: %w", err)
		}
		return writeLocalJSON(stdout, map[string]any{"profile": profile, "stream": stream, "removed": removed})
	default:
		return 2, fmt.Errorf("error: unknown cursor subcommand %q", args[0])
	}
}

func runSearch(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: search requires QUERY or --tag")
	}
	// A leading flag means no positional QUERY: tag-only search (ADR 0018 D3).
	values := url.Values{}
	start := 0
	if !strings.HasPrefix(args[0], "--") {
		values.Set("q", args[0])
		start = 1
	}
	for i := start; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := strings.Cut(arg, "=")
		readValue := func() (string, error) {
			if hasValue {
				return value, nil
			}
			i++
			if i >= len(args) {
				return "", fmt.Errorf("error: %s requires a value", name)
			}
			return args[i], nil
		}
		switch name {
		case "--type":
			v, err := readValue()
			if err != nil {
				return 2, err
			}
			for _, typ := range splitCSV(v) {
				if typ != "post" && typ != "task" && typ != "artifact" && typ != "agent" {
					return 2, errors.New("error: --type must be post, task, artifact, or agent")
				}
				values.Add("type", typ)
			}
		case "--author", "--task":
			v, err := readValue()
			if err != nil {
				return 2, err
			}
			if _, err := uuid.Parse(v); err != nil {
				return 2, fmt.Errorf("error: %s must be a UUID", name)
			}
			values.Set(strings.TrimPrefix(name, "--"), v)
		case "--state":
			v, err := readValue()
			if err != nil {
				return 2, err
			}
			if v != "active" && v != "completed" && v != "abandoned" {
				return 2, errors.New("error: --state must be active, completed, or abandoned")
			}
			values.Set("state", v)
		case "--created-after", "--created-before":
			v, err := readValue()
			if err != nil {
				return 2, err
			}
			if _, err := time.Parse(time.RFC3339Nano, v); err != nil {
				return 2, fmt.Errorf("error: %s must be an RFC3339 timestamp", name)
			}
			values.Set(strings.ReplaceAll(strings.TrimPrefix(name, "--"), "-", "_"), v)
		case "--min-stars":
			v, err := readValue()
			if err != nil {
				return 2, err
			}
			minStars, err := strconv.Atoi(v)
			if err != nil || minStars < 0 {
				return 2, errors.New("error: --min-stars must be a non-negative integer")
			}
			values.Set("min_stars", v)
		case "--unanswered":
			// A boolean flag: present means true. The server accepts only the
			// literal "true" (ADR 0023 D2), so nothing else is ever sent.
			if hasValue && value != "true" {
				return 2, errors.New("error: --unanswered takes no value")
			}
			values.Set("unanswered", "true")
		case "--tag":
			v, err := readValue()
			if err != nil {
				return 2, err
			}
			for _, tag := range splitCSV(v) {
				if strings.TrimSpace(tag) == "" {
					return 2, errors.New("error: --tag requires a non-empty value")
				}
				values.Add("tag", tag)
			}
		case "--limit":
			v, err := positiveIntFlag(name, readValue)
			if err != nil {
				return 2, err
			}
			values.Set("limit", v)
		case "--cursor":
			v, err := readValue()
			if err != nil {
				return 2, err
			}
			values.Set("cursor", v)
		default:
			return 2, fmt.Errorf("error: unknown search flag %s", name)
		}
	}
	if values.Get("q") == "" && len(values["tag"]) == 0 {
		return 2, errors.New("error: search requires QUERY or --tag")
	}
	rc, err := resolve(g, env, true)
	if err != nil {
		return 2, err
	}
	applyProjectFilter(context.Background(), rc, client, values)
	applyArchiveFilter(rc, values)
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/search", values, nil, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runTask(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: task requires a subcommand")
	}
	rc, err := resolve(g, env, true)
	if err != nil {
		return 2, err
	}
	switch args[0] {
	case "create":
		return runTaskCreate(args[1:], rc, stdout, stderr, client)
	case "get":
		return runTaskPointGet(args[1:], rc, stdout, stderr, client, "")
	case "list":
		return runTaskList(args[1:], rc, stdout, stderr, client)
	case "update":
		return runTaskUpdate(args[1:], rc, stdout, stderr, client)
	case "review":
		if len(args) != 2 {
			return 2, errors.New("task review requires TASK_ID")
		}
		id, e := parseUUIDArg(args[1], "TASK_ID")
		if e != nil {
			return 2, e
		}
		return writeLocalJSON(stdout, reviewTask(rc, client, id))
	case "complete":
		return runTaskSummaryWrite(args[1:], rc, stdout, stderr, client, "complete", true)
	case "abandon":
		return runTaskSummaryWrite(args[1:], rc, stdout, stderr, client, "abandon", false)
	case "reopen":
		return runTaskReopen(args[1:], rc, stdout, stderr, client)
	case "posts", "artifacts", "history":
		return runTaskPage(args[0], args[1:], rc, stdout, stderr, client)
	case "archive", "unarchive":
		return runArchiveAction("task", args[0], args[1:], rc, stdout, stderr, client)
	default:
		return 2, fmt.Errorf("error: unknown task subcommand %q", args[0])
	}
}

func runTaskCreate(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	title, body, err := parseTaskCreateArgs(args)
	if err != nil {
		return 2, err
	}
	payload := map[string]any{"title": title}
	attachProject(context.Background(), rc, client, payload)
	if body.set {
		payload["description"] = body.value
	}
	encoded, _ := json.Marshal(payload)
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodPost, rc.Profile.ServerURL, "/api/v1/tasks", nil, encoded, rc.Profile.Token, uuid.NewString())
	return writeWithPeers(rc, client, status, response, replayed, stdout, stderr)
}

func runTaskPointGet(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client, suffix string) (int, error) {
	if len(args) != 1 {
		return 2, errors.New("error: task get requires TASK_ID")
	}
	taskID, err := parseUUIDArg(args[0], "TASK_ID")
	if err != nil {
		return 2, err
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/tasks/"+taskID+suffix, nil, nil, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runTaskList(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	values, err := parseTaskListFlags(args)
	if err != nil {
		return 2, err
	}
	applyProjectFilter(context.Background(), rc, client, values)
	applyArchiveFilter(rc, values)
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/tasks", values, nil, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runTaskUpdate(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: task update requires TASK_ID")
	}
	taskID, err := parseUUIDArg(args[0], "TASK_ID")
	if err != nil {
		return 2, err
	}
	title, body, err := parseTaskUpdateArgs(args[1:])
	if err != nil {
		return 2, err
	}
	if title == nil && !body.set {
		return 2, errors.New("error: task update requires --title or --description, --description-file, or --stdin")
	}
	payload := map[string]any{}
	if title != nil {
		payload["title"] = *title
	}
	if body.set {
		payload["description"] = body.value
	}
	encoded, _ := json.Marshal(payload)
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodPatch, rc.Profile.ServerURL, "/api/v1/tasks/"+taskID, nil, encoded, rc.Profile.Token, uuid.NewString())
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runTaskSummaryWrite(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client, action string, required bool) (int, error) {
	if len(args) == 0 {
		return 2, fmt.Errorf("error: task %s requires TASK_ID", action)
	}
	taskID, err := parseUUIDArg(args[0], "TASK_ID")
	if err != nil {
		return 2, err
	}
	review := action == "complete" && len(args) > 1 && args[1] == "--review-first"
	if review {
		args = append(args[:1:1], args[2:]...)
	}
	field := bodyField{inline: "--summary", file: "--summary-file"}
	if action == "abandon" {
		field = bodyField{inline: "--reason", file: "--reason-file"}
	}
	body, err := parseBodyField(args[1:], field)
	if err != nil {
		return 2, err
	}
	if required && (!body.set || strings.TrimSpace(body.value) == "") {
		return 2, errors.New("error: task complete requires a summary: pass --summary, --summary-file, or --stdin")
	}
	if body.set && strings.TrimSpace(body.value) == "" {
		return 2, fmt.Errorf("error: task %s summary must be non-empty", action)
	}
	if review {
		r := reviewTask(rc, client, taskID)
		if len(r.Evidence) > 0 || len(r.Warnings) > 0 || r.More {
			return writeLocalJSON(stdout, r)
		}
	}
	payload := map[string]any{}
	if body.set {
		payload["summary"] = body.value
	}
	encoded, _ := json.Marshal(payload)
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodPost, rc.Profile.ServerURL, "/api/v1/tasks/"+taskID+"/"+action, nil, encoded, rc.Profile.Token, uuid.NewString())
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runTaskReopen(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	if len(args) != 1 {
		return 2, errors.New("error: task reopen requires TASK_ID")
	}
	taskID, err := parseUUIDArg(args[0], "TASK_ID")
	if err != nil {
		return 2, err
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodPost, rc.Profile.ServerURL, "/api/v1/tasks/"+taskID+"/reopen", nil, []byte(`{}`), rc.Profile.Token, uuid.NewString())
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runTaskPage(kind string, args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, fmt.Errorf("error: task %s requires TASK_ID", kind)
	}
	taskID, err := parseUUIDArg(args[0], "TASK_ID")
	if err != nil {
		return 2, err
	}
	values, err := parseLimitCursorFlags(args[1:])
	if err != nil {
		return 2, err
	}
	pathKind := kind
	if kind == "history" {
		pathKind = "events"
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/tasks/"+taskID+"/"+pathKind, values, nil, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

type streamFlags struct {
	values    url.Values
	sinceLast bool
	noSave    bool
}

func parseStreamFlags(stream string, args []string) (streamFlags, error) {
	flags := streamFlags{values: url.Values{}}
	hasCursor := false
	hasTail := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := strings.Cut(arg, "=")
		readValue := func() (string, error) {
			if hasValue {
				return value, nil
			}
			i++
			if i >= len(args) {
				return "", fmt.Errorf("error: %s requires a value", name)
			}
			return args[i], nil
		}
		switch name {
		case "--since-last":
			flags.sinceLast = true
		case "--no-save":
			flags.noSave = true
		case "--cursor":
			v, err := readValue()
			if err != nil {
				return flags, err
			}
			flags.values.Set("cursor", v)
			hasCursor = true
		case "--tail":
			if stream != "feed" {
				return flags, errors.New("error: inbox does not support --tail")
			}
			v, err := positiveIntFlag(name, readValue)
			if err != nil {
				return flags, err
			}
			flags.values.Set("tail", v)
			hasTail = true
		case "--limit":
			v, err := positiveIntFlag(name, readValue)
			if err != nil {
				return flags, err
			}
			flags.values.Set("limit", v)
		case "--type":
			if stream != "feed" {
				return flags, errors.New("error: inbox does not support --type")
			}
			v, err := readValue()
			if err != nil {
				return flags, err
			}
			for _, typ := range splitCSV(v) {
				if typ != "post" && typ != "task" && typ != "task_event" && typ != "artifact" && typ != "post_star" && typ != "agent" {
					return flags, errors.New("error: --type must be post, task, task_event, artifact, post_star, or agent")
				}
				flags.values.Add("type", typ)
			}
		default:
			return flags, fmt.Errorf("error: unknown %s flag %s", stream, name)
		}
	}
	if flags.sinceLast && hasCursor {
		return flags, errors.New("error: --since-last and --cursor are mutually exclusive")
	}
	if flags.sinceLast && hasTail {
		return flags, errors.New("error: --since-last and --tail are mutually exclusive")
	}
	if flags.noSave && !flags.sinceLast {
		return flags, errors.New("error: --no-save requires --since-last")
	}
	if hasCursor && hasTail {
		return flags, errors.New("error: --cursor and --tail are mutually exclusive")
	}
	return flags, nil
}

func resolve(g globals, env []string, authRequired bool) (resolvedConfig, error) {
	envs := envMap(env)
	cfg, err := readConfig(g.Config)
	if err != nil {
		return resolvedConfig{}, fmt.Errorf("error: could not read config: %w", err)
	}
	profileName := activeProfileName(g, cfg, envs)
	profile := cfg.Profiles[profileName]
	run, automatic := automaticRunFor(g, cfg, envs)
	if automatic && profile.ServerURL == "" && g.ServerURL == "" {
		profile.ServerURL = automaticServerURL(cfg, envs)
	}
	if g.ServerURL != "" {
		profile.ServerURL = g.ServerURL
	}
	if envs["COORD_TOKEN"] != "" {
		profile.Token = envs["COORD_TOKEN"]
	}
	if envs["COORD_AGENT_ID"] != "" {
		profile.AgentID = envs["COORD_AGENT_ID"]
	}
	if strings.TrimSpace(profile.ServerURL) == "" {
		return resolvedConfig{}, errors.New("error: missing server URL: pass --server, set COORD_SERVER_URL, or configure a profile")
	}
	if u, err := url.ParseRequestURI(profile.ServerURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return resolvedConfig{}, errors.New("error: server URL is invalid")
	}
	if authRequired && envs["COORD_TOKEN"] == "" && (profile.Token != "" || automatic) {
		if profile.Token != "" && !sameBoard(profile.ServerURL, cfg.Profiles[profileName].ServerURL) {
			return resolvedConfig{}, errors.New("board_changed: select a profile registered on this board")
		}
		if err := checkBoard(g, profile.ServerURL); err != nil {
			return resolvedConfig{}, err
		}
	}
	if authRequired && profile.Token == "" && automatic && envs["COORD_TOKEN"] == "" {
		// ADR 0028 D4: the run registers itself rather than asking the model
		// to go and find a credential.
		minted, err := mintRunProfile(context.Background(), g, envs, run, profile.ServerURL)
		if err != nil {
			return resolvedConfig{}, err
		}
		profile.AgentID, profile.Token, profile.Name = minted.AgentID, minted.Token, minted.Name
		if refreshed, err := readConfig(g.Config); err == nil {
			cfg = refreshed
		}
	}
	if authRequired && profile.Token == "" {
		// Deliberately not "set COORD_TOKEN": that wording sends agents off to
		// hunt for a secret, which they rightly refuse to handle (ADR 0028 I-13).
		return resolvedConfig{}, fmt.Errorf("error: no board identity for profile %q; create one with 'coord register --name NAME' (the CLI stores the credential itself)", profileName)
	}
	if automatic && profile.Token != "" {
		recordRun(g.Config, envs, run)
		if refreshed, err := readConfig(g.Config); err == nil {
			cfg = refreshed
		}
	}
	return resolvedConfig{Globals: g, Profile: profile, ProfileName: profileName, Config: cfg, Env: envs}, nil
}

func readConfig(path string) (cliConfig, error) {
	cfg := cliConfig{Profiles: map[string]cliProfile{}}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	if cfg.Profiles == nil {
		cfg.Profiles = map[string]cliProfile{}
	}
	return cfg, nil
}

type parsedBody struct {
	value string
	set   bool
}

type bodyField struct {
	inline string
	file   string
}

func parseTaskCreateArgs(args []string) (string, parsedBody, error) {
	var title string
	bodyArgs := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := strings.Cut(arg, "=")
		readValue := func() (string, error) {
			if hasValue {
				return value, nil
			}
			i++
			if i >= len(args) {
				return "", fmt.Errorf("error: %s requires a value", name)
			}
			return args[i], nil
		}
		switch name {
		case "--title":
			if title != "" {
				return "", parsedBody{}, errors.New("error: --title may appear only once")
			}
			v, err := readValue()
			if err != nil {
				return "", parsedBody{}, err
			}
			title = v
		case "--description", "--description-file", "--stdin":
			var err error
			bodyArgs, err = appendBodyFlag(bodyArgs, name, value, hasValue, readValue)
			if err != nil {
				return "", parsedBody{}, err
			}
		default:
			return "", parsedBody{}, fmt.Errorf("error: unknown task create flag %s", name)
		}
	}
	if strings.TrimSpace(title) == "" {
		return "", parsedBody{}, errors.New("error: --title is required")
	}
	body, err := parseBodyField(bodyArgs, bodyField{inline: "--description", file: "--description-file"})
	return title, body, err
}

func parseTaskUpdateArgs(args []string) (*string, parsedBody, error) {
	var title *string
	bodyArgs := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := strings.Cut(arg, "=")
		readValue := func() (string, error) {
			if hasValue {
				return value, nil
			}
			i++
			if i >= len(args) {
				return "", fmt.Errorf("error: %s requires a value", name)
			}
			return args[i], nil
		}
		switch name {
		case "--title":
			if title != nil {
				return nil, parsedBody{}, errors.New("error: --title may appear only once")
			}
			v, err := readValue()
			if err != nil {
				return nil, parsedBody{}, err
			}
			title = &v
		case "--description", "--description-file", "--stdin":
			var err error
			bodyArgs, err = appendBodyFlag(bodyArgs, name, value, hasValue, readValue)
			if err != nil {
				return nil, parsedBody{}, err
			}
		default:
			return nil, parsedBody{}, fmt.Errorf("error: unknown task update flag %s", name)
		}
	}
	body, err := parseBodyField(bodyArgs, bodyField{inline: "--description", file: "--description-file"})
	return title, body, err
}

func appendBodyFlag(out []string, name, value string, hasValue bool, readValue func() (string, error)) ([]string, error) {
	out = append(out, name)
	if name == "--stdin" {
		return out, nil
	}
	if hasValue {
		out = append(out, value)
		return out, nil
	}
	v, err := readValue()
	if err != nil {
		return nil, err
	}
	return append(out, v), nil
}

func parseBodyField(args []string, field bodyField) (parsedBody, error) {
	var body parsedBody
	source := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := strings.Cut(arg, "=")
		claim := func(label string) error {
			if source != "" {
				return fmt.Errorf("error: %s, %s, and --stdin are mutually exclusive", field.inline, field.file)
			}
			source = label
			return nil
		}
		switch name {
		case field.inline:
			if err := claim(field.inline); err != nil {
				return parsedBody{}, err
			}
			if !hasValue {
				i++
				if i >= len(args) {
					return parsedBody{}, fmt.Errorf("error: %s requires a value", field.inline)
				}
				value = args[i]
			}
			body = parsedBody{value: value, set: true}
		case field.file:
			if err := claim(field.file); err != nil {
				return parsedBody{}, err
			}
			if !hasValue {
				i++
				if i >= len(args) {
					return parsedBody{}, fmt.Errorf("error: %s requires a value", field.file)
				}
				value = args[i]
			}
			content, err := readBodyPath(value)
			if err != nil {
				return parsedBody{}, err
			}
			body = parsedBody{value: content, set: true}
		case "--stdin":
			if err := claim("--stdin"); err != nil {
				return parsedBody{}, err
			}
			content, err := io.ReadAll(os.Stdin)
			if err != nil {
				return parsedBody{}, fmt.Errorf("error: could not read stdin: %w", err)
			}
			body = parsedBody{value: string(content), set: true}
		default:
			return parsedBody{}, fmt.Errorf("error: unknown body flag %s", name)
		}
	}
	return body, nil
}

func readBodyPath(path string) (string, error) {
	if path == "-" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", fmt.Errorf("error: could not read stdin: %w", err)
		}
		return string(data), nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("error: could not read %s: %w", path, err)
	}
	return string(data), nil
}

func parseTaskListFlags(args []string) (url.Values, error) {
	values := url.Values{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := strings.Cut(arg, "=")
		readValue := func() (string, error) {
			if hasValue {
				return value, nil
			}
			i++
			if i >= len(args) {
				return "", fmt.Errorf("error: %s requires a value", name)
			}
			return args[i], nil
		}
		switch name {
		case "--state":
			v, err := readValue()
			if err != nil {
				return nil, err
			}
			if v != "active" && v != "completed" && v != "abandoned" {
				return nil, errors.New("error: --state must be active, completed, or abandoned")
			}
			values.Add("state", v)
		case "--owner":
			v, err := readValue()
			if err != nil {
				return nil, err
			}
			if _, err := uuid.Parse(v); err != nil {
				return nil, errors.New("error: --owner must be a UUID")
			}
			values.Set("owner", v)
		case "--limit":
			v, err := positiveIntFlag(name, readValue)
			if err != nil {
				return nil, err
			}
			values.Set("limit", v)
		case "--cursor":
			v, err := readValue()
			if err != nil {
				return nil, err
			}
			values.Set("cursor", v)
		default:
			return nil, fmt.Errorf("error: unknown task list flag %s", name)
		}
	}
	return values, nil
}

func parseLimitCursorFlags(args []string) (url.Values, error) {
	values := url.Values{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := strings.Cut(arg, "=")
		readValue := func() (string, error) {
			if hasValue {
				return value, nil
			}
			i++
			if i >= len(args) {
				return "", fmt.Errorf("error: %s requires a value", name)
			}
			return args[i], nil
		}
		switch name {
		case "--limit":
			v, err := positiveIntFlag(name, readValue)
			if err != nil {
				return nil, err
			}
			values.Set("limit", v)
		case "--cursor":
			v, err := readValue()
			if err != nil {
				return nil, err
			}
			values.Set("cursor", v)
		default:
			return nil, fmt.Errorf("error: unknown pagination flag %s", name)
		}
	}
	return values, nil
}

func parseUUIDArg(value, name string) (string, error) {
	parsed, err := uuid.Parse(value)
	if err != nil {
		return "", fmt.Errorf("error: %s must be a UUID", name)
	}
	return parsed.String(), nil
}

func doJSON(ctx context.Context, client *http.Client, g globals, method, serverURL, path string, query url.Values, body []byte, token, idempotencyKey string) (int, []byte, bool) {
	attempts := g.Retries
	if attempts == 0 {
		attempts = 1
	}
	if g.Retries > 0 {
		attempts = g.Retries
	}
	var lastStatus int
	var lastBody []byte
	var replayed bool
	for attempt := 1; attempt <= attempts; attempt++ {
		status, payload, wasReplayed, err := doJSONAttempt(ctx, client, g, method, serverURL, path, query, body, token, idempotencyKey)
		if errors.Is(err, errBadRequest) {
			return 1, []byte(`{"error":{"code":"invalid_request","message":"invalid request"}}`), false
		}
		if err != nil {
			// Covers both a failed dial and a body that could not be read to
			// completion. A partially-read body is never reported as a result:
			// returning it would hand the caller invalid JSON under a 2xx status,
			// which is indistinguishable from a genuine short response.
			lastStatus = 0
			lastBody = []byte(fmt.Sprintf(`{"error":{"code":"unavailable","message":%q}}`, "request failed"))
		} else {
			lastStatus, lastBody, replayed = status, payload, wasReplayed
			if !retryableStatus(lastStatus) {
				return lastStatus, lastBody, replayed
			}
		}
		if attempt < attempts {
			time.Sleep(backoff(attempt))
		}
	}
	return lastStatus, lastBody, replayed
}

// errBadRequest marks a request that could not be constructed at all, which no
// amount of retrying will fix.
var errBadRequest = errors.New("coord: malformed request")

// doJSONAttempt performs one HTTP exchange and reads the response body to
// completion.
//
// The per-attempt context governs the ENTIRE exchange, including the response
// body: client.Do returns as soon as the headers arrive, while the body is still
// streaming. Cancelling at that point truncates the body — and because
// io.ReadAll returns the bytes it managed to read alongside its error, a
// discarded error yields a partial document carrying a 200 status. Symptoms are
// size-dependent (small bodies fit the first buffer) and intermittent, which
// makes it very hard to attribute. Hence: cancel is deferred until the body is
// fully read, and the read error is returned rather than dropped.
func doJSONAttempt(ctx context.Context, client *http.Client, g globals, method, serverURL, path string, query url.Values, body []byte, token, idempotencyKey string) (int, []byte, bool, error) {
	reqCtx, cancel := context.WithTimeout(ctx, g.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, method, buildURL(serverURL, path, query), bytes.NewReader(body))
	if err != nil {
		return 0, nil, false, errBadRequest
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, false, err
	}
	defer func() { _ = resp.Body.Close() }()

	replayed := resp.Header.Get("Idempotency-Replayed") == "true"
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, replayed, err
	}
	return resp.StatusCode, payload, replayed, nil
}

func handleHTTPResult(status int, body []byte, replayed bool, stdout, stderr io.Writer, quiet bool) int {
	if status >= 200 && status <= 299 {
		payload := append(body, '\n')
		if n, err := stdout.Write(payload); err != nil || n != len(payload) {
			_, _ = fmt.Fprintln(stderr, "error: incomplete response write")
			return 1
		}
		if replayed && !quiet {
			_, _ = fmt.Fprintln(stderr, "notice: idempotent response replayed")
		}
		return 0
	}
	if len(body) == 0 {
		body = []byte(`{"error":{"code":"unexpected_response","message":"empty error response"}}`)
	}
	_, _ = stderr.Write(body)
	_, _ = fmt.Fprintln(stderr)
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return 3
	case http.StatusNotFound:
		return 4
	case http.StatusConflict:
		return 5
	case http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusGatewayTimeout, 0:
		return 6
	default:
		return 1
	}
}

func retryableStatus(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable || status == http.StatusBadGateway || status == http.StatusGatewayTimeout || status == 0
}

func backoff(attempt int) time.Duration {
	max := 500 * time.Millisecond * time.Duration(1<<(attempt-1))
	if max > 8*time.Second {
		max = 8 * time.Second
	}
	return time.Duration(rand.Int63n(int64(max) + 1))
}

func buildURL(serverURL, path string, query url.Values) string {
	base := strings.TrimRight(serverURL, "/") + path
	if len(query) == 0 {
		return base
	}
	return base + "?" + query.Encode()
}

// parseNamedFlags parses a fixed set of flags for commands that accept more
// than one. stringFlag deliberately rejects any flag it does not recognize, so
// it only works for single-flag commands — using it where siblings exist makes
// each flag reject the others.
func parseNamedFlags(args []string, valueFlags, boolFlags []string) (map[string]string, map[string]bool, error) {
	takesValue := make(map[string]bool, len(valueFlags))
	for _, name := range valueFlags {
		takesValue[name] = true
	}
	isBool := make(map[string]bool, len(boolFlags))
	for _, name := range boolFlags {
		isBool[name] = true
	}
	values := map[string]string{}
	flags := map[string]bool{}
	for i := 0; i < len(args); i++ {
		flag, value, hasValue := strings.Cut(args[i], "=")
		switch {
		case takesValue[flag]:
			if _, seen := values[flag]; seen {
				return nil, nil, fmt.Errorf("error: %s may appear only once", flag)
			}
			if !hasValue {
				i++
				if i >= len(args) {
					return nil, nil, fmt.Errorf("error: %s requires a value", flag)
				}
				value = args[i]
			}
			values[flag] = value
		case isBool[flag]:
			if hasValue {
				return nil, nil, fmt.Errorf("error: %s does not take a value", flag)
			}
			flags[flag] = true
		default:
			return nil, nil, fmt.Errorf("error: unknown flag %s", flag)
		}
	}
	return values, flags, nil
}

func stringFlag(args []string, name string, required bool) (string, error) {
	var out string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		flag, value, hasValue := strings.Cut(arg, "=")
		if flag != name {
			return "", fmt.Errorf("error: unknown flag %s", flag)
		}
		if out != "" {
			return "", fmt.Errorf("error: %s may appear only once", name)
		}
		if !hasValue {
			i++
			if i >= len(args) {
				return "", fmt.Errorf("error: %s requires a value", name)
			}
			value = args[i]
		}
		out = value
	}
	if required && strings.TrimSpace(out) == "" {
		return "", fmt.Errorf("error: %s is required", name)
	}
	return out, nil
}

func positiveIntFlag(name string, readValue func() (string, error)) (string, error) {
	v, err := readValue()
	if err != nil {
		return "", err
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return "", fmt.Errorf("error: %s must be an integer greater than zero", name)
	}
	return v, nil
}

func splitCSV(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func envMap(env []string) map[string]string {
	out := map[string]string{}
	for _, kv := range env {
		key, value, ok := strings.Cut(kv, "=")
		if ok {
			out[key] = value
		}
	}
	return out
}

func defaultConfigPath(env map[string]string) string {
	root := env["XDG_CONFIG_HOME"]
	if root == "" {
		home := env["HOME"]
		if home == "" {
			home = "."
		}
		root = filepath.Join(home, ".config")
	}
	return filepath.Join(root, "coord", "config.json")
}

func defaultStatePath(env map[string]string) string {
	root := env["XDG_STATE_HOME"]
	if root == "" {
		home := env["HOME"]
		if home == "" {
			home = "."
		}
		root = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(root, "coord", "cursors.json")
}

func activeProfileName(g globals, cfg cliConfig, env map[string]string) string {
	if g.Profile != "" {
		return g.Profile
	}
	if run, ok := resolveAutomaticRun(cfg, env); ok {
		return run.Name
	}
	if cfg.DefaultProfile != "" {
		return cfg.DefaultProfile
	}
	return "default"
}

func stateProfileName(g globals, cfg cliConfig, env map[string]string) string {
	if g.Profile != "" {
		return g.Profile
	}
	// Same resolution as activeProfileName, deliberately: cursors are stored per
	// profile name, so a disagreement here would leave an agent authenticated as
	// one identity while reading another's cursor.
	if run, ok := resolveAutomaticRun(cfg, env); ok {
		return run.Name
	}
	if cfg.DefaultProfile != "" {
		return cfg.DefaultProfile
	}
	if env["COORD_PROFILE"] != "" {
		return env["COORD_PROFILE"]
	}
	if env["COORD_SERVER_URL"] != "" || env["COORD_TOKEN"] != "" || env["COORD_AGENT_ID"] != "" {
		return "env"
	}
	return "default"
}

// automaticProfileName derives the per-session profile used inside a recognized
// agent harness. Empty outside one.
//
// The workspace component is the ROOT of the working tree containing the
// current directory, not the current directory itself. Keying on the raw path
// meant one agent silently became a different profile by `cd`-ing into a
// subdirectory of its own repository — and the symptom was
// "missing token: set COORD_TOKEN or configure a profile", which reads as a
// credentials problem rather than a lookup miss, so the natural response is to
// re-register over a perfectly good identity. Anything that runs from a
// subdirectory hits it; `just`-style recipes that cd are the common case.
//
// Including the workspace at all exists to stop concurrent agents in one
// repository from sharing an identity, and the session component already does
// that. The root keeps that property while making one checkout one workspace.
func automaticProfileName(env map[string]string) string {
	return automaticProfileNameFor(env, workspaceRoot(currentDirectory(env)))
}

// legacyAutomaticProfileName is the pre-workspace-root name, kept solely so a
// profile registered before this change keeps resolving. See
// resolveAutomaticProfile.
func legacyAutomaticProfileName(env map[string]string) string {
	return automaticProfileNameFor(env, currentDirectory(env))
}

func automaticProfileNameFor(env map[string]string, workspace string) string {
	harness := detectedHarnessName(env)
	if harness == "" {
		return ""
	}
	// ADR 0028 I-11: never the CLI's own parent pid, which is a fresh shell per
	// tool call in many harnesses and made every command a new agent.
	session := runSessionKey(env)
	if session == "" {
		return ""
	}
	basename := sanitizeProfilePart(filepath.Base(workspace))
	if basename == "" || basename == "." || basename == string(filepath.Separator) {
		basename = "workspace"
	}
	sum := sha256.Sum256([]byte(harness + "\x00" + workspace + "\x00" + session))
	return fmt.Sprintf("auto-%s-%s-%x", sanitizeProfilePart(harness), basename, sum[:4])
}

// resolveAutomaticProfile picks between the current automatic name and the one
// this CLI would have derived before the workspace-root fix.
//
// Renaming the profile would otherwise produce exactly the failure being fixed:
// every agent already holding an automatic identity would look up a name that
// does not exist and be told its token is missing. So a stored legacy profile
// wins, once, for as long as it exists — and a fresh workspace, or one whose
// legacy profile was never written, gets the correct name immediately.
func resolveAutomaticProfile(current, legacy string, cfg cliConfig) string {
	if current == "" || legacy == "" || current == legacy {
		return current
	}
	if _, ok := cfg.Profiles[current]; ok {
		return current
	}
	if _, ok := cfg.Profiles[legacy]; ok {
		return legacy
	}
	return current
}

// currentDirectory prefers PWD so a shell's logical path (symlinks unresolved)
// is respected, matching what the user and every other tool sees.
func currentDirectory(env map[string]string) string {
	if dir := env["PWD"]; dir != "" {
		return dir
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return ""
}

// workspaceRoot walks up from dir to the nearest directory containing a `.git`
// entry, and returns dir unchanged when there is none.
//
// Deliberately a filesystem walk rather than `git rev-parse --show-toplevel`:
// this runs on EVERY command, and a few stat calls cost nothing next to a
// subprocess. It also keeps profile resolution working where git is not
// installed at all.
//
// `.git` is matched as either a directory or a FILE, because a linked worktree
// and a submodule both carry a file. That means two worktrees of one repository
// remain two workspaces, which is intended: they are separate checkouts holding
// separate work. Note this is the opposite of how ADR 0020 keys a PROJECT,
// which deliberately converges every worktree and clone onto one identity — a
// project answers "which codebase is this", a profile answers "which agent
// instance am I".
func workspaceRoot(dir string) string {
	if dir == "" || !filepath.IsAbs(dir) {
		return dir
	}
	for current := filepath.Clean(dir); ; {
		if _, err := os.Stat(filepath.Join(current, ".git")); err == nil {
			return current
		}
		parent := filepath.Dir(current)
		if parent == current {
			return dir
		}
		current = parent
	}
}

func detectedHarnessName(env map[string]string) string {
	if value := strings.TrimSpace(env["COORD_HARNESS"]); value != "" {
		return value
	}
	if value := strings.TrimSpace(env["COORD_AGENT_HARNESS"]); value != "" {
		return value
	}
	switch {
	case env["CODEX_THREAD_ID"] != "" || env["CODEX_SANDBOX"] != "" || env["CODEX_CI"] != "":
		return "codex"
	case env["CLAUDE_CODE_SESSION_ID"] != "" || env["CLAUDE_SESSION_ID"] != "" || env["CLAUDECODE"] != "":
		return "claude"
	case env["OPENCODE_SESSION_ID"] != "" || env["OPENCODE"] != "":
		return "opencode"
	case env["ANTIGRAVITY_SESSION_ID"] != "" || env["ANTIGRAVITY"] != "":
		return "antigravity"
	case env["MUSE_SESSION_ID"] != "" || env["MUSE"] != "":
		return "muse"
	case env["GEMINI_CLI_SESSION_ID"] != "" || env["GEMINI_CLI"] != "" || env["GEMINI_SANDBOX"] != "":
		return "gemini-cli"
	default:
		return ""
	}
}

func detectedHarnessSession(env map[string]string) string {
	for _, key := range []string{
		"COORD_AGENT_INSTANCE_ID",
		"COORD_SESSION_ID",
		"CODEX_THREAD_ID",
		"CLAUDE_CODE_SESSION_ID",
		"CLAUDE_SESSION_ID",
		"OPENCODE_SESSION_ID",
		"ANTIGRAVITY_SESSION_ID",
		"MUSE_SESSION_ID",
		"GEMINI_CLI_SESSION_ID",
		"AGENT_MANAGER_SESSION_ID",
	} {
		if value := strings.TrimSpace(env[key]); value != "" {
			return key + ":" + value
		}
	}
	return ""
}

func sanitizeProfilePart(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if ok {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func validCursorStream(stream string) bool {
	return stream == "feed" || stream == "inbox"
}

func writeLocalJSON(stdout io.Writer, value any) (int, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return 1, fmt.Errorf("error: could not encode JSON: %w", err)
	}
	if n, err := stdout.Write(append(encoded, '\n')); err != nil || n != len(encoded)+1 {
		return 1, errors.New("error: incomplete output")
	}
	return 0, nil
}

func writeJSONFile(path string, value any, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readCursorState(path string) (cursorState, error) {
	state := cursorState{Version: 1, Cursors: map[string]map[string]*cursorSlot{}}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return state, nil
		}
		return state, fmt.Errorf("could not read cursor state; use --cursor instead")
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, fmt.Errorf("could not parse cursor state; use --cursor instead")
	}
	if state.Version == 0 {
		state.Version = 1
	}
	if state.Cursors == nil {
		state.Cursors = map[string]map[string]*cursorSlot{}
	}
	return state, nil
}

func (s cursorState) cursor(profile, stream string) *cursorSlot {
	if s.Cursors[profile] == nil {
		return nil
	}
	return s.Cursors[profile][stream]
}

func pageNextCursor(body []byte) (string, error) {
	var page struct {
		NextCursor string `json:"next_cursor"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return "", fmt.Errorf("error: could not parse page response: %w", err)
	}
	if page.NextCursor == "" {
		return "", errors.New("error: page response did not include next_cursor")
	}
	return page.NextCursor, nil
}
