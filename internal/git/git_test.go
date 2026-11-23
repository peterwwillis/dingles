package git

import (
	"os/exec"
	"strings"
	"testing"
)

func TestGit_RepoPath(t *testing.T) {
	g := &Git{repoPath: "/foo/bar"}
	if g.RepoPath() != "/foo/bar" {
		t.Errorf("expected '/foo/bar', got '%s'", g.RepoPath())
	}
}

func TestGit_IsRepoFalse(t *testing.T) {
	g := &Git{repoPath: t.TempDir()}
	if g.IsRepo() {
		t.Error("expected IsRepo to return false for non-git directory")
	}
}

func TestRelPath(t *testing.T) {
	t.Run("SamePath", func(t *testing.T) {
		p := "/foo/bar"
		result := relPathImpl(p, p)
		if result != "." {
			t.Errorf("expected '.', got '%s'", result)
		}
	})

	t.Run("SubPath", func(t *testing.T) {
		base := "/foo"
		target := "/foo/bar/baz"
		result := relPathImpl(base, target)
		if !strings.HasPrefix(result, "bar") {
			t.Errorf("expected path starting with 'bar', got '%s'", result)
		}
	})

	t.Run("UnrelatedPath", func(t *testing.T) {
		base := "/foo"
		target := "/baz/qux"
		result := relPathImpl(base, target)
		if result != target {
			t.Errorf("expected '%s', got '%s'", target, result)
		}
	})

	t.Run("NoTrailingSlash", func(t *testing.T) {
		base := "/foo/"
		target := "/foo/bar"
		result := relPathImpl(base, target)
		if result != "bar" {
			t.Errorf("expected 'bar', got '%s'", result)
		}
	})

	t.Run("EmptyResult", func(t *testing.T) {
		base := "/foo/bar"
		target := "/foo/bar"
		result := relPathImpl(base, target)
		if result != "." {
			t.Errorf("expected '.', got '%s'", result)
		}
	})
}

func relPathImpl(base, target string) string {
	base = strings.TrimSuffix(base, "/")
	target = strings.TrimSuffix(target, "/")

	if !strings.HasPrefix(target, base) {
		return target
	}

	rel := strings.TrimPrefix(target, base)
	if strings.HasPrefix(rel, "/") {
		rel = rel[1:]
	}
	if rel == "" {
		rel = "."
	}
	return rel
}

func TestFindRepoRoot_NotInRepo(t *testing.T) {
	nonRepo := t.TempDir()
	_, err := FindRepoRoot(nonRepo)
	if err == nil {
		t.Error("expected error for non-repo directory")
	}
}

func TestGit_NotRepo(t *testing.T) {
	nonRepo := t.TempDir()
	_, err := New(nonRepo)
	if err == nil {
		t.Error("expected error for non-repo directory")
	}
}

// TestCommitNothingToRecordIsANoOp pins the rule that "nothing to commit" is not
// a failure. git prints that message on stdout, and reading only stderr — which
// the implementation used to do — turned every empty commit into an error, so a
// command that had already stored its change failed on the git step.
func TestCommitNothingToRecordIsANoOp(t *testing.T) {
	g, repo := newTestRepo(t)

	// Nothing changed at all: the index matches HEAD.
	if err := g.Commit("noop", []string{"."}); err != nil {
		t.Fatalf("commit with a clean index must be a no-op: %v", err)
	}

	// The variant git prints when *other* untracked files exist: the paths
	// asked for hold nothing new, so the commit records nothing, and the
	// untracked file outside those paths stays untracked.
	writeFile(t, repo, "store/a.json", "{}\n")
	if err := g.Commit("store", []string{"store"}); err != nil {
		t.Fatalf("first commit failed: %v", err)
	}
	writeFile(t, repo, "untracked.txt", "not staged\n")
	if err := g.Commit("noop", []string{"store"}); err != nil {
		t.Fatalf("commit with only untracked files elsewhere must be a no-op: %v", err)
	}
	if out, err := exec.Command("git", "-C", repo, "status", "--porcelain").Output(); err != nil {
		t.Fatal(err)
	} else if !strings.Contains(string(out), "?? untracked.txt") {
		t.Errorf("the untracked file was committed: %s", out)
	}

	// A real commit still happens and is reported.
	writeFile(t, repo, "staged.txt", "staged\n")
	if err := g.Commit("real change", []string{"staged.txt"}); err != nil {
		t.Fatalf("real commit failed: %v", err)
	}
	out, err := exec.Command("git", "-C", repo, "log", "-1", "--format=%s").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != "real change" {
		t.Errorf("last commit = %q, want %q", strings.TrimSpace(string(out)), "real change")
	}
}
