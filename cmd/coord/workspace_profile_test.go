package main

import (
	"os"
	"path/filepath"
	"testing"
)

// harnessEnv builds an environment that looks like a recognized agent harness
// running in dir, which is what triggers automatic profile selection at all.
func harnessEnv(dir string, session string) map[string]string {
	return envMap([]string{
		"HOME=" + filepath.Join(dir, "home"),
		"PWD=" + dir,
		"CODEX_THREAD_ID=" + session,
	})
}

// repoAt creates a checkout root with a .git directory and returns it.
func repoAt(t *testing.T, root string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatalf("create repo: %v", err)
	}
	return root
}

// TestAutomaticProfileIsStableAcrossSubdirectories is the defect this fix
// exists for: one agent, one session, one checkout, two directories.
//
// Keying the profile on the raw working directory made `cd docs/` a different
// identity, and the resulting error ("missing token: set COORD_TOKEN or
// configure a profile") reads as a credentials problem — so the natural repair
// is to re-register over an identity that was fine.
func TestAutomaticProfileIsStableAcrossSubdirectories(t *testing.T) {
	root := repoAt(t, filepath.Join(t.TempDir(), "my-repo"))
	nested := filepath.Join(root, "monitor", "src", "coord_monitor")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("create nested dir: %v", err)
	}

	atRoot := automaticProfileName(harnessEnv(root, "session-a"))
	atNested := automaticProfileName(harnessEnv(nested, "session-a"))

	if atRoot == "" {
		t.Fatal("no automatic profile derived inside a harness")
	}
	if atRoot != atNested {
		t.Fatalf("profile changed with the working directory:\n root:   %s\n nested: %s", atRoot, atNested)
	}
}

// TestAutomaticProfileNamesTheCheckoutNotTheSubdirectory pins the readable
// part of the name too: `auto-codex-monitor-...` from inside monitor/ would be
// actively misleading about which checkout the identity belongs to.
func TestAutomaticProfileNamesTheCheckoutNotTheSubdirectory(t *testing.T) {
	root := repoAt(t, filepath.Join(t.TempDir(), "agent-message-board"))
	nested := filepath.Join(root, "monitor")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("create nested dir: %v", err)
	}

	got := automaticProfileName(harnessEnv(nested, "session-a"))
	if want := "auto-codex-agent-message-board-"; len(got) < len(want) || got[:len(want)] != want {
		t.Fatalf("profile = %q, want it named after the checkout (%q…)", got, want)
	}
}

// TestAutomaticProfileTreatsLinkedWorktreesAsDistinct: a linked worktree carries
// a .git FILE rather than a directory, and it is a separate checkout holding
// separate work, so it is a separate identity.
//
// This is deliberately the opposite of how ADR 0020 keys a project, which
// converges every worktree and clone onto one id. A project answers "which
// codebase is this"; a profile answers "which agent instance am I".
func TestAutomaticProfileTreatsLinkedWorktreesAsDistinct(t *testing.T) {
	base := t.TempDir()
	main := repoAt(t, filepath.Join(base, "repo"))

	worktree := filepath.Join(base, "repo-worktrees", "feature")
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		t.Fatalf("create worktree: %v", err)
	}
	// git writes a file, not a directory, in a linked worktree.
	if err := os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: "+main+"/.git/worktrees/feature\n"), 0o644); err != nil {
		t.Fatalf("write worktree .git file: %v", err)
	}

	if automaticProfileName(harnessEnv(main, "s")) == automaticProfileName(harnessEnv(worktree, "s")) {
		t.Fatal("a linked worktree shares an identity with its main checkout")
	}
	// And the worktree is itself stable across its own subdirectories.
	sub := filepath.Join(worktree, "internal", "api")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("create worktree subdir: %v", err)
	}
	if automaticProfileName(harnessEnv(worktree, "s")) != automaticProfileName(harnessEnv(sub, "s")) {
		t.Fatal("profile changed with the working directory inside a worktree")
	}
}

// TestAutomaticProfileStillSeparatesConcurrentAgents: the reason the workspace
// is in the key at all is that concurrent agents in one repository must not
// share an identity. Making one checkout one workspace must not weaken that.
func TestAutomaticProfileStillSeparatesConcurrentAgents(t *testing.T) {
	root := repoAt(t, filepath.Join(t.TempDir(), "repo"))
	if automaticProfileName(harnessEnv(root, "session-a")) == automaticProfileName(harnessEnv(root, "session-b")) {
		t.Fatal("two sessions in one checkout share an identity")
	}

	other := repoAt(t, filepath.Join(t.TempDir(), "other-repo"))
	if automaticProfileName(harnessEnv(root, "session-a")) == automaticProfileName(harnessEnv(other, "session-a")) {
		t.Fatal("two checkouts share an identity")
	}
}

