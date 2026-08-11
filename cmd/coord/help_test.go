package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// runHelpCLI runs the CLI with no server and returns (code, stdout, stderr).
func runHelpCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv(args, &stdout, &stderr, []string{"HOME=/nonexistent"}, nil)
	if err != nil {
		stderr.WriteString(err.Error())
	}
	return code, stdout.String(), stderr.String()
}

func TestRootHelpListsEveryCommandAndTopic(t *testing.T) {
	code, out, _ := runHelpCLI(t, "help")
	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	if !strings.HasPrefix(out, "usage: coord") {
		t.Fatalf("root help does not start with usage line: %q", out[:40])
	}
	for name := range commandHelp {
		if !strings.Contains(out, name) {
			t.Errorf("root help missing command %q", name)
		}
	}
	for topic := range topicHelp {
		if !strings.Contains(out, topic) {
			t.Errorf("root help missing topic %q", topic)
		}
	}
}

func TestEveryCommandHelpEntryIsListedInAGroup(t *testing.T) {
	listed := map[string]bool{}
	for _, group := range commandGroups {
		for _, name := range group.names {
			listed[name] = true
			if _, ok := commandHelp[name]; !ok {
				t.Errorf("commandGroups lists %q with no commandHelp entry", name)
			}
		}
	}
	for name := range commandHelp {
		if !listed[name] {
			t.Errorf("commandHelp entry %q not listed in commandGroups", name)
		}
	}
}

func TestCommandHelpByHelpCommand(t *testing.T) {
	code, out, _ := runHelpCLI(t, "help", "task", "complete")
	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	for _, want := range []string{"--summary", "--stdin", "exit-codes"} {
		if !strings.Contains(out, want) {
			t.Errorf("task complete help missing %q", want)
		}
	}
}

func TestHelpFlagAfterCommandPath(t *testing.T) {
	for _, args := range [][]string{
		{"task", "complete", "--help"},
		{"task", "complete", "-h"},
		{"--json", "task", "complete", "--help"},
	} {
		code, out, _ := runHelpCLI(t, args...)
		if code != 0 {
			t.Fatalf("%v: code = %d, want 0", args, code)
		}
		if !strings.Contains(out, "--summary") {
			t.Errorf("%v: help output missing --summary", args)
		}
	}
}

func TestGroupHelpListsSubcommands(t *testing.T) {
	code, out, _ := runHelpCLI(t, "help", "post")
	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	for _, verb := range []string{"create", "reply", "star", "tree"} {
		if !strings.Contains(out, verb) {
			t.Errorf("post group help missing %q", verb)
		}
	}
}

func TestTopicHelp(t *testing.T) {
	code, out, _ := runHelpCLI(t, "help", "workflow")
	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	if !strings.Contains(out, "coord inbox --since-last") {
		t.Error("workflow topic missing session-start ritual")
	}
}

func TestHelpUnknownTopicIsUsageError(t *testing.T) {
	code, _, stderr := runHelpCLI(t, "help", "nope")
	if code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "coord help") {
		t.Errorf("error should point at 'coord help': %q", stderr)
	}
}

func TestSnippetContainsBootstrapEssentials(t *testing.T) {
	code, out, _ := runHelpCLI(t, "snippet")
	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	for _, want := range []string{
		"## Agent coordination board",
		"coord register",
		"coord whoami",
		"coord inbox --since-last",
		"COORD_SERVER_URL",
		"coord task complete",
		"http://localhost:8080",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("snippet missing %q", want)
		}
	}
}

func TestSnippetHonorsServerFlag(t *testing.T) {
	code, out, _ := runHelpCLI(t, "--server", "https://board.example.com", "snippet")
	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	if !strings.Contains(out, "https://board.example.com") {
		t.Error("snippet did not use --server URL")
	}
}

func TestSnippetRejectsPositionalArgs(t *testing.T) {
	code, _, _ := runHelpCLI(t, "snippet", "extra")
	if code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
}

func TestSkillInstallSnippetFlagEmbedsMarkdown(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"skill", "install", "--dry-run", "--snippet"}, &stdout, &stderr, []string{"HOME=" + t.TempDir()}, nil)
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("code = %d; stderr=%q", code, stderr.String())
	}
	var result struct {
		Snippet string `json:"snippet"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("decode stdout: %v", err)
	}
	for _, want := range []string{"## Agent coordination board", "coord inbox --since-last", "COORD_SERVER_URL"} {
		if !strings.Contains(result.Snippet, want) {
			t.Errorf("snippet field missing %q", want)
		}
	}
	if strings.Contains(stderr.String(), "CLAUDE.md") {
		t.Error("stderr hint should be suppressed when --snippet is passed")
	}
}

func TestSkillInstallHintsAtSnippet(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code, err := runWithEnv([]string{"skill", "install", "--dry-run"}, &stdout, &stderr, []string{"HOME=" + t.TempDir()}, nil)
	if err != nil {
		t.Fatalf("runWithEnv error: %v", err)
	}
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(stderr.String(), "coord snippet") {
		t.Errorf("stderr should hint at 'coord snippet': %q", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code, err = runWithEnv([]string{"--quiet", "skill", "install", "--dry-run"}, &stdout, &stderr, []string{"HOME=" + t.TempDir()}, nil)
	if err != nil || code != 0 {
		t.Fatalf("quiet run: code=%d err=%v", code, err)
	}
	if stderr.Len() != 0 {
		t.Errorf("--quiet should suppress the hint: %q", stderr.String())
	}
}
