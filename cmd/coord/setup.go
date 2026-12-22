package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type agentSetup struct {
	JimboFacilitator bool     `json:"jimbo_facilitator,omitempty"`
	Server           string   `json:"server"`
	Binary           string   `json:"binary"`
	Agents           []string `json:"agents"`
}

type setupFile struct {
	Agent         string `json:"agent"`
	Kind          string `json:"kind"`
	Path          string `json:"path"`
	Status        string `json:"status"`
	Backup        string `json:"backup,omitempty"`
	before, after []byte
}

func setupPath(env map[string]string) string {
	return filepath.Join(filepath.Dir(defaultConfigPath(env)), "setup.json")
}

func loadSetup(env map[string]string) (agentSetup, error) {
	var s agentSetup
	data, err := os.ReadFile(setupPath(env))
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil || json.Unmarshal(data, &s) != nil || s.validate() != nil {
		return agentSetup{}, errors.New("cannot read installed agent settings in coord/setup.json")
	}
	return s, nil
}

func (s agentSetup) validate() error {
	u, err := url.Parse(s.Server)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(s.Server, "#$\n\r{}") {
		return errors.New("setup needs an explicit http(s) --server URL without credentials, query or fragment")
	}
	if !filepath.IsAbs(s.Binary) || strings.ContainsAny(s.Binary, "$\r\n{}") {
		return errors.New("setup needs a stable absolute executable path without substitutions")
	}
	if len(s.Agents) == 0 {
		return errors.New("select at least one agent")
	}
	for i, a := range s.Agents {
		if !slices.Contains([]string{"codex", "claude", "opencode", "jimbo"}, a) || slices.Contains(s.Agents[:i], a) {
			return errors.New("select each agent once from codex,claude,opencode,jimbo")
		}
	}
	return nil
}

func runSetup(args []string, g globals, out io.Writer, env []string) (int, error) {
	values, flags, err := parseNamedFlags(args, []string{"--agents"}, []string{"--dry-run", "--jimbo-facilitator"})
	if err != nil {
		return 2, err
	}
	m := envMap(env)
	previous, err := loadSetup(m)
	if err != nil {
		return 1, err
	}
	s := previous
	if g.ServerSource == "flag" {
		s.Server = strings.TrimRight(g.ServerURL, "/")
	}
	if list, ok := values["--agents"]; ok {
		s.Agents = splitCSV(list)
	} else if len(s.Agents) == 0 {
		s.Agents = []string{"codex", "claude", "opencode"}
	}
	if flags["--jimbo-facilitator"] {
		if !slices.Contains(s.Agents, "jimbo") {
			return 2, errors.New("--jimbo-facilitator requires jimbo in --agents")
		}
		s.JimboFacilitator = true
	}
	s.Binary, err = os.Executable()
	if err != nil {
		return 1, err
	}
	if err = s.validate(); err != nil {
		return 2, err
	}
	installed := s
	installed.Agents = slices.Clone(s.Agents)
	for _, a := range previous.Agents {
		if !slices.Contains(s.Agents, a) {
			if previous.Binary != s.Binary || previous.Server != s.Server {
				return 2, errors.New("include all previously configured agents when changing binary or server")
			}
			installed.Agents = append(installed.Agents, a)
		}
	}
	files, err := s.plan(m, previous)
	if err != nil {
		return 1, err
	}
	data, _ := json.MarshalIndent(installed, "", "  ")
	record := setupFile{Agent: "coord", Kind: "settings", Path: setupPath(m)}
	err = record.prepare(func([]byte) ([]byte, error) { return append(data, '\n'), nil })
	if err != nil {
		return 1, err
	}
	files = append(files, record)
	if !flags["--dry-run"] {
		if err = applySetup(files); err != nil {
			return 1, err
		}
	}
	return writeLocalJSON(out, map[string]any{"setup": installed, "dry_run": flags["--dry-run"], "files": files})
}

type setupEdit func([]byte) ([]byte, error)

