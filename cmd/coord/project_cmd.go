package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// runProject implements `coord project` (ADR 0020).
func runProject(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: project requires a subcommand: show, list, or get")
	}
	switch args[0] {
	case "show":
		return runProjectShow(args[1:], g, stdout, stderr, env, client)
	case "list":
		return runProjectList(args[1:], g, stdout, stderr, env, client)
	case "get":
		return runProjectGet(args[1:], g, stdout, stderr, env, client)
	default:
		return 2, fmt.Errorf("error: unknown project subcommand %q", args[0])
	}
}

// runProjectShow resolves the working directory to a project, creating the
// project record if this is the first agent to work in this repository.
func runProjectShow(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) > 0 {
		return 2, fmt.Errorf("error: project show does not accept arguments")
	}
	rc, err := resolve(g, env, true)
	if err != nil {
		return 3, err
	}
	envm := envMap(env)

	explicit := rc.Globals.Project
	if explicit == "" {
		explicit = envm["COORD_PROJECT"]
	}
	if explicit == "" {
		explicit = rc.Profile.Project
	}

	ctx, cancel := context.WithTimeout(context.Background(), rc.Globals.Timeout)
	defer cancel()

	dir := workingDir(envm)
	key, ok := resolveProjectKey(ctx, execGit, dir, explicit)
	if !ok {
		// Not an error: no project is a normal state (ADR 0020 I-4).
		if rc.Globals.Quiet {
			return 4, nil
		}
		_, _ = fmt.Fprintln(stderr, "no project: not a git repository and no --project/COORD_PROJECT set")
		return 4, nil
	}

	// Get-or-create against the server (ADR 0020 D5); output matches every other
	// command: the response body verbatim.
	body, err := json.Marshal(map[string]string{"key": key.Key, "key_kind": key.KeyKind, "name": key.Name})
	if err != nil {
		return 1, fmt.Errorf("error: could not encode project request: %w", err)
	}
	status, response, replayed := doJSON(ctx, client, rc.Globals, http.MethodPost, rc.Profile.ServerURL,
		"/api/v1/projects", nil, body, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

// runProjectGet reads one project by UUID. Lookup by key goes through
// `project list --key`, because normalized remote-URL keys contain "/" and can
// never be a safe path segment (ADR 0020 D5).
func runProjectGet(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) != 1 {
		return 2, errors.New("error: project get requires exactly one PROJECT_ID")
	}
	if !looksLikeUUID(args[0]) {
		return 2, errors.New("error: project get requires a project UUID; use 'coord project list --key KEY' to look up by key")
	}
	return runSimpleGet(nil, g, stdout, stderr, env, client, "/api/v1/projects/"+args[0], true)
}

func runProjectList(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	query := url.Values{}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--key":
			if i+1 >= len(args) {
				return 2, errors.New("error: --key requires a value")
			}
			i++
			query.Set("key", args[i])
		case "--limit":
			if i+1 >= len(args) {
				return 2, errors.New("error: --limit requires a value")
			}
			i++
			query.Set("limit", args[i])
		default:
			return 2, fmt.Errorf("error: unknown flag %q for project list", args[i])
		}
	}
	rc, err := resolve(g, env, true)
	if err != nil {
		return 3, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), rc.Globals.Timeout)
	defer cancel()
	status, response, replayed := doJSON(ctx, client, rc.Globals, http.MethodGet, rc.Profile.ServerURL,
		"/api/v1/projects", query, nil, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func workingDir(env map[string]string) string {
	if dir := env["PWD"]; dir != "" {
		return dir
	}
	return "."
}
