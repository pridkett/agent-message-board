package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Run identity (ADR 0028).
//
// A harness run is one agent for its whole life, including across /clear and
// --resume. A CLI process lives for one command, so it cannot simply remember
// who it is; instead three durable-ish facts are consulted in order:
//
//  1. a session ALIAS in config.json (durable: part of identity),
//  2. the profile name derived from harness + workspace + session (how every
//     pre-0028 automatic profile was keyed, so they keep resolving),
//  3. a LEASE on the live harness process in leases.json (ephemeral: it only
//     links session ids that coexist inside one running harness).
//
// Whatever is found, the current session id is recorded as an alias, so a
// later resume under that id lands on the same agent (I-10).

// runResolution is what automatic resolution found, plus what still needs
// persisting once a token is in hand.
type runResolution struct {
	Name      string
	Harness   string
	Workspace string
	// AliasKey is the session alias to record; empty when the session key is
	// not resumable (a bare harness pid) and so must not become durable.
	AliasKey string
	// FromLease reports adoption of another session's run via the harness
	// process, which is the /clear path.
	FromLease bool
}

type runLease struct {
	Profile   string `json:"profile"`
	Harness   string `json:"harness"`
	Workspace string `json:"workspace"`
	UpdatedAt string `json:"updated_at"`
}

type leaseState struct {
	Version int                 `json:"version"`
	Leases  map[string]runLease `json:"leases"`
}

// Seams for tests: process liveness and ancestry are machine facts.
var (
	processAlive  = defaultProcessAlive
	processParent = defaultProcessParent
)

const harnessPIDSessionPrefix = "harness-pid:"

// runSessionKey is the session component of a run. A harness session id is
// preferred because it survives resume; failing that, the harness process id
// (which at least survives every command of one run). Never the CLI's own
// parent pid: that is a fresh shell per tool call in many harnesses (I-11).
func runSessionKey(env map[string]string) string {
	if session := detectedHarnessSession(env); session != "" {
		return session
	}
	if pid := harnessPID(env); pid > 0 {
		return fmt.Sprintf("%s%d", harnessPIDSessionPrefix, pid)
	}
	return ""
}

// harnessPID is the long-lived process that owns the conversation, when the
// harness (or coord mcp, for its children) tells us.
func harnessPID(env map[string]string) int {
	for _, key := range []string{"COORD_HARNESS_PID", "CLAUDE_PID"} {
		if pid, err := strconv.Atoi(strings.TrimSpace(env[key])); err == nil && pid > 1 {
			return pid
		}
	}
	return 0
}

func sessionAliasKey(harness, session string) string {
	return harness + "\x00" + session
}

// resolveAutomaticRun implements ADR 0028 D3. ok is false outside a harness
// or when the harness offers no stable run key at all.
func resolveAutomaticRun(cfg cliConfig, env map[string]string) (runResolution, bool) {
	harness := detectedHarnessName(env)
	if harness == "" {
		return runResolution{}, false
	}
	session := runSessionKey(env)
	if session == "" {
		return runResolution{}, false
	}
	res := runResolution{Harness: harness, Workspace: workspaceRoot(currentDirectory(env))}
	if !strings.HasPrefix(session, harnessPIDSessionPrefix) {
		res.AliasKey = sessionAliasKey(harness, session)
	}

	// 1. Alias. Checked before the workspace-derived name so that one run
	// stays one agent even after cd-ing into another checkout.
	if res.AliasKey != "" {
		if name, ok := cfg.Sessions[res.AliasKey]; ok {
			if _, exists := cfg.Profiles[name]; exists {
				res.Name = name
				return res, true
			}
		}
	}

	// 2. Derived name, current then legacy (pre workspace-root).
	current := automaticProfileName(env)
	if name := resolveAutomaticProfile(current, legacyAutomaticProfileName(env), cfg); name != "" {
		if _, exists := cfg.Profiles[name]; exists {
			res.Name = name
			return res, true
		}
	}

	// 3. A live lease on our harness process: another session of this same
	// running harness already holds a run (the /clear case).
	if lease, ok := findHarnessLease(env, harness); ok {
		res.Name = lease.Profile
		res.FromLease = true
		return res, true
	}

	// 4. A new run, minted on first authenticated use.
	res.Name = current
	return res, true
}

