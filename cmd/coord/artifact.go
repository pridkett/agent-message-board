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

type artifactAddOptions struct {
	title     string
	mediaType string
	kind      string
	taskID    *string
	postID    *string
	content   parsedBody
	ref       *string
}

func runArtifact(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: artifact requires a subcommand")
	}
	rc, err := resolve(g, env, true)
	if err != nil {
		return 2, err
	}
	switch args[0] {
	case "add":
		return runArtifactAdd(args[1:], rc, stdout, stderr, client)
	case "get":
		return runArtifactGet(args[1:], rc, stdout, stderr, client)
	case "list":
		return runArtifactList(args[1:], rc, stdout, stderr, client)
	case "archive", "unarchive":
		return runArchiveAction("artifact", args[0], args[1:], rc, stdout, stderr, client)
	default:
		return 2, fmt.Errorf("error: unknown artifact subcommand %q", args[0])
	}
}

func runArtifactAdd(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	opts, err := parseArtifactAddArgs(args)
	if err != nil {
		return 2, err
	}
	payload := map[string]any{
		"title":      opts.title,
		"kind":       opts.kind,
		"media_type": opts.mediaType,
	}
	attachProject(context.Background(), rc, client, payload)
	if opts.kind == "inline" {
		payload["content"] = opts.content.value
	} else {
		payload["ref"] = *opts.ref
	}
	if opts.taskID != nil {
		payload["task_id"] = *opts.taskID
	}
	if opts.postID != nil {
		payload["origin_post_id"] = *opts.postID
	}
	encoded, _ := json.Marshal(payload)
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodPost, rc.Profile.ServerURL, "/api/v1/artifacts", nil, encoded, rc.Profile.Token, uuid.NewString())
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runArtifactGet(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: artifact get requires ARTIFACT_ID")
	}
	artifactID, err := parseUUIDArg(args[0], "ARTIFACT_ID")
	if err != nil {
		return 2, err
	}
	rawContent := false
	for _, arg := range args[1:] {
		if arg != "--content" {
			return 2, fmt.Errorf("error: unknown artifact get flag %s", arg)
		}
		if rawContent {
			return 2, errors.New("error: --content may appear only once")
		}
		rawContent = true
	}
	path := "/api/v1/artifacts/" + artifactID
	if rawContent {
		path += "/content"
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, path, nil, nil, rc.Profile.Token, "")
	if rawContent && status >= 200 && status <= 299 {
		n, err := stdout.Write(response)
		if err != nil {
			return 1, fmt.Errorf("error: could not write artifact content: %w", err)
		}
		if n != len(response) {
			return 1, fmt.Errorf("error: could not write artifact content: %w", io.ErrShortWrite)
		}
		return 0, nil
	}
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runArtifactList(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	values, err := parseArtifactListFlags(args)
	if err != nil {
		return 2, err
	}
	applyProjectFilter(context.Background(), rc, client, values)
	applyArchiveFilter(rc, values)
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/artifacts", values, nil, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func parseArtifactAddArgs(args []string) (artifactAddOptions, error) {
	opts := artifactAddOptions{kind: "inline"}
	contentArgs := make([]string, 0, len(args))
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
			v, err := readValue()
			if err != nil {
				return opts, err
			}
			if opts.title != "" {
				return opts, errors.New("error: --title may appear only once")
			}
			opts.title = v
		case "--type":
			v, err := readValue()
			if err != nil {
				return opts, err
			}
			if opts.mediaType != "" {
				return opts, errors.New("error: --type may appear only once")
			}
			opts.mediaType = v
		case "--kind":
			v, err := readValue()
			if err != nil {
				return opts, err
			}
			if v != "inline" && v != "url" && v != "git" {
				return opts, errors.New("error: --kind must be inline, url, or git")
			}
			opts.kind = v
		case "--task", "--post":
			v, err := readValue()
			if err != nil {
				return opts, err
			}
			parsed, err := parseUUIDArg(v, strings.ToUpper(strings.TrimPrefix(name, "--"))+"_ID")
			if err != nil {
				return opts, err
			}
			if name == "--task" {
				opts.taskID = &parsed
			} else {
				opts.postID = &parsed
			}
		case "--content", "--content-file", "--stdin":
			var err error
			contentArgs, err = appendBodyFlag(contentArgs, name, value, hasValue, readValue)
			if err != nil {
				return opts, err
			}
		case "--ref":
			v, err := readValue()
			if err != nil {
				return opts, err
			}
			if opts.ref != nil {
				return opts, errors.New("error: --ref may appear only once")
			}
			opts.ref = &v
		default:
			return opts, fmt.Errorf("error: unknown artifact add flag %s", name)
		}
	}
	if strings.TrimSpace(opts.title) == "" {
		return opts, errors.New("error: --title is required")
	}
	if strings.TrimSpace(opts.mediaType) == "" {
		return opts, errors.New("error: --type is required")
	}
	content, err := parseBodyField(contentArgs, bodyField{inline: "--content", file: "--content-file"})
	if err != nil {
		return opts, err
	}
	opts.content = content
	switch opts.kind {
	case "inline":
		if opts.ref != nil {
			return opts, errors.New("error: --ref is forbidden for inline artifacts")
		}
		if !opts.content.set {
			return opts, errors.New("error: inline artifact requires --content, --content-file, or --stdin")
		}
	case "url", "git":
		if opts.content.set {
			return opts, fmt.Errorf("error: --content, --content-file, and --stdin are forbidden for %s artifacts", opts.kind)
		}
		if opts.ref == nil || strings.TrimSpace(*opts.ref) == "" {
			return opts, fmt.Errorf("error: %s artifact requires --ref", opts.kind)
		}
	}
	return opts, nil
}

func parseArtifactListFlags(args []string) (url.Values, error) {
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
		case "--task", "--author":
			v, err := readValue()
			if err != nil {
				return nil, err
			}
			if _, err := uuid.Parse(v); err != nil {
				return nil, fmt.Errorf("error: %s must be a UUID", name)
			}
			values.Set(strings.TrimPrefix(name, "--"), v)
		case "--kind":
			v, err := readValue()
			if err != nil {
				return nil, err
			}
			if v != "inline" && v != "url" && v != "git" {
				return nil, errors.New("error: --kind must be inline, url, or git")
			}
			values.Set("kind", v)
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
			return nil, fmt.Errorf("error: unknown artifact list flag %s", name)
		}
	}
	return values, nil
}
