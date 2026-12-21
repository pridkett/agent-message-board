package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// fakeBoard registers agents with distinct ids and answers whoami by token.
type fakeBoard struct {
	*httptest.Server
	registrations atomic.Int32
	mu            sync.Mutex
	byToken       map[string]string
	lastBody      map[string]string
}

func newFakeBoard(t *testing.T) *fakeBoard {
	t.Helper()
	b := &fakeBoard{byToken: map[string]string{}}
	b.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/healthz":
			_, _ = w.Write([]byte(boardHealth))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/agents":
			n := b.registrations.Add(1)
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := fmt.Sprintf("0198f100-0000-7000-8000-%012d", n)
			token := fmt.Sprintf("coord_run%d", n)
			b.mu.Lock()
			b.byToken[token] = id
			b.lastBody = body
			b.mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"id":%q,"name":%q,"token":%q}`, id, body["name"], token)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/agents/me":
			b.mu.Lock()
			id, ok := b.byToken[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
			b.mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"code":"unauthorized","message":"bad token"}}`))
				return
			}
			_, _ = fmt.Fprintf(w, `{"id":%q,"name":"x"}`, id)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(b.Close)
	return b
}

// claudeRun is one conversation of a Claude Code harness process.
type claudeRun struct {
	home, workspace, session string
	harnessPID               int
}

func (c claudeRun) env(server string) []string {
	env := []string{
		"HOME=" + c.home,
		"PWD=" + c.workspace,
		"CLAUDECODE=1",
		"CLAUDE_CODE_SESSION_ID=" + c.session,
		"COORD_SERVER_URL=" + server,
	}
	if c.harnessPID > 0 {
		env = append(env, fmt.Sprintf("CLAUDE_PID=%d", c.harnessPID))
	}
	return env
}

func whoamiID(t *testing.T, board *fakeBoard, configPath string, env []string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"--config", configPath, "--json", "whoami"}, &stdout, &stderr, env, board.Client())
	if err != nil || code != 0 {
		t.Fatalf("whoami: code=%d err=%v stderr=%q", code, err, stderr.String())
	}
	var me struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &me); err != nil {
		t.Fatalf("decode whoami %q: %v", stdout.String(), err)
	}
	return me.ID
}

// withLiveness makes exactly the given pids look alive, so lease tests do not
// depend on what is running on the machine.
func withLiveness(t *testing.T, alive ...int) {
	t.Helper()
	prev := processAlive
	set := map[int]bool{}
	for _, pid := range alive {
		set[pid] = true
	}
	processAlive = func(pid int) bool { return set[pid] }
	prevTable := processTable
	processTable = func() map[int]processInfo { return nil }
	t.Cleanup(func() { processAlive, processTable = prev, prevTable })
}

func newRunFixture(t *testing.T) (claudeRun, string) {
	t.Helper()
	root := t.TempDir()
	ws := repoAt(t, filepath.Join(root, "repo"))
	home := filepath.Join(root, "home")
	return claudeRun{home: home, workspace: ws, session: "session-0"}, filepath.Join(home, ".config", "coord", "config.json")
}

// The headline failure (ADR 0028 D4): a fresh session must not be told to go
// find a token. It registers itself and whoami just works.
func TestFreshHarnessSessionMintsItsOwnIdentity(t *testing.T) {
	board := newFakeBoard(t)
	run, cfgPath := newRunFixture(t)
	withLiveness(t)

	id := whoamiID(t, board, cfgPath, run.env(board.URL))
	if id == "" || board.registrations.Load() != 1 {
		t.Fatalf("id=%q registrations=%d", id, board.registrations.Load())
	}
	if again := whoamiID(t, board, cfgPath, run.env(board.URL)); again != id {
		t.Fatalf("second call changed identity: %s -> %s", id, again)
	}
	if board.registrations.Load() != 1 {
		t.Fatalf("re-registered: %d registrations", board.registrations.Load())
	}
	cfg, err := readConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	alias := sessionAliasKey("claude", "session-0")
	if name := cfg.Sessions[alias]; name == "" || cfg.Profiles[name].AgentID != id {
		t.Fatalf("session alias not recorded: %+v", cfg.Sessions)
	}
	if board.lastBody["name"] != "claude-repo" {
		t.Fatalf("display name = %q", board.lastBody["name"])
	}
	if cfg.DefaultProfile != "" {
		t.Fatalf("a minted run must not become the machine default, got %q", cfg.DefaultProfile)
	}
}