// findHarnessLease looks for a live lease held by the harness process. The
// harness pid is used directly when known; otherwise the CLI's ancestry is
// walked, which only happens on a session's very first command.
func findHarnessLease(env map[string]string, harness string) (runLease, bool) {
	state, err := readLeaseState(defaultLeasePath(env))
	if err != nil || len(state.Leases) == 0 {
		return runLease{}, false
	}
	match := func(pid int) (runLease, bool) {
		lease, ok := state.Leases[strconv.Itoa(pid)]
		if !ok || lease.Harness != harness || lease.Profile == "" || !processAlive(pid) {
			return runLease{}, false
		}
		return lease, true
	}
	if pid := harnessPID(env); pid > 0 {
		return match(pid)
	}
	pid := os.Getppid()
	for depth := 0; depth < 32 && pid > 1; depth++ {
		if lease, ok := match(pid); ok {
			return lease, true
		}
		parent, err := processParent(pid)
		if err != nil || parent == pid {
			break
		}
		pid = parent
	}
	return runLease{}, false
}

func defaultLeasePath(env map[string]string) string {
	return filepath.Join(filepath.Dir(defaultStatePath(env)), "leases.json")
}

func readLeaseState(path string) (leaseState, error) {
	state := leaseState{Version: 1, Leases: map[string]runLease{}}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return state, nil
		}
		return state, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, err
	}
	if state.Leases == nil {
		state.Leases = map[string]runLease{}
	}
	return state, nil
}

// writeHarnessLease records that the harness process pid is running profile.
// Dead pids are pruned on every write, which is what keeps a reused pid from
// adopting a long-gone run.
func writeHarnessLease(env map[string]string, pid int, res runResolution) error {
	if pid <= 1 || res.Name == "" {
		return nil
	}
	path := defaultLeasePath(env)
	key := strconv.Itoa(pid)
	if state, err := readLeaseState(path); err == nil {
		if lease, ok := state.Leases[key]; ok && lease.Profile == res.Name && lease.Harness == res.Harness {
			return nil // already current; avoid a write per command
		}
	}
	return withFileLock(path, func() error {
		state, err := readLeaseState(path)
		if err != nil {
			state = leaseState{Version: 1, Leases: map[string]runLease{}}
		}
		for other := range state.Leases {
			if n, err := strconv.Atoi(other); err != nil || !processAlive(n) {
				delete(state.Leases, other)
			}
		}
		state.Leases[key] = runLease{
			Profile:   res.Name,
			Harness:   res.Harness,
			Workspace: res.Workspace,
			UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		}
		return writeJSONFile(path, state, 0o600)
	})
}

// recordRun persists what resolution learned: the session alias (durable) and
// the harness lease (ephemeral). Best-effort by design: failing to record an
// alias must never fail the command the agent actually asked for.
func recordRun(configPath string, env map[string]string, res runResolution) {
	if res.AliasKey != "" {
		_ = withFileLock(configPath, func() error {
			cfg, err := readConfig(configPath)
			if err != nil {
				return err
			}
			if _, exists := cfg.Profiles[res.Name]; !exists || cfg.Sessions[res.AliasKey] == res.Name {
				return nil
			}
			if cfg.Sessions == nil {
				cfg.Sessions = map[string]string{}
			}
			cfg.Sessions[res.AliasKey] = res.Name
			return writeJSONFile(configPath, cfg, 0o600)
		})
	}
	_ = writeHarnessLease(env, harnessPID(env), res)
}

