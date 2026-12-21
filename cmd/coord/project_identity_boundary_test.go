package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteIdentityPreservesRepositoryPathCase(t *testing.T) {
	for _, remote := range []string{"https://Git.Example/Team/Repo.git", "ssh://git@Git.Example:22/Team/Repo.git", "git@Git.Example:Team/Repo.git"} {
		if got := normalizeRemoteURL(remote); got != "git.example/Team/Repo" {
			t.Errorf("remote %q became %q, want host-only lowercasing", remote, got)
		}
	}
	if normalizeRemoteURL("https://git.example/team/Repo.git") == normalizeRemoteURL("https://git.example/team/repo.git") {
		t.Fatal("distinct case-sensitive repository paths collapsed")
	}
}

func TestRemoteIdentityDoesNotInventHostForLocalPath(t *testing.T) {
	for _, remote := range []string{"/tmp/repo.git", "../repo.git", "./repo.git", "local/repo.git", "repo.git", "file:///tmp/repo.git", "file://localhost/tmp/repo.git"} {
		if got := normalizeRemoteURL(remote); got != "" {
			t.Errorf("local remote %q invented hosted identity %q", remote, got)
		}
	}
}

func TestProjectUnknownShallowStateSkipsRoot(t *testing.T) {
	for _, state := range []string{"", "unknown", "FALSE", "false\ntrue"} {
		run := fakeGit(map[string]string{
			"rev-parse --is-inside-work-tree":   "true",
			"rev-parse --is-shallow-repository": state,
			"rev-list --max-parents=0 HEAD":     rootA,
			"config --get remote.origin.url":    "https://git.example/team/repo.git",
			"rev-parse --show-toplevel":         "/repo",
		})
		guarded := func(ctx context.Context, dir string, args ...string) (string, error) {
			if args[0] == "rev-list" {
				t.Error("unknown shallow state used possibly fabricated root")
			}
			return run(ctx, dir, args...)
		}
		key, ok := resolveProjectKey(context.Background(), guarded, "/repo", "")
		if !ok || key.KeyKind != "remote_url" || key.Key != "url:git.example/team/repo" {
			t.Errorf("state %q: key=%+v ok=%v", state, key, ok)
		}
	}
}

func TestExecGitIgnoresInheritedRepositoryOverride(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git unavailable")
	}
	first, second, home := t.TempDir(), t.TempDir(), t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(git, args...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git setup: %v: %s", err, out)
		}
	}
	for _, dir := range []string{first, second} {
		run("init", dir)
		run("-C", dir, "config", "remote.origin.url", "https://git.example/"+filepath.Base(dir)+".git")
	}
	t.Setenv("GIT_DIR", filepath.Join(second, ".git"))
	t.Setenv("GIT_WORK_TREE", second)
	out, err := execGit(context.Background(), first, "config", "--get", "remote.origin.url")
	if err != nil || !strings.Contains(out, filepath.Base(first)) {
		t.Fatalf("probe followed inherited repository: out=%q err=%v", out, err)
	}
}