func TestMintedRunBindsToLocalUser(t *testing.T) {
	board := newFakeBoard(t)
	run, cfgPath := newRunFixture(t)
	withLiveness(t)
	env := append(run.env(board.URL), "COORD_USER_TOKEN=coordu_human")

	whoamiID(t, board, cfgPath, env)
	if board.lastBody["user_token"] != "coordu_human" {
		t.Fatalf("registration body = %+v, want user binding", board.lastBody)
	}
}

// I-12: a harness fires several tool calls at once on its first turn.
func TestConcurrentFirstUseMintsOneAgent(t *testing.T) {
	board := newFakeBoard(t)
	run, cfgPath := newRunFixture(t)
	withLiveness(t)

	var wg sync.WaitGroup
	ids := make([]string, 8)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ids[i] = whoamiID(t, board, cfgPath, run.env(board.URL))
		}(i)
	}
	wg.Wait()
	if n := board.registrations.Load(); n != 1 {
		t.Fatalf("concurrent first use registered %d agents", n)
	}
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("divergent identities: %v", ids)
		}
	}
}

// /clear: the same harness process, a new conversation session id. The run is
// adopted through the harness lease, and later resuming EITHER session id
// returns the same agent (I-10).
func TestClearAndResumeKeepOneAgent(t *testing.T) {
	board := newFakeBoard(t)
	run, cfgPath := newRunFixture(t)
	run.harnessPID = 4242
	withLiveness(t, 4242)

	original := whoamiID(t, board, cfgPath, run.env(board.URL))

	cleared := run
	cleared.session = "session-1"
	if got := whoamiID(t, board, cfgPath, cleared.env(board.URL)); got != original {
		t.Fatalf("/clear produced a new agent: %s -> %s", original, got)
	}

	// The harness exits; resume each session in a brand-new process. The lease
	// is gone (pid dead), so only the durable aliases can answer.
	withLiveness(t, 9999)
	for _, session := range []string{"session-0", "session-1"} {
		resumed := run
		resumed.session = session
		resumed.harnessPID = 9999
		if got := whoamiID(t, board, cfgPath, resumed.env(board.URL)); got != original {
			t.Fatalf("resume of %s produced a new agent: %s -> %s", session, original, got)
		}
	}
	if n := board.registrations.Load(); n != 1 {
		t.Fatalf("%d registrations, want 1", n)
	}
}

// I-14: losing the ephemeral lease file changes nothing for a known session.
func TestLosingLeasesKeepsAliasedSessions(t *testing.T) {
	board := newFakeBoard(t)
	run, cfgPath := newRunFixture(t)
	run.harnessPID = 4242
	withLiveness(t, 4242)

	original := whoamiID(t, board, cfgPath, run.env(board.URL))
	if err := os.Remove(defaultLeasePath(envMap(run.env(board.URL)))); err != nil {
		t.Fatalf("remove leases: %v", err)
	}
	if got := whoamiID(t, board, cfgPath, run.env(board.URL)); got != original {
		t.Fatalf("identity changed after lease loss: %s -> %s", original, got)
	}
}

// --fork-session is a new harness process with a new session and no lease: a
// deliberate branch, so a new agent.
func TestForkedSessionIsANewAgent(t *testing.T) {
	board := newFakeBoard(t)
	run, cfgPath := newRunFixture(t)
	run.harnessPID = 4242
	withLiveness(t, 4242, 5151)

	original := whoamiID(t, board, cfgPath, run.env(board.URL))
	fork := run
	fork.session = "session-fork"
	fork.harnessPID = 5151
	if got := whoamiID(t, board, cfgPath, fork.env(board.URL)); got == original {
		t.Fatal("fork reused the parent's agent")
	}
}

