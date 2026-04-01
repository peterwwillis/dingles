package git

import (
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
