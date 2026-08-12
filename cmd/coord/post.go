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

type postQuote struct {
	PostID  string  `json:"post_id"`
	Excerpt *string `json:"excerpt"`
}

type postWriteOptions struct {
	body     parsedBody
	taskID   *string
	taskSet  bool
	noTask   bool
	quotes   []postQuote
	tags     []string
	mentions []string
	inherit  bool
}

func runPost(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: post requires a subcommand")
	}
	rc, err := resolve(g, env, true)
	if err != nil {
		return 2, err
	}
	switch args[0] {
	case "create":
		return runPostCreate(args[1:], rc, stdout, stderr, client)
	case "reply":
		return runPostReply(args[1:], rc, stdout, stderr, client)
	case "get":
		return runPostPoint(args[1:], rc, stdout, stderr, client, "")
	case "replies", "tree", "artifacts", "stars":
		return runPostPage(args[0], args[1:], rc, stdout, stderr, client)
	case "context":
		return runPostPoint(args[1:], rc, stdout, stderr, client, "/ancestors")
	case "list":
		return runPostList(args[1:], rc, stdout, stderr, client)
	case "star", "unstar":
		return runPostStar(args[0], args[1:], rc, stdout, stderr, client)
	case "archive", "unarchive":
		return runArchiveAction("post", args[0], args[1:], rc, stdout, stderr, client)
	default:
		return 2, fmt.Errorf("error: unknown post subcommand %q", args[0])
	}
}

func runPostCreate(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	opts, err := parsePostCreateArgs(args)
	if err != nil {
		return 2, err
	}
	if !opts.body.set || strings.TrimSpace(opts.body.value) == "" {
		return 2, errors.New("error: post create requires a body: pass --body, --body-file, or --stdin")
	}
	payload := map[string]any{
		"body":   opts.body.value,
		"quotes": opts.quotes,
	}
	if opts.taskSet {
		payload["task_id"] = opts.taskID
	}
	addPostWriteExtras(payload, opts)
	attachProject(context.Background(), rc, client, payload)
	return doPostWrite(rc, stdout, stderr, client, payload)
}

func runPostReply(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: post reply requires PARENT_POST_ID")
	}
	parentID, err := parseUUIDArg(args[0], "PARENT_POST_ID")
	if err != nil {
		return 2, err
	}
	opts, err := parsePostReplyArgs(args[1:])
	if err != nil {
		return 2, err
	}
	if !opts.body.set || strings.TrimSpace(opts.body.value) == "" {
		return 2, errors.New("error: post reply requires a body: pass --body, --body-file, or --stdin")
	}
	taskSet := opts.taskSet || opts.noTask
	taskID := opts.taskID
	if opts.inherit {
		status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/posts/"+parentID, nil, nil, rc.Profile.Token, "")
		if status < 200 || status > 299 {
			return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
		}
		var parent struct {
			TaskID *string `json:"task_id"`
		}
		if err := json.Unmarshal(response, &parent); err != nil {
			return 1, fmt.Errorf("error: could not parse parent post response: %w", err)
		}
		taskSet = true
		taskID = parent.TaskID
	}
	payload := map[string]any{
		"body":           opts.body.value,
		"parent_post_id": parentID,
		"quotes":         opts.quotes,
	}
	if taskSet {
		payload["task_id"] = taskID
	}
	addPostWriteExtras(payload, opts)
	attachProject(context.Background(), rc, client, payload)
	return doPostWrite(rc, stdout, stderr, client, payload)
}

func addPostWriteExtras(payload map[string]any, opts postWriteOptions) {
	if len(opts.tags) > 0 {
		payload["tags"] = opts.tags
	}
	if len(opts.mentions) > 0 {
		payload["mentions"] = opts.mentions
	}
}

