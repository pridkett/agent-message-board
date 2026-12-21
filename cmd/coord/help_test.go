package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

var ansiEscapes = regexp.MustCompile(`\x1b\[[0-9;]*m`)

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
		"http://localhost:17431",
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

func TestHelpHasNoANSIWhenNotATTY(t *testing.T) {
	for _, args := range [][]string{
		{"help"},
		{"help", "workflow"},
		{"help", "task", "complete"},
		{"task", "--help"},
	} {
		code, out, _ := runHelpCLI(t, args...)
		if code != 0 {
			t.Fatalf("%v: code = %d", args, code)
		}
		if strings.Contains(out, "\x1b[") {
			t.Errorf("%v: output contains ANSI escapes despite non-TTY stdout", args)
		}
	}
}

func TestShouldColor(t *testing.T) {
	cases := []struct {
		name    string
		isTTY   bool
		noColor bool
		env     map[string]string
		want    bool
	}{
		{"tty-plain-env", true, false, map[string]string{}, true},
		{"not-a-tty", false, false, map[string]string{}, false},
		{"no-color-flag", true, true, map[string]string{}, false},
		{"NO_COLOR-env", true, false, map[string]string{"NO_COLOR": "1"}, false},
		{"dumb-term", true, false, map[string]string{"TERM": "dumb"}, false},
		{"real-term", true, false, map[string]string{"TERM": "xterm-256color"}, true},
	}
	for _, tc := range cases {
		if got := shouldColor(tc.isTTY, tc.noColor, tc.env); got != tc.want {
			t.Errorf("%s: shouldColor = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestIsTTYWriterRejectsNonFiles(t *testing.T) {
	if isTTYWriter(&bytes.Buffer{}) {
		t.Error("bytes.Buffer should not be a TTY")
	}
	f, err := os.CreateTemp(t.TempDir(), "not-a-tty")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if isTTYWriter(f) {
		t.Error("regular file should not be a TTY")
	}
}

func TestColorizedRenderingUsesANSI(t *testing.T) {
	s := ansiStyles()
	root := rootHelp(s)
	if !strings.Contains(root, "\x1b[1m") || !strings.Contains(root, "\x1b[0m") {
		t.Error("colorized root help missing bold/reset sequences")
	}
	if !strings.Contains(root, s.accent+fmt.Sprintf("%-16s", "task create")) {
		t.Error("colorized root help should accent padded command names")
	}
	cmd := renderCommandHelp("task complete", s)
	if !strings.Contains(cmd, s.accent+"--summary") {
		t.Error("colorized command help should accent flag names")
	}
	topic := colorizeBlock(topicHelp["workflow"].text, s)
	if !strings.HasPrefix(topic, s.title+"Agent workflow"+s.reset) {
		t.Error("colorized topic should style its title line")
	}
	if !strings.Contains(topic, s.accent) {
		t.Error("colorized topic should accent command columns")
	}
}

func TestColorizedAndPlainHelpSameVisibleText(t *testing.T) {
	stripped := ansiEscapes.ReplaceAllString(rootHelp(ansiStyles()), "")
	if stripped != rootHelp(plainStyles()) {
		t.Error("stripping ANSI from colorized root help should yield the plain rendering")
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
