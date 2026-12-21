package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// The user credential lives in its own file, deliberately NOT inside
// config.json (ADR 0021 D4, I-7).
//
// config.json accumulates automatic per-workspace, per-session AGENT profiles,
// so copying it to a second machine would put one agent token in two places and
// two concurrently running agents would write under one identity. user.json is
// machine-independent and is the supported thing to carry. Nesting the user
// credential inside config.json would make the wrong action the convenient one.
type userCredential struct {
	Version     int    `json:"version"`
	ServerURL   string `json:"server_url,omitempty"`
	UserID      string `json:"user_id"`
	Handle      string `json:"handle"`
	DisplayName string `json:"display_name,omitempty"`
	Token       string `json:"token,omitempty"`
}

func defaultUserPath(env map[string]string) string {
	root := env["XDG_CONFIG_HOME"]
	if root == "" {
		home := env["HOME"]
		if home == "" {
			home = "."
		}
		root = filepath.Join(home, ".config")
	}
	return filepath.Join(root, "coord", "user.json")
}

func loadUserCredential(env map[string]string) (userCredential, bool) {
	raw, err := os.ReadFile(defaultUserPath(env))
	if err != nil {
		return userCredential{}, false
	}
	var cred userCredential
	if err := json.Unmarshal(raw, &cred); err != nil {
		return userCredential{}, false
	}
	return cred, cred.UserID != ""
}

// userToken resolves the active user credential. COORD_USER_TOKEN overrides the
// file, which keeps ADR 0004 I-6 true: a CLI driven purely by environment
// variables stays fully functional with no config files present.
func userToken(env map[string]string, server string) string {
	if token := env["COORD_USER_TOKEN"]; token != "" {
		return token
	}
	cred, ok := loadUserCredential(env)
	if !ok || !sameBoard(cred.ServerURL, server) {
		return ""
	}
	return cred.Token
}

func runUser(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: user requires a subcommand: register, whoami, rotate, export, or import")
	}
	switch args[0] {
	case "register":
		return runUserRegister(args[1:], g, stdout, stderr, env, client)
	case "whoami":
		return runUserAuthedGet(args[1:], g, stdout, stderr, env, client, "/api/v1/users/me")
	case "rotate":
		return runUserRotate(args[1:], g, stdout, stderr, env, client)
	case "export":
		return runUserExport(args[1:], g, stdout, stderr, env)
	case "import":
		return runUserImport(args[1:], g, stdout, stderr, env, client)
	default:
		return 2, fmt.Errorf("error: unknown user subcommand %q", args[0])
	}
}

func runUserRegister(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	values, _, err := parseNamedFlags(args, []string{"--handle", "--display-name"}, nil)
	if err != nil {
		return 2, err
	}
	handle := values["--handle"]
	if strings.TrimSpace(handle) == "" {
		return 2, errors.New("error: --handle is required")
	}
	displayName := values["--display-name"]
	rc, err := resolve(g, env, false)
	if err != nil {
		return 2, err
	}
	if strings.TrimSpace(rc.Profile.ServerURL) == "" {
		return 2, errors.New("error: user register requires --server or COORD_SERVER_URL")
	}

	payload := map[string]any{"handle": handle}
	if displayName != "" {
		payload["display_name"] = displayName
	}
	body, _ := json.Marshal(payload)

	if err := checkBoard(g, rc.Profile.ServerURL); err != nil {
		return 1, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), rc.Globals.Timeout)
	defer cancel()
	status, response, replayed := doJSON(ctx, client, rc.Globals, http.MethodPost, rc.Profile.ServerURL,
		"/api/v1/users", nil, body, "", "")
	if status < 200 || status > 299 {
		return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
	}

	var created struct {
		ID          string `json:"id"`
		Handle      string `json:"handle"`
		DisplayName string `json:"display_name"`
		Token       string `json:"token"`
	}
	if err := json.Unmarshal(response, &created); err != nil {
		return 1, fmt.Errorf("error: could not parse user registration response: %w", err)
	}

	envm := envMap(env)
	path := defaultUserPath(envm)
	if existing, ok := loadUserCredential(envm); ok && existing.UserID != created.ID && !rc.Globals.Quiet {
		_, _ = fmt.Fprintf(stderr, "warning: replacing existing user credential %s at %s\n", existing.UserID, path)
	}
	cred := userCredential{
		Version:     1,
		ServerURL:   rc.Profile.ServerURL,
		UserID:      created.ID,
		Handle:      created.Handle,
		DisplayName: created.DisplayName,
		Token:       created.Token,
	}
	if err := writeJSONFile(path, cred, 0o600); err != nil {
		return 1, fmt.Errorf("error: could not write user credential: %w", err)
	}
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runUserAuthedGet(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client, path string) (int, error) {
	if len(args) > 0 {
		return 2, fmt.Errorf("error: unexpected argument %q", args[0])
	}
	rc, err := resolve(g, env, false)
	if err != nil {
		return 2, err
	}
	token := userToken(envMap(env), rc.Profile.ServerURL)
	if token == "" {
		return 3, errors.New("error: no user credential; run 'coord user register --handle NAME' or set COORD_USER_TOKEN")
	}
	if err := checkBoard(g, rc.Profile.ServerURL); err != nil {
		return 1, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), rc.Globals.Timeout)
	defer cancel()
	status, response, replayed := doJSON(ctx, client, rc.Globals, http.MethodGet, rc.Profile.ServerURL, path, nil, nil, token, "")
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

