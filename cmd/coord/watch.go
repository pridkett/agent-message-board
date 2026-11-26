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

type watchTarget struct {
	Type string
	ID   string
	Text string
}

type watchRecord struct {
	ID         string  `json:"id"`
	TargetType string  `json:"target_type"`
	TargetID   *string `json:"target_id"`
	TargetText *string `json:"target_text"`
}

// The server caps an agent at 1,000 watches, normally five pages at limit 200.
// Leave room for concurrent changes, but fail rather than scan indefinitely.
// Cursors remain opaque: the bound does not inspect or compare their values.
const watchRemovePageLimit = 10

func runWatch(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: watch requires a subcommand")
	}
	rc, err := resolve(g, env, true)
	if err != nil {
		return 2, err
	}
	switch args[0] {
	case "add":
		return runWatchAdd(args[1:], rc, stdout, stderr, client)
	case "remove":
		return runWatchRemove(args[1:], rc, stdout, stderr, client)
	case "list":
		return runWatchList(args[1:], rc, stdout, stderr, client)
	default:
		return 2, fmt.Errorf("error: unknown watch subcommand %q", args[0])
	}
}

func runWatchAdd(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	target, err := parseWatchTarget(args)
	if err != nil {
		return 2, err
	}
	body := map[string]any{"target_type": target.Type}
	if target.Text != "" {
		body["target_text"] = target.Text
	} else {
		body["target_id"] = target.ID
	}
	payload, _ := json.Marshal(body)
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodPost, rc.Profile.ServerURL, "/api/v1/watches", nil, payload, rc.Profile.Token, uuid.NewString())
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runWatchList(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	values, err := parseLimitCursorFlags(args)
	if err != nil {
		return 2, err
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/watches", values, nil, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runWatchRemove(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	target, err := parseWatchTarget(args)
	if err != nil {
		return 2, err
	}
	if target.Type == "post" {
		resolved, code, err := resolvePostWatchTarget(target.ID, rc, stdout, stderr, client)
		if err != nil || code != 0 {
			return code, err
		}
		target.ID = resolved
	}
	watchID, code, err := findWatchID(target, rc, stdout, stderr, client)
	if err != nil || code != 0 {
		return code, err
	}
	if watchID == nil {
		return writeLocalJSON(stdout, map[string]any{"deleted": true, "watch_id": nil})
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodDelete, rc.Profile.ServerURL, "/api/v1/watches/"+*watchID, nil, nil, rc.Profile.Token, "")
	if status == http.StatusNotFound {
		return writeLocalJSON(stdout, map[string]any{"deleted": true, "watch_id": *watchID})
	}
	if status < 200 || status > 299 {
		return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
	}
	return writeLocalJSON(stdout, map[string]any{"deleted": true, "watch_id": *watchID})
}

func resolvePostWatchTarget(postID string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (string, int, error) {
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/posts/"+postID, nil, nil, rc.Profile.Token, "")
	if status < 200 || status > 299 {
		return "", handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
	}
	var post struct {
		RootPostID string `json:"root_post_id"`
	}
	if err := json.Unmarshal(response, &post); err != nil {
		return "", 1, fmt.Errorf("error: could not parse post response: %w", err)
	}
	if post.RootPostID == "" {
		return "", 1, errors.New("error: post response did not include root_post_id")
	}
	return post.RootPostID, 0, nil
}

func findWatchID(target watchTarget, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (*string, int, error) {
	values := url.Values{"limit": []string{"200"}}
	for range watchRemovePageLimit {
		status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/watches", values, nil, rc.Profile.Token, "")
		if status < 200 || status > 299 {
			return nil, handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
		}
		var page struct {
			Items      []watchRecord `json:"items"`
			NextCursor *string       `json:"next_cursor"`
			HasMore    *bool         `json:"has_more"`
		}
		if err := json.Unmarshal(response, &page); err != nil {
			return nil, 1, fmt.Errorf("error: could not parse watch list response: %w", err)
		}
		if page.Items == nil || page.HasMore == nil || page.NextCursor == nil {
			return nil, 1, errors.New("error: incomplete watch list response: items, has_more and next_cursor must be non-null")
		}
		if *page.HasMore && *page.NextCursor == "" {
			return nil, 1, errors.New("error: incomplete watch list response: has_more requires a continuation cursor")
		}
		// Validate the entire page before selecting a match or declaring absence.
		// A malformed record must not be silently skipped or become a DELETE path.
		for _, watch := range page.Items {
			if uuid.Validate(watch.ID) != nil {
				return nil, 1, errors.New("error: malformed watch list response: invalid watch ID")
			}
			switch watch.TargetType {
			case "task", "agent", "post":
				if watch.TargetID == nil || uuid.Validate(*watch.TargetID) != nil || watch.TargetText != nil {
					return nil, 1, errors.New("error: malformed watch list response: invalid entity target")
				}
			case "tag", "query":
				if watch.TargetText == nil || strings.TrimSpace(*watch.TargetText) == "" || watch.TargetID != nil {
					return nil, 1, errors.New("error: malformed watch list response: invalid text target")
				}
			default:
				return nil, 1, errors.New("error: malformed watch list response: unknown target type")
			}
		}
		for _, watch := range page.Items {
			if watch.TargetType != target.Type {
				continue
			}
			if target.Text != "" {
				if watch.TargetText != nil && *watch.TargetText == target.Text {
					return &watch.ID, 0, nil
				}
				continue
			}
			if watch.TargetID != nil && *watch.TargetID == target.ID {
				return &watch.ID, 0, nil
			}
		}
		if !*page.HasMore {
			return nil, 0, nil
		}
		values.Set("cursor", *page.NextCursor)
	}
	return nil, 1, fmt.Errorf("error: watch removal scan exceeded %d list pages; absence is unconfirmed, retry the command", watchRemovePageLimit)
}

func parseWatchTarget(args []string) (watchTarget, error) {
	if len(args) != 2 {
		return watchTarget{}, errors.New("error: pass exactly one of --task, --agent, --post, --tag, or --query")
	}
	flag, value := args[0], args[1]
	switch flag {
	case "--task", "--agent", "--post":
		parsed, err := parseUUIDArg(value, "TARGET_ID")
		if err != nil {
			return watchTarget{}, err
		}
		return watchTarget{Type: strings.TrimPrefix(flag, "--"), ID: parsed}, nil
	case "--tag", "--query":
		if strings.TrimSpace(value) == "" {
			return watchTarget{}, fmt.Errorf("error: %s requires a non-empty value", flag)
		}
		// ADR 0019: tags are stored lowercase, but queries are stored verbatim.
		// Removal must resolve the same identity that creation stores.
		if flag == "--tag" {
			value = strings.ToLower(value)
		}
		return watchTarget{Type: strings.TrimPrefix(flag, "--"), Text: value}, nil
	default:
		return watchTarget{}, errors.New("error: pass exactly one of --task, --agent, --post, --tag, or --query")
	}
}
