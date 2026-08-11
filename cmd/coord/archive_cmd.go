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

// runArchiveAction implements `coord {post,task,artifact} {archive,unarchive}`.
//
// The rationale is optional to the server but the skill and ADR 0024 D4 both
// direct agents to supply one: an unexplained disappearance from search results
// is indistinguishable from a bug.
func runArchiveAction(resource, verb string, args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, fmt.Errorf("error: %s %s requires an ID", resource, verb)
	}
	id, err := parseUUIDArg(args[0], "ID")
	if err != nil {
		return 2, err
	}
	reason, err := parseBodyField(args[1:], bodyField{inline: "--reason", file: "--reason-file"})
	if err != nil {
		return 2, err
	}

	var body []byte
	if reason.set && strings.TrimSpace(reason.value) != "" {
		body, err = json.Marshal(map[string]string{"detail": reason.value})
		if err != nil {
			return 1, fmt.Errorf("error: could not encode reason: %w", err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), rc.Globals.Timeout)
	defer cancel()
	path := "/api/v1/" + resource + "s/" + id + "/" + verb
	status, response, replayed := doJSON(ctx, client, rc.Globals, http.MethodPost, rc.Profile.ServerURL,
		path, nil, body, rc.Profile.Token, uuid.NewString())
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

// runGrant implements `coord grant` (ADR 0022 D6).
func runGrant(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: grant requires a subcommand: add, list, or revoke")
	}
	rc, err := resolve(g, env, true)
	if err != nil {
		return 3, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), rc.Globals.Timeout)
	defer cancel()

	switch args[0] {
	case "add":
		var grantee, project string
		rest := args[1:]
		for i := 0; i < len(rest); i++ {
			switch rest[i] {
			case "--to":
				if i+1 >= len(rest) {
					return 2, errors.New("error: --to requires a value")
				}
				i++
				grantee = rest[i]
			case "--project":
				if i+1 >= len(rest) {
					return 2, errors.New("error: --project requires a value")
				}
				i++
				project = rest[i]
			default:
				return 2, fmt.Errorf("error: unknown flag %q for grant add", rest[i])
			}
		}
		if grantee == "" {
			return 2, errors.New("error: grant add requires --to AGENT_ID")
		}
		payload := map[string]any{"grantee_agent_id": grantee}
		if project != "" {
			payload["project_id"] = project
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return 1, fmt.Errorf("error: could not encode grant: %w", err)
		}
		status, response, replayed := doJSON(ctx, client, rc.Globals, http.MethodPost, rc.Profile.ServerURL,
			"/api/v1/curation-grants", nil, body, grantToken(rc), uuid.NewString())
		return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil

	case "list":
		query := url.Values{}
		rest := args[1:]
		for i := 0; i < len(rest); i++ {
			switch rest[i] {
			case "--mine":
				// default: grants this principal issued
			case "--to":
				if i+1 >= len(rest) {
					return 2, errors.New("error: --to requires a value")
				}
				i++
				query.Set("grantee", rest[i])
			case "--held":
				// grants held by this agent: what may I curate?
				query.Set("grantee", rc.Profile.AgentID)
			default:
				return 2, fmt.Errorf("error: unknown flag %q for grant list", rest[i])
			}
		}
		token := grantToken(rc)
		if query.Get("grantee") != "" {
			// A grantee query is an ordinary authenticated read.
			token = rc.Profile.Token
		}
		status, response, replayed := doJSON(ctx, client, rc.Globals, http.MethodGet, rc.Profile.ServerURL,
			"/api/v1/curation-grants", query, nil, token, "")
		return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil

	case "revoke":
		if len(args) != 2 {
			return 2, errors.New("error: grant revoke requires exactly one GRANT_ID")
		}
		id, err := parseUUIDArg(args[1], "GRANT_ID")
		if err != nil {
			return 2, err
		}
		status, response, replayed := doJSON(ctx, client, rc.Globals, http.MethodDelete, rc.Profile.ServerURL,
			"/api/v1/curation-grants/"+id, nil, nil, grantToken(rc), "")
		if status == http.StatusNoContent {
			return 0, nil
		}
		return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil

	default:
		return 2, fmt.Errorf("error: unknown grant subcommand %q", args[0])
	}
}

// grantToken returns the AGENT token even though a grant is conceptually an act
// of the durable human principal.
//
// Grant creation is wrapped in the idempotency middleware, whose keys are scoped
// (agent_id, key) per ADR 0011 D1 — so it authenticates with the agent parser
// and a coordu_ token cannot pass through it at all. The server closes the gap
// instead: resolveGrantor maps a bound agent to its user, so a bound agent
// delegates as its human and one grant still covers every identity that human
// owns (ADR 0022 D6). Sending the agent token everywhere keeps that uniform.
func grantToken(rc resolvedConfig) string {
	return rc.Profile.Token
}
