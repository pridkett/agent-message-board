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
	"sync"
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
	// HarnessPID is the process the lease is held on, 0 when unknown.
	HarnessPID int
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
	processAlive = defaultProcessAlive
	processTable = defaultProcessTable
)

type processInfo struct {
	PPID int
	Comm string
}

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

// sessionAliasKey keys an alias on the session VALUE, not on which variable
// carried it: a session-start hook learns the id from JSON, the CLI from
// CLAUDE_CODE_SESSION_ID, and both must land on the same alias.
func sessionAliasKey(harness, session string) string {
	if i := strings.IndexByte(session, ':'); i >= 0 {
		session = session[i+1:]
	}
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
	res := runResolution{Harness: harness, Workspace: workspaceRoot(currentDirectory(env)), HarnessPID: locateHarnessPID(env, harness)}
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
	if lease, ok := findHarnessLease(env, harness, res.HarnessPID); ok {
		res.Name = lease.Profile
		res.FromLease = true
		return res, true
	}

	// 4. A new run, minted on first authenticated use.
	res.Name = current
	return res, true
}

// findHarnessLease returns the live lease held on the harness process, if any.
func findHarnessLease(env map[string]string, harness string, pid int) (runLease, bool) {
	if pid <= 1 {
		return runLease{}, false
	}
	state, err := readLeaseState(defaultLeasePath(env))
	if err != nil {
		return runLease{}, false
	}
	lease, ok := state.Leases[strconv.Itoa(pid)]
	if !ok || lease.Harness != harness || lease.Profile == "" || !processAlive(pid) {
		return runLease{}, false
	}
	return lease, true
}

// locateHarnessPID finds the long-lived harness process. Announced pids win;
// otherwise the nearest ancestor whose executable is named for the harness.
// Matching by name rather than taking "some ancestor" matters: a terminal
// shell or tmux server is an ancestor of every harness launched from it, and a
// lease there would merge unrelated runs into one agent.
func locateHarnessPID(env map[string]string, harness string) int {
	if pid := harnessPID(env); pid > 0 {
		return pid
	}
	table := processTable()
	if len(table) == 0 {
		return 0
	}
	want := strings.ToLower(strings.TrimSuffix(harness, "-cli"))
	pid := os.Getppid()
	for depth := 0; depth < 32 && pid > 1; depth++ {
		info, ok := table[pid]
		if !ok {
			return 0
		}
		if strings.Contains(strings.ToLower(filepath.Base(info.Comm)), want) {
			return pid
		}
		pid = info.PPID
	}
	return 0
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
	_ = writeHarnessLease(env, res.HarnessPID, res)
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
			return &exitCodeError{1, fmt.Sprintf("error: could not read config: %v", err)}
		}
		if existing, ok := cfg.Profiles[res.Name]; ok && existing.Token != "" {
			if !sameBoard(existing.ServerURL, serverURL) {
				return fmt.Errorf("board_changed: concurrent registration selected a different board")
			}
			minted = existing
			return nil
		}
		body := map[string]string{"name": runDisplayName(res)}
		if token := userToken(env, serverURL); token != "" {
			body["user_token"] = token
		}
		payload, _ := json.Marshal(body)
		status, response, _ := doJSON(ctx, client, g, http.MethodPost, serverURL, "/api/v1/agents", nil, payload, "", "")
		if status == 0 {
			return &exitCodeError{1, fmt.Sprintf("error: could not create this session's board identity: server %s is unreachable; start it or check COORD_SERVER_URL", serverURL)}
		}
		if status < 200 || status > 299 {
			code := 1
			if status == http.StatusTooManyRequests {
				code = 6
			}
			return &exitCodeError{code, fmt.Sprintf("error: could not create this session's board identity: registration returned HTTP %d", status)}
		}
		var created struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Token string `json:"token"`
		}
		if err := json.Unmarshal(response, &created); err != nil || created.Token == "" {
			return &exitCodeError{1, "error: could not create this session's board identity: unreadable registration response"}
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
			return &exitCodeError{1, fmt.Sprintf("error: could not save this session's board identity: %v", err)}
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

var (
	processTableOnce   sync.Once
	processTableCached map[int]processInfo
)

// defaultProcessTable snapshots pid -> (ppid, command) once per process: /proc
// on Linux, a single ps call elsewhere. Only consulted when a harness does not
// announce its own pid.
func defaultProcessTable() map[int]processInfo {
	processTableOnce.Do(func() {
		processTableCached = map[int]processInfo{}
		if entries, err := os.ReadDir("/proc"); err == nil && len(entries) > 0 {
			for _, e := range entries {
				pid, err := strconv.Atoi(e.Name())
				if err != nil {
					continue
				}
				data, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
				if err != nil {
					continue
				}
				stat := string(data)
				open, closeIdx := strings.IndexByte(stat, '('), strings.LastIndexByte(stat, ')')
				if open < 0 || closeIdx < open {
					continue
				}
				fields := strings.Fields(stat[closeIdx+1:])
				if len(fields) < 2 {
					continue
				}
				ppid, _ := strconv.Atoi(fields[1])
				processTableCached[pid] = processInfo{PPID: ppid, Comm: stat[open+1 : closeIdx]}
			}
			return
		}
		out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=,comm=").Output()
		if err != nil {
			return
		}
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 3 {
				continue
			}
			pid, err1 := strconv.Atoi(fields[0])
			ppid, err2 := strconv.Atoi(fields[1])
			if err1 != nil || err2 != nil {
				continue
			}
			processTableCached[pid] = processInfo{PPID: ppid, Comm: strings.Join(fields[2:], " ")}
		}
	})
	return processTableCached
}

// automaticRunFor reports the automatic run behind the active profile, if the
// active profile is one. An explicit --profile/COORD_PROFILE is honoured as
// named and never minted or aliased: the operator chose it.
func automaticRunFor(g globals, cfg cliConfig, env map[string]string) (runResolution, bool) {
	if g.Profile != "" {
		return runResolution{}, false
	}
	return resolveAutomaticRun(cfg, env)
}