func runUserRotate(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	if len(args) > 0 {
		return 2, fmt.Errorf("error: unexpected argument %q", args[0])
	}
	rc, err := resolve(g, env, false)
	if err != nil {
		return 2, err
	}
	envm := envMap(env)
	token := userToken(envm, rc.Profile.ServerURL)
	if token == "" {
		return 3, errors.New("error: no user credential to rotate")
	}
	if err := checkBoard(g, rc.Profile.ServerURL); err != nil {
		return 1, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), rc.Globals.Timeout)
	defer cancel()
	status, response, replayed := doJSON(ctx, client, rc.Globals, http.MethodPost, rc.Profile.ServerURL,
		"/api/v1/users/me/token/rotate", nil, nil, token, "")
	if status < 200 || status > 299 {
		return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
	}
	var rotated struct {
		ID          string `json:"id"`
		Handle      string `json:"handle"`
		DisplayName string `json:"display_name"`
		Token       string `json:"token"`
	}
	if err := json.Unmarshal(response, &rotated); err != nil {
		return 1, fmt.Errorf("error: could not parse rotation response: %w", err)
	}
	cred, _ := loadUserCredential(envm)
	cred.Version = 1
	cred.UserID = rotated.ID
	cred.Handle = rotated.Handle
	cred.DisplayName = rotated.DisplayName
	cred.Token = rotated.Token
	if cred.ServerURL == "" {
		cred.ServerURL = rc.Profile.ServerURL
	}
	if err := writeJSONFile(defaultUserPath(envm), cred, 0o600); err != nil {
		return 1, fmt.Errorf("error: could not write rotated credential: %w", err)
	}
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}

// runUserExport writes the credential for transfer to another machine. The
// token is omitted unless --include-token, and including it warns on stderr —
// a warning, never a prompt, since ADR 0010 I-1 forbids interactivity.
func runUserExport(args []string, g globals, stdout, stderr io.Writer, env []string) (int, error) {
	includeToken := false
	outPath := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--include-token":
			includeToken = true
		case "--out":
			if i+1 >= len(args) {
				return 2, errors.New("error: --out requires a value")
			}
			i++
			outPath = args[i]
		default:
			return 2, fmt.Errorf("error: unknown flag %q for user export", args[i])
		}
	}
	envm := envMap(env)
	cred, ok := loadUserCredential(envm)
	if !ok {
		return 4, errors.New("error: no user credential to export")
	}
	if !includeToken {
		cred.Token = ""
	} else if !g.Quiet {
		_, _ = fmt.Fprintln(stderr, "warning: output contains a live user credential; treat it as a secret")
	}
	encoded, err := json.MarshalIndent(cred, "", "  ")
	if err != nil {
		return 1, fmt.Errorf("error: could not encode credential: %w", err)
	}
	if outPath == "" {
		_, _ = fmt.Fprintln(stdout, string(encoded))
		return 0, nil
	}
	if err := writeJSONFile(outPath, cred, 0o600); err != nil {
		return 1, fmt.Errorf("error: could not write %s: %w", outPath, err)
	}
	return 0, nil
}

// runUserImport installs a credential copied from another machine. It verifies
// against the server before writing, and refuses to overwrite a DIFFERENT user
// without --force.
func runUserImport(args []string, g globals, stdout, stderr io.Writer, env []string, client *http.Client) (int, error) {
	force := false
	source := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--force":
			force = true
		case strings.HasPrefix(args[i], "--"):
			return 2, fmt.Errorf("error: unknown flag %q for user import", args[i])
		case source == "":
			source = args[i]
		default:
			return 2, errors.New("error: user import accepts exactly one PATH or -")
		}
	}
	if source == "" {
		return 2, errors.New("error: user import requires a PATH or - to read from stdin")
	}

	var raw []byte
	var err error
	if source == "-" {
		raw, err = io.ReadAll(os.Stdin)
	} else {
		raw, err = os.ReadFile(source)
	}
	if err != nil {
		return 1, fmt.Errorf("error: could not read credential: %w", err)
	}
	var cred userCredential
	if err := json.Unmarshal(raw, &cred); err != nil {
		return 2, fmt.Errorf("error: credential is not valid JSON: %w", err)
	}
	if cred.UserID == "" || cred.Token == "" {
		return 2, errors.New("error: credential must carry user_id and token; re-export with --include-token")
	}

	envm := envMap(env)
	if existing, ok := loadUserCredential(envm); ok && existing.UserID != cred.UserID && !force {
		return 5, fmt.Errorf("error: a different user credential (%s) is already installed; pass --force to replace it", existing.UserID)
	}

	rc, err := resolve(g, env, false)
	if err != nil {
		return 2, err
	}
	serverURL := rc.Profile.ServerURL
	if serverURL == "" {
		serverURL = cred.ServerURL
	}
	if serverURL == "" {
		return 2, errors.New("error: user import requires --server, COORD_SERVER_URL, or a server_url in the credential")
	}
	if cred.ServerURL != "" && !sameBoard(cred.ServerURL, serverURL) {
		return 2, errors.New("board_changed: use the original board for this user")
	}
	// Verify before writing: an unverifiable credential is worse than none,
	// because it fails later and further from the cause.
	if err := checkBoard(g, rc.Profile.ServerURL); err != nil {
		return 1, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), rc.Globals.Timeout)
	defer cancel()
	status, response, replayed := doJSON(ctx, client, rc.Globals, http.MethodGet, serverURL, "/api/v1/users/me", nil, nil, cred.Token, "")
	if status < 200 || status > 299 {
		return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
	}

	cred.Version = 1
	cred.ServerURL = serverURL
	if err := writeJSONFile(defaultUserPath(envm), cred, 0o600); err != nil {
		return 1, fmt.Errorf("error: could not write user credential: %w", err)
	}
	return handleHTTPResult(status, response, replayed, stdout, stderr, rc.Globals.Quiet), nil
}
