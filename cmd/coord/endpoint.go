package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"
)

func buildVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				return "dev+" + setting.Value
			}
		}
	}
	return version
}

// A product marker catches wrong ports. It is not proof of server identity.
func checkBoard(g globals, raw string) error {
	ctx, cancel := context.WithTimeout(context.Background(), min(g.Timeout, 5*time.Second))
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", buildURL(raw, "/healthz", nil), nil)
	if err != nil {
		return errors.New("invalid board URL")
	}
	resp, err := g.httpClient.Do(req)
	if err != nil {
		return &exitCodeError{1, "board_unreachable: server unreachable. Check the configured board URL."}
	}
	defer func() { _ = resp.Body.Close() }()
	var health struct {
		Status  string
		Product string
		API     string `json:"api_version"`
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if resp.StatusCode != 200 || err != nil || len(body) > 4096 || json.Unmarshal(body, &health) != nil || health.Status != "ok" || health.Product != "agent-message-board" || health.API != "v1" {
		return &exitCodeError{1, fmt.Sprintf("board_mismatch: unrecognized /healthz (HTTP %d). Check the board URL or upgrade the server first.", resp.StatusCode)}
	}
	return nil
}

func sameBoard(a, b string) bool { return strings.TrimRight(a, "/") == strings.TrimRight(b, "/") }

func boardOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "unconfigured"
	}
	return u.Scheme + "://" + u.Host
}

func (rc resolvedConfig) agentBound() bool {
	return rc.Env["COORD_TOKEN"] != "" || rc.Profile.Token == "" || sameBoard(rc.Profile.ServerURL, rc.Config.Profiles[rc.ProfileName].ServerURL)
}
