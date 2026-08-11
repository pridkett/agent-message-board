package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// fakeGit returns a gitRunner serving canned output keyed by the joined argv.
func fakeGit(responses map[string]string) gitRunner {
	return func(_ context.Context, _ string, args ...string) (string, error) {
		key := strings.Join(args, " ")
		out, ok := responses[key]
		if !ok {
			return "", errors.New("git: no such command in fake: " + key)
		}
		return out, nil
	}
}

const (
	rootA = "4f3a9c1000000000000000000000000000000000"
	rootB = "0a1b2c3000000000000000000000000000000000"
)

func TestResolveProjectKeyUsesRootCommit(t *testing.T) {
	run := fakeGit(map[string]string{
		"rev-parse --is-inside-work-tree":   "true",
		"rev-parse --is-shallow-repository": "false",
		"rev-list --max-parents=0 HEAD":     rootA,
		"rev-parse --show-toplevel":         "/home/dev/agent-message-board",
	})
	key, ok := resolveProjectKey(context.Background(), run, "/home/dev/agent-message-board", "")
	if !ok {
		t.Fatal("expected a project key")
	}
	if key.Key != "git:"+rootA {
		t.Fatalf("key = %q, want git:%s", key.Key, rootA)
	}
	if key.KeyKind != "root_commit" {
		t.Fatalf("key_kind = %q, want root_commit", key.KeyKind)
	}
}

// A linked worktree reports the main clone's root commit, which is exactly why
// root-commit derivation makes every worktree resolve to one project
// (ADR 0020 I-3, I-6).
func TestResolveProjectKeyIsIdenticalAcrossWorktreeAndClone(t *testing.T) {
	worktree := fakeGit(map[string]string{
		"rev-parse --is-inside-work-tree":   "true",
		"rev-parse --is-shallow-repository": "false",
		"rev-list --max-parents=0 HEAD":     rootA,
		"rev-parse --show-toplevel":         "/home/dev/worktrees/feature-x",
	})
	clone := fakeGit(map[string]string{
		"rev-parse --is-inside-work-tree":   "true",
		"rev-parse --is-shallow-repository": "false",
		"rev-list --max-parents=0 HEAD":     rootA,
		"rev-parse --show-toplevel":         "/tmp/fresh-clone",
	})
	a, okA := resolveProjectKey(context.Background(), worktree, "/home/dev/worktrees/feature-x", "")
	b, okB := resolveProjectKey(context.Background(), clone, "/tmp/fresh-clone", "")
	if !okA || !okB {
		t.Fatal("expected both to resolve")
	}
	if a.Key != b.Key {
		t.Fatalf("worktree key %q != clone key %q; they must share one project", a.Key, b.Key)
	}
}

// A shallow clone's apparent root commit is an artifact of the truncation
// depth, so tier 1 must be skipped entirely or CI would mint a second project
// for the same repository (ADR 0020 D2).
func TestResolveProjectKeySkipsRootCommitOnShallowClone(t *testing.T) {
	run := fakeGit(map[string]string{
		"rev-parse --is-inside-work-tree":   "true",
		"rev-parse --is-shallow-repository": "true",
		"rev-list --max-parents=0 HEAD":     "deadbeef00000000000000000000000000000000",
		"config --get remote.origin.url":    "git@github.com:pwagstro/agent-message-board.git",
		"rev-parse --show-toplevel":         "/ci/checkout",
	})
	key, ok := resolveProjectKey(context.Background(), run, "/ci/checkout", "")
	if !ok {
		t.Fatal("expected a project key")
	}
	if key.KeyKind != "remote_url" {
		t.Fatalf("key_kind = %q, want remote_url on a shallow clone", key.KeyKind)
	}
	if key.Key != "url:github.com/pwagstro/agent-message-board" {
		t.Fatalf("key = %q", key.Key)
	}
}

// Git's traversal order for multiple roots is not a stable contract, so the
// smallest SHA is chosen to keep the key reproducible (ADR 0020 D2).
func TestEarliestRootCommitIsDeterministicWithMultipleRoots(t *testing.T) {
	forward := fakeGit(map[string]string{"rev-list --max-parents=0 HEAD": rootA + "\n" + rootB})
	reverse := fakeGit(map[string]string{"rev-list --max-parents=0 HEAD": rootB + "\n" + rootA})
	a, okA := earliestRootCommit(context.Background(), forward, ".")
	b, okB := earliestRootCommit(context.Background(), reverse, ".")
	if !okA || !okB {
		t.Fatal("expected both to resolve")
	}
	if a != b {
		t.Fatalf("root commit depends on git output order: %q vs %q", a, b)
	}
	if a != rootB {
		t.Fatalf("root = %q, want the lexicographically smallest %q", a, rootB)
	}
}

// ADR 0020 I-4: an underivable project is a normal outcome, never an error.
func TestResolveProjectKeyOutsideGitRepository(t *testing.T) {
	run := fakeGit(map[string]string{})
	if _, ok := resolveProjectKey(context.Background(), run, "/tmp/not-a-repo", ""); ok {
		t.Fatal("expected no project outside a git repository")
	}
}

func TestNormalizeRemoteURL(t *testing.T) {
	cases := map[string]string{
		"git@github.com:pwagstro/agent-message-board.git":      "github.com/pwagstro/agent-message-board",
		"https://github.com/pwagstro/agent-message-board.git":  "github.com/pwagstro/agent-message-board",
		"https://GitHub.com/pwagstro/agent-message-board":      "github.com/pwagstro/agent-message-board",
		"ssh://git@github.com:22/pwagstro/agent-message-board": "github.com/pwagstro/agent-message-board",
		"https://user:pass@github.com/pwagstro/board.git":      "github.com/pwagstro/board",
		"https://github.com/pwagstro/agent-message-board/":     "github.com/pwagstro/agent-message-board",
		"": "",
	}
	for input, want := range cases {
		if got := normalizeRemoteURL(input); got != want {
			t.Errorf("normalizeRemoteURL(%q) = %q, want %q", input, got, want)
		}
	}
}

// ssh and https remotes for one repository must agree, or the fallback tier
// would split a project by clone protocol.
func TestNormalizeRemoteURLAgreesAcrossProtocols(t *testing.T) {
	ssh := normalizeRemoteURL("git@github.com:pwagstro/agent-message-board.git")
	https := normalizeRemoteURL("https://github.com/pwagstro/agent-message-board.git")
	if ssh != https || ssh == "" {
		t.Fatalf("ssh %q != https %q", ssh, https)
	}
}

func TestResolveProjectKeyExplicitOverridesGit(t *testing.T) {
	run := fakeGit(map[string]string{
		"rev-parse --is-inside-work-tree":   "true",
		"rev-parse --is-shallow-repository": "false",
		"rev-list --max-parents=0 HEAD":     rootA,
	})
	key, ok := resolveProjectKey(context.Background(), run, "/repo", "My Service")
	if !ok {
		t.Fatal("expected a project key")
	}
	if key.KeyKind != "explicit" || key.Key != "name:my-service" {
		t.Fatalf("key = %q kind = %q, want name:my-service/explicit", key.Key, key.KeyKind)
	}
}

func TestLooksLikeUUID(t *testing.T) {
	if !looksLikeUUID("019ff11d-2e08-7182-b917-bd2798756573") {
		t.Fatal("expected a valid UUID to be recognized")
	}
	for _, bad := range []string{"", "not-a-uuid", "019ff11d2e087182b917bd2798756573"} {
		if looksLikeUUID(bad) {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}
