package main

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

//go:embed embedded/coordination-board/SKILL.md
var coordinationBoardSkill []byte

//go:embed embedded/board-facilitator/SKILL.md
var facilitatorSkill []byte

const coordinationSkillName = "coordination-board"

type skillInstallTarget struct {
	Agent      string `json:"agent"`
	Scope      string `json:"scope"`
	Path       string `json:"path"`
	Status     string `json:"status"`
	Overwrites bool   `json:"overwrites"`
}

type skillInstallSpec struct {
	Agent       string
	GlobalRoot  string
	ProjectRoot string
}

var skillInstallSpecs = []skillInstallSpec{
	{Agent: "codex", GlobalRoot: ".codex/skills", ProjectRoot: ".codex/skills"},
	{Agent: "jimbo", GlobalRoot: ".config/jimbo/skills", ProjectRoot: ".jimbo/skills"},
	{Agent: "opencode", GlobalRoot: ".config/opencode/skills", ProjectRoot: ".opencode/skills"},
	{Agent: "claude", GlobalRoot: ".claude/skills", ProjectRoot: ".claude/skills"},
	{Agent: "antigravity", GlobalRoot: ".gemini/config/skills", ProjectRoot: ".agents/skills"},
	{Agent: "muse", GlobalRoot: ".muse/skills", ProjectRoot: ".muse/skills"},
	{Agent: "gemini-cli", GlobalRoot: ".gemini/skills", ProjectRoot: ".gemini/skills"},
}

func runSkill(args []string, g globals, stdout, stderr io.Writer, env []string) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("error: skill requires a subcommand")
	}
	switch args[0] {
	case "install":
		return runSkillInstall(args[1:], g, stdout, stderr, env)
	default:
		return 2, fmt.Errorf("error: unknown skill subcommand %q", args[0])
	}
}

func runSkillInstall(args []string, g globals, stdout, stderr io.Writer, env []string) (int, error) {
	opts, err := parseSkillInstallArgs(args)
	if err != nil {
		return 2, err
	}
	targets, err := resolveSkillInstallTargets(opts, envMap(env))
	if err != nil {
		return 2, err
	}
	for i := range targets {
		status, overwrites, err := installCoordinationSkill(targets[i].Path, opts.dryRun, opts.force)
		if err != nil {
			return 1, err
		}
		targets[i].Status = status
		targets[i].Overwrites = overwrites
	}
	result := map[string]any{
		"skill":   coordinationSkillName,
		"targets": targets,
	}
	if opts.snippet {
		result["snippet"] = renderSnippet(snippetServerURL(g, env))
	}
	code, err := writeLocalJSON(stdout, result)
	if err == nil && !opts.snippet && !g.Quiet {
		_, _ = fmt.Fprintln(stderr, "next: add the coordination section to this project's CLAUDE.md/AGENTS.md — run 'coord snippet >> AGENTS.md', or re-run with --snippet to include it in the JSON output")
	}
	return code, err
}

type skillInstallOptions struct {
	agents  []string
	scope   string
	dryRun  bool
	force   bool
	snippet bool
}

func parseSkillInstallArgs(args []string) (skillInstallOptions, error) {
	opts := skillInstallOptions{scope: "global"}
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
		case "--agent":
			v, err := readValue()
			if err != nil {
				return opts, err
			}
			opts.agents = append(opts.agents, splitCSV(v)...)
		case "--all":
			opts.agents = append(opts.agents, "all")
		case "--scope":
			v, err := readValue()
			if err != nil {
				return opts, err
			}
			if v != "global" && v != "project" {
				return opts, errors.New("error: --scope must be global or project")
			}
			opts.scope = v
		case "--dry-run":
			opts.dryRun = true
		case "--force":
			opts.force = true
		case "--snippet":
			opts.snippet = true
		default:
			return opts, fmt.Errorf("error: unknown skill install flag %s", name)
		}
	}
	if len(opts.agents) == 0 {
		opts.agents = []string{"all"}
	}
	return opts, nil
}

func resolveSkillInstallTargets(opts skillInstallOptions, env map[string]string) ([]skillInstallTarget, error) {
	agents, err := expandSkillInstallAgents(opts.agents)
	if err != nil {
		return nil, err
	}
	targets := make([]skillInstallTarget, 0, len(agents))
	for _, agent := range agents {
		spec, ok := skillInstallSpecByAgent(agent)
		if !ok {
			return nil, fmt.Errorf("error: unsupported agent %q; supported agents: %s", agent, strings.Join(supportedSkillInstallAgents(), ", "))
		}
		root := spec.GlobalRoot
		switch agent {
		case "jimbo", "opencode", "codex", "claude":
			root = filepath.Join(agentRoot(agent, env), "skills")
		}
		if opts.scope == "project" {
			root = spec.ProjectRoot
		}
		targets = append(targets, skillInstallTarget{
			Agent: agent,
			Scope: opts.scope,
			Path:  filepath.Join(resolveSkillRoot(root, opts.scope, env), coordinationSkillName, "SKILL.md"),
		})
	}
	return targets, nil
}

func expandSkillInstallAgents(agents []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, agent := range agents {
		if agent == "" {
			continue
		}
		if agent == "all" {
			for _, supported := range supportedSkillInstallAgents() {
				if !seen[supported] {
					out = append(out, supported)
					seen[supported] = true
				}
			}
			continue
		}
		if !seen[agent] {
			out = append(out, agent)
			seen[agent] = true
		}
	}
	if len(out) == 0 {
		return nil, errors.New("error: skill install requires at least one agent")
	}
	return out, nil
}

func skillInstallSpecByAgent(agent string) (skillInstallSpec, bool) {
	for _, spec := range skillInstallSpecs {
		if spec.Agent == agent {
			return spec, true
		}
	}
	return skillInstallSpec{}, false
}

func supportedSkillInstallAgents() []string {
	agents := make([]string, 0, len(skillInstallSpecs))
	for _, spec := range skillInstallSpecs {
		agents = append(agents, spec.Agent)
	}
	slices.Sort(agents)
	return agents
}

func resolveSkillRoot(root, scope string, env map[string]string) string {
	if filepath.IsAbs(root) {
		return root
	}
	if scope == "project" {
		return root
	}
	home := env["HOME"]
	if home == "" {
		home = "."
	}
	return filepath.Join(home, root)
}

func installCoordinationSkill(path string, dryRun, force bool) (string, bool, error) {
	existing, err := os.ReadFile(path)
	if err == nil {
		if string(existing) == string(coordinationBoardSkill) {
			return "unchanged", false, nil
		}
		if !force {
			if dryRun {
				return "would-conflict", true, nil
			}
			return "", true, fmt.Errorf("error: %s already exists with different content; pass --force to overwrite", path)
		}
		if dryRun {
			return "would-overwrite", true, nil
		}
		if err := os.WriteFile(path, coordinationBoardSkill, 0o644); err != nil {
			return "", true, fmt.Errorf("error: could not write skill: %w", err)
		}
		return "overwritten", true, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", false, fmt.Errorf("error: could not inspect skill target: %w", err)
	}
	if dryRun {
		return "would-install", false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", false, fmt.Errorf("error: could not create skill directory: %w", err)
	}
	if err := os.WriteFile(path, coordinationBoardSkill, 0o644); err != nil {
		return "", false, fmt.Errorf("error: could not write skill: %w", err)
	}
	return "installed", false, nil
}
