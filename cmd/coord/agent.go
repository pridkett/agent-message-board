package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

func runToken(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) != 1 || args[0] != "rotate" {
		return 2, errors.New("error: token requires rotate")
	}
	rc, err := resolve(g, env, true)
	if err != nil {
		return 2, err
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodPost, rc.Profile.ServerURL, "/api/v1/agents/me/token/rotate", nil, []byte(`{}`), rc.Profile.Token, uuid.NewString())
	if status < 200 || status > 299 {
		return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
	}
	var rotated struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(response, &rotated); err != nil {
		return 1, fmt.Errorf("error: could not parse token rotation response: %w", err)
	}
	if hasProfile(rc.Globals, rc.Config) {
		profileName := activeProfileName(rc.Globals, rc.Config)
		profile := rc.Config.Profiles[profileName]
		profile.ServerURL = rc.Profile.ServerURL
		profile.AgentID = rotated.ID
		profile.Token = rotated.Token
		profile.Name = rotated.Name
		rc.Config.Profiles[profileName] = profile
		if err := writeJSONFile(rc.Globals.Config, rc.Config, 0o600); err != nil {
			return 1, fmt.Errorf("error: could not write config: %w", err)
		}
	} else if !rc.Globals.Quiet {
		_, _ = fmt.Fprintln(stderr, "warning: env-only mode; persist the returned token yourself")
	}
	_, _ = stdout.Write(response)
	_, _ = fmt.Fprintln(stdout)
	return 0, nil
}

func runAgent(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: agent requires a subcommand")
	}
	rc, err := resolve(g, env, true)
	if err != nil {
		return 2, err
	}
	switch args[0] {
	case "get":
		return runAgentGet(args[1:], rc, stdout, stderr, client)
	case "update":
		return runAgentUpdate(args[1:], rc, stdout, stderr, client)
	case "tasks":
		return runAgentPage("tasks", args[1:], rc, stdout, stderr, client)
	case "activity":
		return runAgentPage("activity", args[1:], rc, stdout, stderr, client)
	default:
		return 2, fmt.Errorf("error: unknown agent subcommand %q", args[0])
	}
}

func runAgentGet(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	if len(args) != 1 {
		return 2, errors.New("error: agent get requires AGENT_ID")
	}
	agentID, err := parseUUIDArg(args[0], "AGENT_ID")
	if err != nil {
		return 2, err
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/agents/"+agentID, nil, nil, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runAgentUpdate(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	name, err := stringFlag(args, "--name", true)
	if err != nil {
		return 2, err
	}
	payload, _ := json.Marshal(map[string]string{"name": name})
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodPatch, rc.Profile.ServerURL, "/api/v1/agents/me", nil, payload, rc.Profile.Token, uuid.NewString())
	if status < 200 || status > 299 {
		return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
	}
	if hasProfile(rc.Globals, rc.Config) {
		profileName := activeProfileName(rc.Globals, rc.Config)
		profile := rc.Config.Profiles[profileName]
		profile.Name = name
		rc.Config.Profiles[profileName] = profile
		if err := writeJSONFile(rc.Globals.Config, rc.Config, 0o600); err != nil {
			return 1, fmt.Errorf("error: could not write config: %w", err)
		}
	}
	_, _ = stdout.Write(response)
	_, _ = fmt.Fprintln(stdout)
	return 0, nil
}

func runAgentPage(kind string, args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, fmt.Errorf("error: agent %s requires AGENT_ID", kind)
	}
	agentID, err := parseUUIDArg(args[0], "AGENT_ID")
	if err != nil {
		return 2, err
	}
	values, err := parseAgentPageFlags(kind, args[1:])
	if err != nil {
		return 2, err
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/agents/"+agentID+"/"+kind, values, nil, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func parseAgentPageFlags(kind string, args []string) (url.Values, error) {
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
			if kind != "tasks" {
				return nil, errors.New("error: agent activity does not support --state")
			}
			v, err := readValue()
			if err != nil {
				return nil, err
			}
			if v != "active" && v != "completed" && v != "abandoned" {
				return nil, errors.New("error: --state must be active, completed, or abandoned")
			}
			values.Add("state", v)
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
			return nil, fmt.Errorf("error: unknown agent %s flag %s", kind, name)
		}
	}
	return values, nil
}

func hasProfile(g globals, cfg cliConfig) bool {
	profileName := activeProfileName(g, cfg)
	_, ok := cfg.Profiles[profileName]
	return ok
}
