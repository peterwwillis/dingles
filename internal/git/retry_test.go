package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// installGitShim puts a `git` wrapper first on PATH. The wrapper execs the real
// git, except that it runs action (a shell snippet) immediately before the first
// update-ref, which is how a test reproduces another process moving the branch
// between dingle's read of the tip and its write.
func installGitShim(t *testing.T, once bool, action string) {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}

	shimDir := t.TempDir()
	fire := "sh -c \"$SHIM_ACTION\""
	if once {
		fire = "if [ ! -f \"$SHIM_MARKER\" ]; then : > \"$SHIM_MARKER\"; sh -c \"$SHIM_ACTION\"; fi"
	}
	script := "#!/bin/sh\n" +
		"for arg in \"$@\"; do\n" +
		"  if [ \"$arg\" = \"update-ref\" ]; then\n" +
		"    " + fire + "\n" +
		"    break\n" +
		"  fi\n" +
		"done\n" +
		"exec \"$SHIM_REAL_GIT\" \"$@\"\n"
	shimPath := filepath.Join(shimDir, "git")
	if err := os.WriteFile(shimPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SHIM_REAL_GIT", realGit)
	t.Setenv("SHIM_ACTION", action)
	t.Setenv("SHIM_MARKER", filepath.Join(shimDir, "fired"))
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// gitOutput runs a real git command and returns its trimmed output.
func gitOutput(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TestCommitToBranchRetriesLostCompareAndSwap verifies a commit that loses the
// race is rebuilt on the new tip instead of failing (ding-70efd32d).
func TestCommitToBranchRetriesLostCompareAndSwap(t *testing.T) {
	g, repo := newTestRepo(t)
	if err := g.CreateOrphanBranch("issues", "dingles: init"); err != nil {
		t.Fatalf("failed to create storage branch: %v", err)
	}

	writeFile(t, repo, ".dingles/issues/1111/1111/ding-11111111.json", `{"id":"ding-11111111"}`)
	if err := g.CommitToBranch("issues", "dingles: first", []string{".dingles/issues"}); err != nil {
		t.Fatalf("first commit failed: %v", err)
	}
	firstTip, err := g.ResolveCommit("refs/heads/issues")
	if err != nil {
		t.Fatal(err)
	}

	// The competing commit another process would have written.
	firstTree := gitOutput(t, repo, "rev-parse", firstTip+"^{tree}")
	competing := gitOutput(t, repo, "commit-tree", firstTree, "-p", firstTip, "-m", "competing commit")
	installGitShim(t, true, "git -C "+repo+" update-ref refs/heads/issues "+competing)

	writeFile(t, repo, ".dingles/issues/2222/2222/ding-22222222.json", `{"id":"ding-22222222"}`)
	if err := g.CommitToBranch("issues", "dingles: second", []string{".dingles/issues"}); err != nil {
		t.Fatalf("commit should survive one lost race: %v", err)
	}

	tip := gitOutput(t, repo, "rev-parse", "refs/heads/issues")
	if tip == firstTip || tip == competing {
		t.Fatalf("unexpected tip after retry: %s", tip)
	}
	// The retried commit sits on top of the competing commit: nothing it wrote
	// was dropped.
	if parent := gitOutput(t, repo, "rev-parse", tip+"^"); parent != competing {
		t.Errorf("retried commit parent = %s, want the competing commit %s", parent, competing)
	}
	if tree := gitOutput(t, repo, "ls-tree", "-r", "--name-only", tip); !strings.Contains(tree, "ding-22222222") {
		t.Errorf("retried commit lost the new issue:\n%s", tree)
	}
}

// TestCommitToBranchGivesUpAfterRetries verifies a branch that keeps moving is
// reported, not retried forever.
func TestCommitToBranchGivesUpAfterRetries(t *testing.T) {
	g, repo := newTestRepo(t)
	if err := g.CreateOrphanBranch("issues", "dingles: init"); err != nil {
		t.Fatalf("failed to create storage branch: %v", err)
	}
	writeFile(t, repo, ".dingles/issues/1111/1111/ding-11111111.json", `{"id":"ding-11111111"}`)
	if err := g.CommitToBranch("issues", "dingles: first", []string{".dingles/issues"}); err != nil {
		t.Fatalf("first commit failed: %v", err)
	}

	// Every attempt loses: the competing move happens on every update-ref. The
	// action must call the real git, because the shim is first on PATH and a
	// bare `git` here would re-enter the shim and recurse.
	installGitShim(t, false, strings.Join([]string{
		"tip=$(\"$SHIM_REAL_GIT\" -C " + repo + " rev-parse refs/heads/issues)",
		"tree=$(\"$SHIM_REAL_GIT\" -C " + repo + " rev-parse \"$tip^{tree}\")",
		"new=$(\"$SHIM_REAL_GIT\" -C " + repo + " commit-tree \"$tree\" -p \"$tip\" -m competing)",
		"\"$SHIM_REAL_GIT\" -C " + repo + " update-ref refs/heads/issues \"$new\"",
	}, "; "))

	writeFile(t, repo, ".dingles/issues/2222/2222/ding-22222222.json", `{"id":"ding-22222222"}`)
	err := g.CommitToBranch("issues", "dingles: second", []string{".dingles/issues"})
	if err == nil {
		t.Fatal("a branch that keeps moving must be reported")
	}
	if !strings.Contains(err.Error(), "after 3 attempts") {
		t.Errorf("error should say the retries were exhausted: %v", err)
	}
}

// TestCommitToBranchNoRetryOnRealFailures verifies the retry is bounded to the
// race: a genuinely broken write is reported immediately, not attempted thrice.
func TestCommitToBranchReportsPreparingFailuresWithoutRetry(t *testing.T) {
	g, _ := newTestRepo(t)
	if err := g.CreateOrphanBranch("issues", "dingles: init"); err != nil {
		t.Fatalf("failed to create storage branch: %v", err)
	}
	// A path that does not exist makes the tree build fail before any commit is
	// attempted: the error must not mention retries.
	err := g.CommitToBranch("issues", "dingles: broken", []string{".dingles/does-not-exist"})
	if err == nil {
		t.Fatal("expected an error for a missing path")
	}
	if strings.Contains(err.Error(), "attempts") {
		t.Errorf("preparation errors must not be reported as exhausted retries: %v", err)
	}
}
