package commands

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// hookRepo creates a git repository with an initial commit and returns its root.
func hookRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@test.com"},
		{"config", "user.name", "Test"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	return dir
}

// writeHookConfig writes the minimal config the hook reads.
func writeHookConfig(t *testing.T, repo, mode string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(repo, ".dingles"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"_documentation":{"storage_mode":"prose that looks like a value"},"storage_mode":"` + mode + `"}`
	if err := os.WriteFile(filepath.Join(repo, ".dingles", "config.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runGitIn(t *testing.T, repo string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
}

// TestHookBlockedIgnoresDocumentationProse is the regression for ding-a2: the
// old shell hook read the first "storage_mode" match in the file, which is the
// _documentation entry, so it never recognised current mode and allowed every
// push. Reading the struct cannot make that mistake.
func TestHookBlockedIgnoresDocumentationProse(t *testing.T) {
	repo := hookRepo(t)
	writeHookConfig(t, repo, "current")

	events := filepath.Join(repo, ".dingles", "events.jsonl")
	if err := os.WriteFile(events, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, repo, "add", ".dingles")
	runGitIn(t, repo, "commit", "-m", "issues")

	t.Run("CleanLogIsAllowed", func(t *testing.T) {
		blocked, status := HookBlocked(repo)
		if blocked {
			t.Fatalf("clean event log blocked a push: %s", status)
		}
	})

	t.Run("UncommittedLogIsBlocked", func(t *testing.T) {
		if err := os.WriteFile(events, []byte("{}\n{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		blocked, status := HookBlocked(repo)
		if !blocked {
			t.Fatal("a modified event log must block the push")
		}
		if !strings.Contains(status, "events.jsonl") {
			t.Errorf("status %q does not name the event log", status)
		}
	})
}

// TestHookBlockedAllowsBranchModeAndMissingConfig verifies the hook stays out of
// the way where there is nothing to check: branch mode keeps issues off the code
// branch, and an uninitialized repository has no policy at all.
func TestHookBlockedAllowsBranchModeAndMissingConfig(t *testing.T) {
	t.Run("BranchMode", func(t *testing.T) {
		repo := hookRepo(t)
		writeHookConfig(t, repo, "branch")
		events := filepath.Join(repo, ".dingles", "events.jsonl")
		if err := os.WriteFile(events, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if blocked, status := HookBlocked(repo); blocked {
			t.Fatalf("branch mode blocked a push: %s", status)
		}
	})

	t.Run("NoConfig", func(t *testing.T) {
		repo := hookRepo(t)
		if blocked, status := HookBlocked(repo); blocked {
			t.Fatalf("uninitialized repo blocked a push: %s", status)
		}
	})

	t.Run("CorruptConfig", func(t *testing.T) {
		repo := hookRepo(t)
		if err := os.MkdirAll(filepath.Join(repo, ".dingles"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".dingles", "config.json"), []byte("{not json"), 0o644); err != nil {
			t.Fatal(err)
		}
		if blocked, status := HookBlocked(repo); blocked {
			t.Fatalf("corrupt config blocked a push: %s", status)
		}
	})
}

// TestHookMessageNamesTheFix keeps the blocked-push output actionable: the whole
// point of blocking is that the next command is obvious.
func TestHookMessageNamesTheFix(t *testing.T) {
	message := HookMessage("/repo", "M .dingles/events.jsonl")
	for _, want := range []string{"uncommitted", "git add .dingles/events.jsonl", "M .dingles/events.jsonl"} {
		if !strings.Contains(message, want) {
			t.Errorf("hook message does not mention %q:\n%s", want, message)
		}
	}
}