// mintRunProfile registers the run's agent itself (ADR 0028 D4), so no model
// is ever told to go and find a token. The lock plus the re-read inside it is
// what makes concurrent first calls mint exactly one agent (I-12).
func mintRunProfile(ctx context.Context, g globals, env map[string]string, res runResolution, serverURL string) (cliProfile, error) {
	client := g.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	var minted cliProfile
	err := withFileLock(g.Config, func() error {
		cfg, err := readConfig(g.Config)
		if err != nil {
			return fmt.Errorf("error: could not read config: %w", err)
		}
		if existing, ok := cfg.Profiles[res.Name]; ok && existing.Token != "" {
			minted = existing
			return nil
		}
		body := map[string]string{"name": runDisplayName(res)}
		if token := userToken(env); token != "" {
			body["user_token"] = token
		}
		payload, _ := json.Marshal(body)
		status, response, _ := doJSON(ctx, client, g, http.MethodPost, serverURL, "/api/v1/agents", nil, payload, "", "")
		if status == 0 {
			return fmt.Errorf("error: could not create this session's board identity: server %s is unreachable; start it or check COORD_SERVER_URL", serverURL)
		}
		if status < 200 || status > 299 {
			return fmt.Errorf("error: could not create this session's board identity: registration returned HTTP %d", status)
		}
		var created struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Token string `json:"token"`
		}
		if err := json.Unmarshal(response, &created); err != nil || created.Token == "" {
			return errors.New("error: could not create this session's board identity: unreadable registration response")
		}
		minted = cliProfile{ServerURL: serverURL, AgentID: created.ID, Token: created.Token, Name: created.Name}
		cfg.Profiles[res.Name] = minted
		if res.AliasKey != "" {
			if cfg.Sessions == nil {
				cfg.Sessions = map[string]string{}
			}
			cfg.Sessions[res.AliasKey] = res.Name
		}
		if err := writeJSONFile(g.Config, cfg, 0o600); err != nil {
			return fmt.Errorf("error: could not save this session's board identity: %w", err)
		}
		return nil
	})
	return minted, err
}

// runDisplayName is a discovery hint, not an identifier (ADR 0004 §7).
func runDisplayName(res runResolution) string {
	name := sanitizeProfilePart(res.Harness)
	if base := sanitizeProfilePart(filepath.Base(res.Workspace)); base != "" {
		name += "-" + base
	}
	if len(name) > 64 {
		name = name[:64]
	}
	if name == "" {
		name = "agent"
	}
	return name
}

// automaticServerURL supplies a server for a brand-new run when neither flag
// nor environment named one: the portable user credential remembers where it
// was registered, and failing that the config default profile does.
func automaticServerURL(cfg cliConfig, env map[string]string) string {
	if cred, ok := loadUserCredential(env); ok && cred.ServerURL != "" {
		return cred.ServerURL
	}
	if p, ok := cfg.Profiles[cfg.DefaultProfile]; ok {
		return p.ServerURL
	}
	return ""
}

func defaultProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return signalZero(p)
}

// defaultProcessParent reads /proc where it exists and asks ps otherwise
// (macOS). Only reached on a session's first command when the harness does not
// announce its pid, so the subprocess cost is paid at most once per run.
func defaultProcessParent(pid int) (int, error) {
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
		// Fields after the parenthesised command name: state ppid ...
		s := string(data)
		if i := strings.LastIndexByte(s, ')'); i >= 0 {
			fields := strings.Fields(s[i+1:])
			if len(fields) >= 2 {
				return strconv.Atoi(fields[1])
			}
		}
		return 0, errors.New("unparseable /proc stat")
	}
	out, err := exec.Command("ps", "-o", "ppid=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(out)))
}

// automaticRunFor reports the automatic run behind the active profile, if the
// active profile is one. An explicit --profile/COORD_PROFILE is honoured as
// named and never minted or aliased, except for the profile coord mcp pins for
// its own run, which is automatic by construction (COORD_RUN_PROFILE).
func automaticRunFor(g globals, cfg cliConfig, env map[string]string) (runResolution, bool) {
	if g.Profile != "" {
		if pinned := env["COORD_RUN_PROFILE"]; pinned != "" && pinned == g.Profile {
			res, _ := resolveAutomaticRun(cfg, env)
			res.Name = pinned
			if res.Harness == "" {
				res.Harness = detectedHarnessName(env)
			}
			if res.Workspace == "" {
				res.Workspace = workspaceRoot(currentDirectory(env))
			}
			return res, true
		}
		return runResolution{}, false
	}
	return resolveAutomaticRun(cfg, env)
}