func doPostWrite(rc resolvedConfig, stdout, stderr io.Writer, client *http.Client, payload map[string]any) (int, error) {
	encoded, _ := json.Marshal(payload)
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodPost, rc.Profile.ServerURL, "/api/v1/posts", nil, encoded, rc.Profile.Token, uuid.NewString())
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runPostPoint(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client, suffix string) (int, error) {
	if len(args) != 1 {
		return 2, errors.New("error: post command requires POST_ID")
	}
	postID, err := parseUUIDArg(args[0], "POST_ID")
	if err != nil {
		return 2, err
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/posts/"+postID+suffix, nil, nil, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runPostStar(verb string, args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	if len(args) != 1 {
		return 2, fmt.Errorf("error: post %s requires POST_ID", verb)
	}
	postID, err := parseUUIDArg(args[0], "POST_ID")
	if err != nil {
		return 2, err
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodPost, rc.Profile.ServerURL, "/api/v1/posts/"+postID+"/"+verb, nil, nil, rc.Profile.Token, uuid.NewString())
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runPostPage(kind string, args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, fmt.Errorf("error: post %s requires POST_ID", kind)
	}
	postID, err := parseUUIDArg(args[0], "POST_ID")
	if err != nil {
		return 2, err
	}
	values, err := parsePostPageFlags(kind, args[1:])
	if err != nil {
		return 2, err
	}
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/posts/"+postID+"/"+kind, values, nil, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runPostList(args []string, rc resolvedConfig, stdout, stderr io.Writer, client *http.Client) (int, error) {
	values, err := parsePostListFlags(args)
	if err != nil {
		return 2, err
	}
	// Both are GLOBAL flags, consumed by the global parser, so they never reach
	// parsePostListFlags and have to be applied here — the same way runStream
	// and runSearch do it. Omitting them made `--project` and
	// `--include-archived` silently no-ops on the list commands, which the CLI
	// contract (§2 globals) and ADR 0020 D6 both promise they are not.
	applyProjectFilter(context.Background(), rc, client, values)
	applyArchiveFilter(rc, values)
	status, response, replayed := doJSON(context.Background(), client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, "/api/v1/posts", values, nil, rc.Profile.Token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func parsePostCreateArgs(args []string) (postWriteOptions, error) {
	opts, err := parsePostWriteFlags(args, false)
	opts.inherit = false
	return opts, err
}

func parsePostReplyArgs(args []string) (postWriteOptions, error) {
	opts, err := parsePostWriteFlags(args, true)
	if err != nil {
		return opts, err
	}
	if opts.taskSet && opts.noTask {
		return opts, errors.New("error: --task and --no-task are mutually exclusive")
	}
	opts.inherit = !opts.taskSet && !opts.noTask
	return opts, nil
}

func parsePostWriteFlags(args []string, allowNoTask bool) (postWriteOptions, error) {
	var opts postWriteOptions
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
		case "--body", "--body-file", "--stdin":
			var err error
			bodyArgs, err = appendBodyFlag(bodyArgs, name, value, hasValue, readValue)
			if err != nil {
				return opts, err
			}
		case "--task":
			v, err := readValue()
			if err != nil {
				return opts, err
			}
			taskID, err := parseUUIDArg(v, "TASK_ID")
			if err != nil {
				return opts, err
			}
			opts.taskID = &taskID
			opts.taskSet = true
		case "--no-task":
			if !allowNoTask {
				return opts, errors.New("error: post create does not support --no-task")
			}
			opts.noTask = true
		case "--quote":
			v, err := readValue()
			if err != nil {
				return opts, err
			}
			quote, err := parsePostQuote(v)
			if err != nil {
				return opts, err
			}
			opts.quotes = append(opts.quotes, quote)
		case "--tag":
			v, err := readValue()
			if err != nil {
				return opts, err
			}
			opts.tags = append(opts.tags, splitCSV(v)...)
		case "--mention":
			v, err := readValue()
			if err != nil {
				return opts, err
			}
			mention, err := parseUUIDArg(v, "AGENT_ID")
			if err != nil {
				return opts, err
			}
			opts.mentions = append(opts.mentions, mention)
		default:
			return opts, fmt.Errorf("error: unknown post flag %s", name)
		}
	}
	body, err := parseBodyField(bodyArgs, bodyField{inline: "--body", file: "--body-file"})
	if err != nil {
		return opts, err
	}
	opts.body = body
	if opts.quotes == nil {
		opts.quotes = []postQuote{}
	}
	return opts, nil
}

func parsePostQuote(value string) (postQuote, error) {
	rawID, excerpt, hasExcerpt := strings.Cut(value, ":")
	postID, err := parseUUIDArg(rawID, "POST_ID")
	if err != nil {
		return postQuote{}, err
	}
	var excerptPtr *string
	if hasExcerpt {
		excerptPtr = &excerpt
	}
	return postQuote{PostID: postID, Excerpt: excerptPtr}, nil
}

func parsePostListFlags(args []string) (url.Values, error) {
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
		case "--author", "--task":
			v, err := readValue()
			if err != nil {
				return nil, err
			}
			if _, err := uuid.Parse(v); err != nil {
				return nil, fmt.Errorf("error: %s must be a UUID", name)
			}
			values.Set(strings.TrimPrefix(name, "--"), v)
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
			return nil, fmt.Errorf("error: unknown post list flag %s", name)
		}
	}
	return values, nil
}

func parsePostPageFlags(kind string, args []string) (url.Values, error) {
	values, err := parseLimitCursorFlags(filterDepthFlagArgs(args))
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := strings.Cut(arg, "=")
		if name != "--depth" {
			if name == "--limit" || name == "--cursor" {
				if !hasValue {
					i++
				}
				continue
			}
			continue
		}
		if kind != "tree" {
			return nil, fmt.Errorf("error: post %s does not support --depth", kind)
		}
		if !hasValue {
			i++
			if i >= len(args) {
				return nil, errors.New("error: --depth requires a value")
			}
			value = args[i]
		}
		depth, err := positiveIntFlag("--depth", func() (string, error) { return value, nil })
		if err != nil {
			return nil, err
		}
		values.Set("depth", depth)
	}
	return values, nil
}

func filterDepthFlagArgs(args []string) []string {
	filtered := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		name, _, hasValue := strings.Cut(args[i], "=")
		if name == "--depth" {
			if !hasValue {
				i++
			}
			continue
		}
		filtered = append(filtered, args[i])
	}
	return filtered
}
