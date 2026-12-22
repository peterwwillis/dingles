package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// newTestRepo creates a git repository with one empty commit and returns a
// Git handle for it. The git binary is required, so the test is skipped in
// environments without it (the docker unit-test image does not install git).
func newTestRepo(t *testing.T) (*Git, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}

	dir := t.TempDir()
	re := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
		return string(out)
	}
	re("init", "-b", "main")
	re("config", "user.email", "test@test.com")
	re("config", "user.name", "Test")
	re("commit", "--allow-empty", "-m", "init")

	g, err := New(dir)
	if err != nil {
		t.Fatalf("failed to open repo: %v", err)
	}
	return g, dir
}

func writeFile(t *testing.T, repo, rel, content string) {
	t.Helper()
	path := filepath.Join(repo, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestCommitToBranchIsolated verifies that committing to the issues branch
// leaves the working branch's tree, index and HEAD untouched: the branch is
// only reachable through git objects, never through a checkout.
func TestCommitToBranchIsolated(t *testing.T) {
	g, repo := newTestRepo(t)

	// Issue storage is ignored on the working branch, as init sets it up.
	writeFile(t, repo, ".gitignore", ".dingles/issues/\n")
	writeFile(t, repo, "code.go", "package main\n")
	for _, args := range [][]string{{"add", ".gitignore", "code.go"}, {"commit", "-m", "code"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	writeFile(t, repo, ".dingles/issues/abcd/ef01/ding-abcdef01.json", `{"id":"ding-abcdef01"}`)

	if err := g.CommitToBranch("issues", "dingles: create issue ding-abcdef01", []string{".dingles/issues"}); err != nil {
		t.Fatalf("CommitToBranch failed: %v", err)
	}

	// The working branch must still be clean and unchanged.
	if branch, _ := g.Branch(); branch != "main" {
		t.Errorf("working branch changed to %q", branch)
	}
	pending, err := g.PendingPaths(".")
	if err != nil {
		t.Fatalf("PendingPaths failed: %v", err)
	}
	if len(pending) > 0 {
		t.Errorf("working tree dirty after committing to another branch: %v", pending)
	}
	if _, err := g.ResolveCommit("refs/heads/issues"); err == nil {
		// parent tree is empty, so the code branch's files must not leak in
		// (the issues branch is an issues-only branch).
		files, err := g.SnapshotBranch("issues", "")
		if err != nil {
			t.Fatalf("SnapshotBranch failed: %v", err)
		}
		if _, ok := files["code.go"]; ok {
			t.Errorf("issues branch inherited code files: %v", keysOf(files))
		}
	}

	// The commit is reachable and contains exactly the issue file.
	snapshot, err := g.SnapshotBranch("issues", ".dingles/issues")
	if err != nil {
		t.Fatalf("SnapshotBranch failed: %v", err)
	}
	const path = ".dingles/issues/abcd/ef01/ding-abcdef01.json"
	if got := string(snapshot[path]); got != `{"id":"ding-abcdef01"}` {
		t.Errorf("snapshot content = %q", got)
	}
	if len(snapshot) != 1 {
		t.Errorf("snapshot has %d files, want 1: %v", len(snapshot), keysOf(snapshot))
	}
}

// TestCommitToBranchIsIdempotent verifies repeated commits of unchanged
// content do not create empty history entries.
func TestCommitToBranchIsIdempotent(t *testing.T) {
	g, repo := newTestRepo(t)
	writeFile(t, repo, ".dingles/issues/a/b/ding-ab.json", "{}")

	if err := g.CommitToBranch("issues", "first", []string{".dingles/issues"}); err != nil {
		t.Fatalf("first commit failed: %v", err)
	}
	tip, err := g.ResolveCommit("refs/heads/issues")
	if err != nil {
		t.Fatalf("failed to resolve issues branch: %v", err)
	}

	if err := g.CommitToBranch("issues", "second", []string{".dingles/issues"}); err != nil {
		t.Fatalf("second commit failed: %v", err)
	}
	again, err := g.ResolveCommit("refs/heads/issues")
	if err != nil {
		t.Fatalf("failed to resolve issues branch: %v", err)
	}
	if tip != again {
		t.Errorf("unchanged content created a new commit (%s -> %s)", tip, again)
	}

	// A change does create a commit, and deletions are recorded.
	writeFile(t, repo, ".dingles/issues/a/b/ding-ac.json", "{}")
	if err := g.CommitToBranch("issues", "third", []string{".dingles/issues"}); err != nil {
		t.Fatalf("third commit failed: %v", err)
	}
	if err := os.Remove(filepath.Join(repo, ".dingles/issues/a/b/ding-ac.json")); err != nil {
		t.Fatal(err)
	}
	if err := g.CommitToBranch("issues", "fourth", []string{".dingles/issues"}); err != nil {
		t.Fatalf("fourth commit failed: %v", err)
	}
	snapshot, err := g.SnapshotBranch("issues", ".dingles/issues")
	if err != nil {
		t.Fatalf("SnapshotBranch failed: %v", err)
	}
	if _, ok := snapshot[".dingles/issues/a/b/ding-ac.json"]; ok {
		t.Error("deleted issue file still present on the issues branch")
	}
}

// TestCommitToBranchCreatesEmptyBranchWhenMissing verifies a commit with no
// issue files yet still creates the storage branch: branch mode with zero
// tickets is healthy only when its storage branch exists.
func TestCommitToBranchCreatesEmptyBranchWhenMissing(t *testing.T) {
	g, repo := newTestRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, ".dingles/issues"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := g.CommitToBranch("issues", "dingles: create the issue storage branch", []string{".dingles/issues"}); err != nil {
		t.Fatalf("CommitToBranch failed: %v", err)
	}
	tip, err := g.ResolveCommit("refs/heads/issues")
	if err != nil {
		t.Fatalf("storage branch was not created: %v", err)
	}
	tree, err := g.TreeOf(tip, ".dingles/issues")
	if err != nil {
		t.Fatalf("TreeOf failed: %v", err)
	}
	if len(tree) != 0 {
		t.Errorf("new empty storage branch should hold no issues, got %v", tree)
	}

	// Repeating the commit with the same empty tree must not add history.
	if err := g.CommitToBranch("issues", "dingles: create the issue storage branch", []string{".dingles/issues"}); err != nil {
		t.Fatalf("second CommitToBranch failed: %v", err)
	}
	again, err := g.ResolveCommit("refs/heads/issues")
	if err != nil {
		t.Fatal(err)
	}
	if again != tip {
		t.Errorf("unchanged empty tree created a new commit (%s -> %s)", tip, again)
	}
}

// TestSnapshotBranchMissingRef verifies a missing branch is reported as
// ErrRefNotFound so callers can distinguish "nothing stored yet" from a real
// failure.
func TestSnapshotBranchMissingRef(t *testing.T) {
	g, _ := newTestRepo(t)
	if _, err := g.SnapshotBranch("nope", ".dingles/issues"); err != ErrRefNotFound {
		t.Errorf("expected ErrRefNotFound, got %v", err)
	}
}

// TestFetchAndFastForward verifies the remote round trip used by auto_fetch:
// fetch into the remote-tracking ref, then fast-forward the local ref, and
// never discard a diverged local branch.
func TestFetchAndFastForward(t *testing.T) {
	g, repo := newTestRepo(t)

	origin := filepath.Join(t.TempDir(), "origin.git")
	if out, err := exec.Command("git", "init", "--bare", "-b", "main", origin).CombinedOutput(); err != nil {
		t.Fatalf("failed to create bare origin: %v\n%s", err, out)
	}
	if out, err := exec.Command("git", "-C", repo, "remote", "add", "origin", origin).CombinedOutput(); err != nil {
		t.Fatalf("failed to add remote: %v\n%s", err, out)
	}
	if out, err := exec.Command("git", "-C", repo, "push", "origin", "main").CombinedOutput(); err != nil {
		t.Fatalf("failed to push main: %v\n%s", err, out)
	}

	writeFile(t, repo, ".dingles/issues/a/b/ding-ab.json", "{}")
	if err := g.CommitToBranch("issues", "seed", []string{".dingles/issues"}); err != nil {
		t.Fatalf("CommitToBranch failed: %v", err)
	}
	if err := g.PushBranch("issues"); err != nil {
		t.Fatalf("PushBranch failed: %v", err)
	}

	// Simulate another clone by deleting the local branch, then fetching.
	localTip, err := g.ResolveCommit("refs/heads/issues")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.run("update-ref", "-d", "refs/heads/issues"); err != nil {
		t.Fatal(err)
	}

	result, err := g.FetchBranch("issues")
	if err != nil || !result.Fetched {
		t.Fatalf("FetchBranch = %+v, %v", result, err)
	}
	moved, err := g.FastForwardBranch("issues")
	if err != nil || !moved {
		t.Fatalf("FastForwardBranch = %v, %v", moved, err)
	}
	restored, err := g.ResolveCommit("refs/heads/issues")
	if err != nil {
		t.Fatal(err)
	}
	if restored != localTip {
		t.Errorf("fast-forward landed on %s, want %s", restored, localTip)
	}

	// A local commit that is not on the remote must never be discarded.
	writeFile(t, repo, ".dingles/issues/a/b/ding-local.json", "{}")
	if err := g.CommitToBranch("issues", "local-only", []string{".dingles/issues"}); err != nil {
		t.Fatal(err)
	}
	aheadTip, err := g.ResolveCommit("refs/heads/issues")
	if err != nil {
		t.Fatal(err)
	}
	moved, err = g.FastForwardBranch("issues")
	if err != nil {
		t.Fatalf("FastForwardBranch failed: %v", err)
	}
	if moved {
		// Fast-forwarding to the remote would drop the local commit; the
		// only acceptable move is "already up to date".
		after, _ := g.ResolveCommit("refs/heads/issues")
		if after != aheadTip {
			t.Errorf("local-only commit discarded: %s -> %s", aheadTip, after)
		}
	}
}

func keysOf(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func TestSnapshotBranchReadsNestedFiles(t *testing.T) {
	g, repo := newTestRepo(t)
	files := map[string]string{
		".dingles/issues/aa/bb/ding-aabb.json": `{"id":"ding-aabb"}`,
		".dingles/issues/cc/dd/ding-ccdd.json": `{"id":"ding-ccdd","description":"multi\nline"}`,
	}
	for path, content := range files {
		writeFile(t, repo, path, content)
	}
	if err := g.CommitToBranch("issues", "seed", []string{".dingles/issues"}); err != nil {
		t.Fatalf("CommitToBranch failed: %v", err)
	}

	snapshot, err := g.SnapshotBranch("refs/heads/issues", ".dingles/issues")
	if err != nil {
		t.Fatalf("SnapshotBranch failed: %v", err)
	}
	if len(snapshot) != len(files) {
		t.Fatalf("got %d files, want %d", len(snapshot), len(files))
	}
	for path, want := range files {
		if got := string(snapshot[path]); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	if strings.Contains(strings.Join(keysOf(snapshot), ","), ".gitignore") {
		t.Errorf("snapshot leaked files outside the requested dir: %v", keysOf(snapshot))
	}
}

// TestResolveRemote pins the one place that answers "which remote do we talk
// to". The order matters: a branch-specific setting wins, a repository with
// exactly one remote needs no configuration, origin is the familiar fallback,
// and anything else is ambiguous rather than guessed.
func TestResolveRemote(t *testing.T) {
	t.Run("no remote is local only", func(t *testing.T) {
		g, _ := newTestRepo(t)
		resolved, err := g.ResolveRemote("issues")
		if err != nil {
			t.Fatalf("ResolveRemote failed: %v", err)
		}
		if resolved.Name != "" || resolved.Ambiguous {
			t.Errorf("no remote must resolve to local-only, got %+v", resolved)
		}
	})

	t.Run("single non-origin remote", func(t *testing.T) {
		g, repo := newTestRepo(t)
		gitRun(t, repo, "remote", "add", "backup", bareOrigin(t))

		resolved, err := g.ResolveRemote("issues")
		if err != nil {
			t.Fatalf("ResolveRemote failed: %v", err)
		}
		if resolved.Name != "backup" {
			t.Errorf("the only remote must be used whatever it is called, got %q", resolved.Name)
		}
	})

	t.Run("origin wins over other remotes", func(t *testing.T) {
		g, repo := newTestRepo(t)
		gitRun(t, repo, "remote", "add", "backup", bareOrigin(t))
		gitRun(t, repo, "remote", "add", "origin", bareOrigin(t))

		resolved, err := g.ResolveRemote("issues")
		if err != nil {
			t.Fatalf("ResolveRemote failed: %v", err)
		}
		if resolved.Name != "origin" {
			t.Errorf("origin must be the fallback among several remotes, got %q", resolved.Name)
		}
	})

	t.Run("branch setting wins", func(t *testing.T) {
		g, repo := newTestRepo(t)
		gitRun(t, repo, "remote", "add", "backup", bareOrigin(t))
		gitRun(t, repo, "remote", "add", "origin", bareOrigin(t))
		gitRun(t, repo, "remote", "add", "upstream", bareOrigin(t))
		gitRun(t, repo, "config", "branch.issues.remote", "upstream")

		resolved, err := g.ResolveRemote("issues")
		if err != nil {
			t.Fatalf("ResolveRemote failed: %v", err)
		}
		if resolved.Name != "upstream" {
			t.Errorf("branch.issues.remote must win, got %q", resolved.Name)
		}
	})

	t.Run("pushRemote wins over remote", func(t *testing.T) {
		g, repo := newTestRepo(t)
		gitRun(t, repo, "remote", "add", "backup", bareOrigin(t))
		gitRun(t, repo, "remote", "add", "mirror", bareOrigin(t))
		gitRun(t, repo, "remote", "add", "origin", bareOrigin(t))
		gitRun(t, repo, "config", "branch.issues.remote", "backup")
		gitRun(t, repo, "config", "branch.issues.pushRemote", "mirror")

		resolved, err := g.ResolveRemote("issues")
		if err != nil {
			t.Fatalf("ResolveRemote failed: %v", err)
		}
		if resolved.Name != "mirror" {
			t.Errorf("branch.issues.pushRemote must win for pushes, got %q", resolved.Name)
		}
	})

	// Several remotes and no origin: a guess would send tickets somewhere the
	// user never named, so the answer is an actionable error.
	t.Run("ambiguous layout", func(t *testing.T) {
		g, repo := newTestRepo(t)
		gitRun(t, repo, "remote", "add", "backup", bareOrigin(t))
		gitRun(t, repo, "remote", "add", "mirror", bareOrigin(t))

		resolved, err := g.ResolveRemote("issues")
		if err != nil {
			t.Fatalf("ResolveRemote failed: %v", err)
		}
		if !resolved.Ambiguous {
			t.Fatalf("two remotes and no origin must be ambiguous, got %+v", resolved)
		}
		if err := g.PushBranch("issues"); err == nil {
			t.Fatal("PushBranch must refuse an ambiguous remote layout")
		}
	})
}

// TestPushUsesResolvedRemote verifies local-first behaviour for every remote
// layout: the local branch is written whatever the remote situation, and a
// non-origin remote actually receives the branch.
func TestPushUsesResolvedRemote(t *testing.T) {
	t.Run("non-origin remote receives the branch", func(t *testing.T) {
		g, repo := newTestRepo(t)
		backup := bareOrigin(t)
		gitRun(t, repo, "remote", "add", "backup", backup)

		writeFile(t, repo, ".dingles/issues/a/ding-ab.json", "{}")
		if err := g.CommitToBranch("issues", "seed", []string{".dingles/issues"}); err != nil {
			t.Fatalf("CommitToBranch failed: %v", err)
		}
		if err := g.PushBranch("issues"); err != nil {
			t.Fatalf("PushBranch failed: %v", err)
		}

		out, err := exec.Command("git", "-C", backup, "rev-parse", "--verify", "refs/heads/issues").Output()
		if err != nil {
			t.Fatalf("the backup remote has no issues branch: %v", err)
		}
		want, err := g.ResolveCommit("refs/heads/issues")
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(string(out)) != want {
			t.Errorf("backup/issues is %s, want %s", strings.TrimSpace(string(out)), want)
		}
	})

	t.Run("no remote is a silent no-op", func(t *testing.T) {
		g, repo := newTestRepo(t)
		writeFile(t, repo, ".dingles/issues/a/ding-ab.json", "{}")
		if err := g.CommitToBranch("issues", "seed", []string{".dingles/issues"}); err != nil {
			t.Fatalf("CommitToBranch failed: %v", err)
		}
		if err := g.PushBranch("issues"); err != nil {
			t.Errorf("a repository with no remote must not fail a push: %v", err)
		}
		result, err := g.FetchBranch("issues")
		if err != nil {
			t.Errorf("a repository with no remote must not fail a fetch: %v", err)
		}
		if result.Remote != "" || result.Fetched || result.BranchAbsent {
			t.Errorf("no remote must report local-only, got %+v", result)
		}
	})

	t.Run("unreadable remote is an error, not absence", func(t *testing.T) {
		g, repo := newTestRepo(t)
		gitRun(t, repo, "remote", "add", "backup", filepath.Join(t.TempDir(), "does-not-exist.git"))
		// A branch that exists locally, so the push has something to send.
		writeFile(t, repo, ".dingles/issues/a/ding-ab.json", "{}")
		if err := g.CommitToBranch("issues", "seed", []string{".dingles/issues"}); err != nil {
			t.Fatalf("CommitToBranch failed: %v", err)
		}

		result, err := g.FetchBranch("issues")
		if err == nil {
			t.Fatalf("fetching from a missing remote must be an error, got %+v", result)
		}
		if result.BranchAbsent {
			t.Error("an unreadable remote must never be reported as a missing branch")
		}
		if err := g.PushBranch("issues"); err == nil {
			t.Error("pushing to a missing remote must be an error")
		}
	})

	t.Run("remote without the branch yet", func(t *testing.T) {
		g, repo := newTestRepo(t)
		gitRun(t, repo, "remote", "add", "backup", bareOrigin(t))

		result, err := g.FetchBranch("issues")
		if err != nil {
			t.Fatalf("an empty remote is not an error: %v", err)
		}
		if !result.BranchAbsent || result.Fetched {
			t.Errorf("an empty remote must report BranchAbsent, got %+v", result)
		}
	})
}
