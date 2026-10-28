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

	fetched, err := g.FetchBranch("issues")
	if err != nil || !fetched {
		t.Fatalf("FetchBranch = %v, %v", fetched, err)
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