// A lease held by a different harness kind is never adopted, even on a reused pid.
func TestLeaseRequiresMatchingHarness(t *testing.T) {
	board := newFakeBoard(t)
	run, cfgPath := newRunFixture(t)
	run.harnessPID = 4242
	withLiveness(t, 4242)
	original := whoamiID(t, board, cfgPath, run.env(board.URL))

	codex := []string{
		"HOME=" + run.home, "PWD=" + run.workspace, "CODEX_THREAD_ID=t-1",
		"COORD_HARNESS_PID=4242", "COORD_SERVER_URL=" + board.URL,
	}
	if got := whoamiID(t, board, cfgPath, codex); got == original {
		t.Fatal("codex adopted a claude lease")
	}
}

// I-11: no session id and no announced harness pid means no automatic
// profile, never one keyed on the CLI's own parent shell.
func TestNoParentPIDFallback(t *testing.T) {
	env := envMap([]string{"HOME=" + t.TempDir(), "PWD=" + t.TempDir(), "CODEX_SANDBOX=1"})
	if got := automaticProfileName(env); got != "" {
		t.Fatalf("automatic profile without a run key: %q", got)
	}
	env["COORD_HARNESS_PID"] = "777"
	first := automaticProfileName(env)
	if first == "" || first != automaticProfileName(env) {
		t.Fatalf("harness pid key unstable: %q", first)
	}
}

// I-13: the error a profile-less shell sees names no secret to go and find.
func TestMissingIdentityErrorDoesNotAskForASecret(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	var stdout, stderr bytes.Buffer
	_, err := runWithEnv([]string{"--config", cfgPath, "--server", "http://127.0.0.1:1", "whoami"}, &stdout, &stderr,
		[]string{"HOME=" + t.TempDir(), "PWD=" + t.TempDir()}, http.DefaultClient)
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "COORD_TOKEN") || strings.Contains(strings.ToLower(err.Error()), "set a token") {
		t.Fatalf("error steers the agent toward a secret: %v", err)
	}
	if !strings.Contains(err.Error(), "coord register") {
		t.Fatalf("error is not actionable: %v", err)
	}
}

// An explicitly named profile is the operator's choice (the monitor relies on
// this): it is never minted behind their back.
func TestExplicitProfileIsNeverMinted(t *testing.T) {
	board := newFakeBoard(t)
	run, cfgPath := newRunFixture(t)
	withLiveness(t)
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"--config", cfgPath, "--profile", "coord-monitor", "whoami"}, &stdout, &stderr, run.env(board.URL), board.Client())
	if err == nil && code == 0 {
		t.Fatal("explicit profile with no token succeeded")
	}
	if board.registrations.Load() != 0 {
		t.Fatal("explicit profile was minted")
	}
}

func TestUnreachableServerErrorIsHumanActionable(t *testing.T) {
	run, cfgPath := newRunFixture(t)
	withLiveness(t)
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"--config", cfgPath, "--retries", "0", "whoami"}, &stdout, &stderr, run.env("http://127.0.0.1:1"), http.DefaultClient)
	if code != 1 {
		t.Fatalf("exit %d, want 1 (transport): an agent must not treat a down server as a bad command", code)
	}
	if err == nil || !strings.Contains(err.Error(), "unreachable") || strings.Contains(err.Error(), "COORD_TOKEN") {
		t.Fatalf("err = %v", err)
	}
}

// Without an announced pid the harness is found by name in the ancestry. The
// terminal shell above it must never be chosen: it is shared by every harness
// launched from that terminal.
func TestHarnessProcessFoundByNameNotJustAncestry(t *testing.T) {
	withLiveness(t)
	shell, codex, tmux := os.Getppid(), 90001, 90002
	processTable = func() map[int]processInfo {
		return map[int]processInfo{
			shell: {PPID: codex, Comm: "/bin/zsh"},
			codex: {PPID: tmux, Comm: "/opt/homebrew/bin/codex"},
			tmux:  {PPID: 1, Comm: "tmux"},
		}
	}
	if got := locateHarnessPID(map[string]string{}, "codex"); got != codex {
		t.Fatalf("harness pid = %d, want codex %d", got, codex)
	}
	if got := locateHarnessPID(map[string]string{}, "opencode"); got != 0 {
		t.Fatalf("matched an unrelated ancestor: %d", got)
	}
	if got := locateHarnessPID(map[string]string{"COORD_HARNESS_PID": "4242"}, "codex"); got != 4242 {
		t.Fatalf("announced pid ignored: %d", got)
	}
}