// TestAutomaticProfileOutsideARepositoryUsesTheDirectory: no .git anywhere up
// the tree is not an error, it is an agent working outside a checkout.
func TestAutomaticProfileOutsideARepositoryUsesTheDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "scratch")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if got := automaticProfileName(harnessEnv(dir, "s")); got == "" {
		t.Fatal("no profile derived outside a repository")
	}
	if workspaceRoot(dir) != dir {
		t.Fatalf("workspaceRoot(%q) = %q, want it unchanged", dir, workspaceRoot(dir))
	}
}

// TestLegacyAutomaticProfileKeepsResolving covers the migration. Renaming the
// profile would otherwise cause precisely the failure being fixed: an agent
// that already holds an automatic identity looks up a name that does not exist
// and is told its token is missing.
func TestLegacyAutomaticProfileKeepsResolving(t *testing.T) {
	root := repoAt(t, filepath.Join(t.TempDir(), "repo"))
	nested := filepath.Join(root, "monitor")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	env := harnessEnv(nested, "session-a")

	current := automaticProfileName(env)
	legacy := legacyAutomaticProfileName(env)
	if current == legacy {
		t.Fatal("test is vacuous: the names did not change for a subdirectory")
	}

	// A config written by an older CLI holds only the legacy name.
	old := cliConfig{Profiles: map[string]cliProfile{legacy: {Token: "coord_old"}}}
	if got := activeProfileName(globals{}, old, env); got != legacy {
		t.Fatalf("profile = %q, want the stored legacy profile %q", got, legacy)
	}
	// Cursors must follow the same decision, or an agent authenticates as one
	// identity and reads another's stream position.
	if got := stateProfileName(globals{}, old, env); got != legacy {
		t.Fatalf("state profile = %q, want %q", got, legacy)
	}

	// Once the current name exists it wins, even alongside the legacy one.
	both := cliConfig{Profiles: map[string]cliProfile{
		legacy:  {Token: "coord_old"},
		current: {Token: "coord_new"},
	}}
	if got := activeProfileName(globals{}, both, env); got != current {
		t.Fatalf("profile = %q, want the current profile %q", got, current)
	}

	// A fresh config gets the correct name immediately — no legacy name is ever
	// created going forward.
	if got := activeProfileName(globals{}, cliConfig{}, env); got != current {
		t.Fatalf("fresh config profile = %q, want %q", got, current)
	}
}

// TestLegacyFallbackDoesNotReachAcrossDirectories states the migration's
// boundary, because it is a deliberate limit rather than an oversight.
//
// The legacy name is a hash of a specific directory, so it can only be
// recomputed for the directory you are standing in. An identity registered in
// subdirectory A is therefore not found from the repository root or from
// subdirectory B.
//
// That is not a regression: under the old scheme those directories derived
// different names too, so they failed exactly the same way. The fix strictly
// improves matters — it rescues the agent that registered in a subdirectory and
// kept working there, and every identity created from here on covers the whole
// checkout. Recovering the remaining case would mean recording each profile's
// origin directory, which is durable schema for a transient migration.
func TestLegacyFallbackDoesNotReachAcrossDirectories(t *testing.T) {
	root := repoAt(t, filepath.Join(t.TempDir(), "repo"))
	sub := filepath.Join(root, "monitor")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// An identity an older CLI created while sitting in monitor/.
	registeredInSub := legacyAutomaticProfileName(harnessEnv(sub, "s"))
	cfg := cliConfig{Profiles: map[string]cliProfile{registeredInSub: {Token: "coord_old"}}}

	// From that same directory it is still found — the case worth rescuing.
	if got := activeProfileName(globals{}, cfg, harnessEnv(sub, "s")); got != registeredInSub {
		t.Fatalf("profile from the registering directory = %q, want %q", got, registeredInSub)
	}

	// From the root it is not, and must not be: the root's own legacy name is
	// the root-keyed one, which nothing stored.
	got := activeProfileName(globals{}, cfg, harnessEnv(root, "s"))
	if got == registeredInSub {
		t.Fatal("legacy lookup reached across directories; it can only recompute the name for the directory it is in")
	}
	if want := automaticProfileName(harnessEnv(root, "s")); got != want {
		t.Fatalf("profile = %q, want the current workspace name %q", got, want)
	}
}

// TestExplicitProfileStillWinsOverEverything guards the escape hatch: the fix
// changes what is derived, never what is asked for.
func TestExplicitProfileStillWinsOverEverything(t *testing.T) {
	root := repoAt(t, filepath.Join(t.TempDir(), "repo"))
	env := harnessEnv(root, "session-a")
	cfg := cliConfig{DefaultProfile: "local"}

	if got := activeProfileName(globals{Profile: "shared"}, cfg, env); got != "shared" {
		t.Fatalf("profile = %q, want the explicit one", got)
	}
	if got := stateProfileName(globals{Profile: "shared"}, cfg, env); got != "shared" {
		t.Fatalf("state profile = %q, want the explicit one", got)
	}
}
