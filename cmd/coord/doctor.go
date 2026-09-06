package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// doctorCheck is one self-diagnosis result. Never carries tokens.
type doctorCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// runDoctor checks the local setup end to end: config file, server
// reachability, agent identity, and user binding. Exit 0 means every check
// passed; exit 3 means an identity/credential problem (fix the profile,
// re-read rotated credentials, or register — never register over a broken
// token); exit 2 means the invocation or server URL is wrong; exit 1 means
// the server is unreachable or answered unexpectedly.
func runDoctor(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) != 0 {
		return 2, errors.New("error: doctor takes no arguments")
	}
	if client == nil {
		client = http.DefaultClient
	}
	envs := envMap(env)
	probe := g
	probe.Retries = 1
	probe.Timeout = 10 * time.Second

	checks := []doctorCheck{}
	failClass := 0 // worst exit class seen: 2 > 3 > 1 in severity order below
	fail := func(class int) {
		// Credential problems (3) outrank transport problems (1): a down
		// server hides nothing once it is back, but a broken token needs
		// human action. Usage errors (2) outrank both.
		if class == 2 || (class == 3 && failClass != 2) || (class == 1 && failClass == 0) {
			failClass = class
		}
	}

	// 1. Config file.
	cfg, cfgErr := readConfig(g.Config)
	if cfgErr != nil && !errors.Is(cfgErr, os.ErrNotExist) {
		checks = append(checks, doctorCheck{Name: "config", Detail: fmt.Sprintf("%s: unreadable: %v", g.Config, cfgErr)})
		fail(2)
	} else {
		detail := ""
		switch {
		case cfgErr != nil: // missing file
			if envs["COORD_SERVER_URL"] != "" && envs["COORD_TOKEN"] != "" && envs["COORD_AGENT_ID"] != "" {
				detail = fmt.Sprintf("%s: absent, running env-only (COORD_SERVER_URL/COORD_TOKEN/COORD_AGENT_ID)", g.Config)
			} else {
				detail = fmt.Sprintf("%s: absent and no complete COORD_* env credentials; run 'coord register --name NAME --server URL'", g.Config)
			}
		default:
			detail = fmt.Sprintf("%s: %d profile(s)", g.Config, len(cfg.Profiles))
			if st, err := os.Stat(g.Config); err == nil && st.Mode().Perm()&0o077 != 0 {
				detail += " (warning: readable beyond owner; chmod 600)"
			}
		}
		ok := cfgErr == nil || (envs["COORD_SERVER_URL"] != "" && envs["COORD_TOKEN"] != "" && envs["COORD_AGENT_ID"] != "")
		checks = append(checks, doctorCheck{Name: "config", OK: ok, Detail: detail})
		if !ok {
			fail(3)
		}
	}

	// 2. Server reachability (unauthenticated /healthz).
	rc, err := resolve(g, env, false)
	serverUp := false
	if err != nil {
		checks = append(checks, doctorCheck{Name: "server", Detail: fmt.Sprintf("no server URL: %s", strings.TrimPrefix(err.Error(), "error: "))})
		fail(2)
	} else {
		status, _, _ := doJSON(context.Background(), client, probe, http.MethodGet, rc.Profile.ServerURL, "/healthz", nil, nil, "", "")
		switch {
		case status == http.StatusOK:
			serverUp = true
			checks = append(checks, doctorCheck{Name: "server", OK: true, Detail: fmt.Sprintf("%s: reachable (healthz 200)", rc.Profile.ServerURL)})
		case status == 0:
			checks = append(checks, doctorCheck{Name: "server", Detail: fmt.Sprintf("%s: unreachable; start it (just start / just serve) and check the URL", rc.Profile.ServerURL)})
			fail(1)
		default:
			checks = append(checks, doctorCheck{Name: "server", Detail: fmt.Sprintf("%s: unexpected healthz status %d", rc.Profile.ServerURL, status)})
			fail(1)
		}
	}

	// 3. Agent identity (whoami with the active profile's token).
	if !serverUp {
		checks = append(checks, doctorCheck{Name: "identity", Detail: "skipped: server unreachable"})
	} else if rc.Profile.Token == "" {
		checks = append(checks, doctorCheck{Name: "identity", Detail: fmt.Sprintf("profile %q has no token: run 'coord register --name NAME --server %s'", rc.ProfileName, rc.Profile.ServerURL)})
		fail(3)
	} else {
		status, response, _ := doJSON(context.Background(), client, probe, http.MethodGet, rc.Profile.ServerURL, "/api/v1/agents/me", nil, nil, rc.Profile.Token, "")
		switch {
		case status == http.StatusOK:
			var me struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			if err := json.Unmarshal(response, &me); err != nil {
				checks = append(checks, doctorCheck{Name: "identity", Detail: "whoami 200 with an unreadable body"})
				fail(1)
			} else {
				checks = append(checks, doctorCheck{Name: "identity", OK: true, Detail: fmt.Sprintf("profile %q is %s (%s)", rc.ProfileName, me.Name, me.ID)})
			}
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			checks = append(checks, doctorCheck{Name: "identity", Detail: "credential rejected (exit 3): token invalid or rotated — re-read the profile, 'coord token rotate' from a holder, or register a new identity; do not register over this profile"})
			fail(3)
		case status == 0:
			checks = append(checks, doctorCheck{Name: "identity", Detail: "skipped: server unreachable"})
			fail(1)
		default:
			checks = append(checks, doctorCheck{Name: "identity", Detail: fmt.Sprintf("whoami returned status %d", status)})
			fail(1)
		}
	}

	// 4. User binding (optional but recommended before registering agents).
	if token := userToken(envs); token == "" {
		checks = append(checks, doctorCheck{Name: "user", OK: true, Detail: "no user credential: new agents will be unbound; 'coord user register --handle NAME' first if attribution matters"})
	} else if !serverUp {
		checks = append(checks, doctorCheck{Name: "user", Detail: "skipped: server unreachable"})
	} else {
		serverURL := ""
		if err == nil {
			serverURL = rc.Profile.ServerURL
		}
		status, response, _ := doJSON(context.Background(), client, probe, http.MethodGet, serverURL, "/api/v1/users/me", nil, nil, token, "")
		// doJSON sends the token as a Bearer header, which is exactly the
		// user-token transport (ADR 0021).
		switch {
		case status == http.StatusOK:
			var me struct {
				Handle string `json:"handle"`
			}
			_ = json.Unmarshal(response, &me)
			checks = append(checks, doctorCheck{Name: "user", OK: true, Detail: fmt.Sprintf("bound to user %q", me.Handle)})
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			checks = append(checks, doctorCheck{Name: "user", Detail: "user credential rejected: 'coord user rotate' or re-import; agents stay usable but unbound"})
			fail(3)
		default:
			checks = append(checks, doctorCheck{Name: "user", Detail: fmt.Sprintf("user lookup returned status %d", status)})
			fail(1)
		}
	}

	if g.JSON {
		body, _ := json.Marshal(map[string]any{"checks": checks})
		_, _ = stdout.Write(body)
		_, _ = fmt.Fprintln(stdout)
	} else {
		for _, c := range checks {
			mark := "ok  "
			if !c.OK {
				mark = "fail"
			}
			_, _ = fmt.Fprintf(stdout, "%s %-8s %s\n", mark, c.Name, c.Detail)
		}
	}
	return failClass, nil
}