func (s agentSetup) plan(env map[string]string, prev agentSetup) ([]setupFile, error) {
	if !filepath.IsAbs(env["HOME"]) {
		return nil, errors.New("setup requires an absolute HOME")
	}
	var files []setupFile
	var problems []error
	add := func(agent, kind, path string, edit setupEdit) {
		f := setupFile{Agent: agent, Kind: kind, Path: path}
		if err := f.prepare(edit); err != nil {
			f.Status = "conflict"
			problems = append(problems, fmt.Errorf("%s %s (%s): %w", agent, kind, path, err))
		}
		files = append(files, f)
	}
	for _, a := range s.Agents {
		root := agentRoot(a, env)
		switch a {
		case "codex":
			add(a, "mcp", filepath.Join(root, "config.toml"), func(b []byte) ([]byte, error) { return s.codexConfig(b, prev) })
			add(a, "hooks", filepath.Join(root, "hooks.json"), s.hookConfig(a, prev))
		case "claude":
			path := filepath.Join(env["HOME"], ".claude.json")
			if env["CLAUDE_CONFIG_DIR"] != "" {
				path = filepath.Join(root, ".claude.json")
			}
			add(a, "mcp", path, s.jsonMCP(a, prev))
			add(a, "hooks", filepath.Join(root, "settings.json"), s.hookConfig(a, prev))
		case "opencode":
			path := filepath.Join(root, "opencode.json")
			if _, err := os.Lstat(path + "c"); !os.IsNotExist(err) {
				path += "c"
			}
			add(a, "mcp", path, s.jsonMCP(a, prev))
			add(a, "hooks", filepath.Join(root, "plugins", "coord.js"), managedFile(s.plugin(), prev.plugin()))
		case "jimbo":
			if s.JimboFacilitator {
				add(a, "facilitator", filepath.Join(root, "skills", "board-facilitator", "SKILL.md"), managedFile(facilitatorSkill, nil))
			}
			add(a, "mcp", filepath.Join(root, ".mcp.json"), s.jsonMCP(a, prev))
		}
		add(a, "skill", filepath.Join(root, "skills", coordinationSkillName, "SKILL.md"), func(b []byte) ([]byte, error) {
			// Upgrade exact released copies without overwriting local edits.
			switch fmt.Sprintf("%x", sha256.Sum256(b)) {
			case "69d67b952884aa6b42d64b4dcb2d70e08e961de48f9a8abdca69bd7687db5c2b",
				"e9f693c25991c536f48a3f8df2d1d02b201b4472e097857f8ad2b0fe7737e89d":
				return coordinationBoardSkill, nil
			}
			return managedFile(coordinationBoardSkill, nil)(b)
		})
	}
	return files, errors.Join(problems...)
}

func agentRoot(agent string, env map[string]string) string {
	key := map[string]string{"codex": "CODEX_HOME", "claude": "CLAUDE_CONFIG_DIR", "opencode": "OPENCODE_CONFIG_DIR"}[agent]
	if key != "" && env[key] != "" {
		return env[key]
	}
	if agent == "codex" || agent == "claude" {
		return filepath.Join(env["HOME"], "."+agent)
	}
	return filepath.Join(filepath.Dir(filepath.Dir(defaultConfigPath(env))), agent)
}

var errLocalEdits = errors.New("review existing customization before running setup")

func managedFile(want, previous []byte) setupEdit {
	return func(b []byte) ([]byte, error) {
		if len(b) > 0 && !bytes.Equal(b, want) && !bytes.Equal(b, previous) {
			return nil, errLocalEdits
		}
		return want, nil
	}
}

func readSetupFile(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("expected an absolute config path")
	}
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("expected a regular file")
	}
	return os.ReadFile(path)
}

func (f *setupFile) prepare(edit setupEdit) error {
	b, err := readSetupFile(f.Path)
	if err != nil {
		return err
	}
	f.before = b
	f.after, err = edit(bytes.Clone(b))
	if err != nil {
		return err
	}
	f.Status = "update"
	if b == nil {
		f.Status = "create"
	} else if bytes.Equal(b, f.after) {
		f.Status = "unchanged"
	}
	return nil
}

// Back up every changed original before replacing any files. Keep sensitive
// settings outside plugin directories and recheck for concurrent edits.
func applySetup(files []setupFile) error {
	var dir string
	for i, f := range files {
		if f.Status != "update" {
			continue
		}
		if dir == "" {
			root := filepath.Join(filepath.Dir(files[len(files)-1].Path), "backups")
			if err := os.MkdirAll(root, 0700); err != nil {
				return err
			}
			var err error
			dir, err = os.MkdirTemp(root, "setup-")
			if err != nil {
				return err
			}
		}
		files[i].Backup = filepath.Join(dir, f.Agent+"-"+f.Kind)
		if err := os.WriteFile(files[i].Backup, f.before, 0600); err != nil {
			return err
		}
	}
	for i, f := range files {
		if f.Status == "unchanged" {
			continue
		}
		if err := f.replace(f.before, f.after); err != nil {
			errs := []error{err}
			for j := i - 1; j >= 0; j-- {
				old := files[j]
				if old.Status != "unchanged" {
					errs = append(errs, old.replace(old.after, old.before))
				}
			}
			return errors.Join(errs...)
		}
	}
	return nil
}

func (f setupFile) replace(before, after []byte) error {
	dir := filepath.Dir(f.Path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".coord-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(after)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	current, err := readSetupFile(f.Path)
	if err != nil {
		return err
	}
	if (current == nil) != (before == nil) || !bytes.Equal(current, before) {
		return fmt.Errorf("settings changed concurrently: %s", f.Path)
	}
	if after == nil {
		return os.Remove(f.Path)
	}
	return os.Rename(tmp.Name(), f.Path)
}
