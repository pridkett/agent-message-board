package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
)

// Inspect the files the hosts will read, never launch programs found in them.
func agentChecks(g *globals, env map[string]string) ([]doctorCheck, error) {
	s, err := loadSetup(env)
	if err != nil {
		return nil, err
	}
	if s.Server == "" {
		return nil, errors.New("no installed integrations, run coord setup --server URL first")
	}
	var checks []doctorCheck
	if g.ServerSource == "flag" && !sameBoard(g.ServerURL, s.Server) {
		checks = append(checks, doctorCheck{Name: "endpoint", Detail: "--server differs from installed agent settings", Next: "Run coord setup with the intended board."})
	} else {
		g.ServerURL = s.Server
		g.ServerSource = "setup"
	}
	if v := env["COORD_SERVER_URL"]; v != "" && !sameBoard(v, s.Server) {
		checks = append(checks, doctorCheck{Name: "environment", Warning: true, Detail: "COORD_SERVER_URL differs from the installed board. Hooks and MCP pin --server. Update the shell for CLI use."})
	}
	binary, err := os.Executable()
	if err != nil {
		return nil, err
	}
	checks = append(checks, doctorCheck{Name: "binary", OK: binary == s.Binary, Detail: s.Binary})
	files, problem := s.plan(env, s)
	if len(files) == 0 && problem != nil {
		return nil, problem
	}
	for _, agent := range s.Agents {
		row := doctorCheck{Name: agent, OK: true}
		var fields []string
		for _, f := range files {
			if f.Agent != agent {
				continue
			}
			status := map[string]string{"unchanged": "ok", "update": "stale", "create": "missing", "conflict": "conflict"}[f.Status]
			fields = append(fields, f.Kind+"="+status)
			if status != "ok" {
				row.OK = false
				row.Next = "Review local edits and run coord setup --dry-run."
			}
		}
		if agent == "jimbo" {
			fields = append(fields, "hooks=unsupported")
		}
		row.Detail = strings.Join(fields, " ")
		checks = append(checks, row)
	}
	return checks, nil
}

func readiness(g globals, server string) doctorCheck {
	ctx, cancel := context.WithTimeout(context.Background(), g.Timeout)
	defer cancel()
	c := doctorCheck{Name: "ready", Detail: "/readyz unavailable"}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, buildURL(server, "/readyz", nil), nil)
	if err != nil {
		return c
	}
	resp, err := g.httpClient.Do(req)
	if err == nil {
		_ = resp.Body.Close()
		c.OK = resp.StatusCode == http.StatusOK
		c.Detail = fmt.Sprintf("/readyz HTTP %d", resp.StatusCode)
	}
	return c
}
