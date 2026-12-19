package git

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// commitFiles writes files under repo and commits them, returning the new
// commit SHA.
func commitFiles(t *testing.T, repo string, files map[string]string) string {
	t.Helper()
	for rel, content := range files {
		writeFile(t, repo, rel, content)
	}
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "add files")
	out, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatalf("rev-parse HEAD failed: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// gitObjectHash returns what git itself hashes the file to, for comparison.
func gitObjectHash(t *testing.T, repo, rel string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", repo, "hash-object", rel).Output()
	if err != nil {
		t.Fatalf("hash-object %s failed: %v", rel, err)
	}
	return strings.TrimSpace(string(out))
}

// TestTreeOfListsAddressedBlobs verifies TreeOf returns path -> blob SHA for
// the files under the given directory, including paths with spaces and
// non-ASCII characters, and nothing outside it.
func TestTreeOfListsAddressedBlobs(t *testing.T) {
	g, repo := newTestRepo(t)
	emptyCommit, err := g.ResolveCommit("HEAD")
	if err != nil {
		t.Fatal(err)
	}

	files := map[string]string{
		".dingles/issues/a b/ding-11111111.json":     "first body\n",
		".dingles/issues/ünïcode/ding-22222222.json": "second body\n",
		"outside.txt": "not an issue\n",
	}
	commit := commitFiles(t, repo, files)

	tree, err := g.TreeOf(commit, ".dingles/issues")
	if err != nil {
		t.Fatalf("TreeOf failed: %v", err)
	}
	if len(tree) != 2 {
		t.Fatalf("TreeOf returned %d entries, want 2: %v", len(tree), tree)
	}
	for rel := range files {
		if !strings.HasPrefix(rel, ".dingles/issues/") {
			if _, ok := tree[rel]; ok {
				t.Errorf("TreeOf included %q, which is outside the directory", rel)
			}
			continue
		}
		sha, ok := tree[rel]
		if !ok {
			t.Errorf("TreeOf is missing %q", rel)
			continue
		}
		if want := gitObjectHash(t, repo, rel); sha != want {
			t.Errorf("TreeOf[%q] = %s, want git hash-object %s", rel, sha, want)
		}
	}

	// Blobs returns the content for the addresses, and silently omits an
	// address the object database does not hold.
	shas := []string{tree[".dingles/issues/a b/ding-11111111.json"], strings.Repeat("0", 40)}
	blobs, err := g.Blobs(shas)
	if err != nil {
		t.Fatalf("Blobs failed: %v", err)
	}
	if got := string(blobs[shas[0]]); got != files[".dingles/issues/a b/ding-11111111.json"] {
		t.Errorf("Blobs content = %q, want the committed body", got)
	}
	if _, ok := blobs[shas[1]]; ok {
		t.Error("Blobs returned an entry for an object that does not exist")
	}

	// SnapshotBranch stays equivalent to the tree + blobs it is built from.
	snap, err := g.SnapshotBranch(commit, ".dingles/issues")
	if err != nil {
		t.Fatalf("SnapshotBranch failed: %v", err)
	}
	for rel, want := range files {
		if !strings.HasPrefix(rel, ".dingles/issues/") {
			continue
		}
		if got := string(snap[rel]); got != want {
			t.Errorf("SnapshotBranch[%q] = %q, want %q", rel, got, want)
		}
	}

	// A commit with nothing under the directory is an empty tree, not an error.
	empty, err := g.TreeOf(emptyCommit, ".dingles/issues")
	if err != nil {
		t.Fatalf("TreeOf on a commit without the directory failed: %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("expected an empty tree, got %v", empty)
	}

	// An unresolvable ref stays ErrRefNotFound.
	if _, err := g.TreeOf("refs/heads/nope", ".dingles/issues"); !errors.Is(err, ErrRefNotFound) {
		t.Errorf("TreeOf on a missing ref = %v, want ErrRefNotFound", err)
	}
}

// TestHashFiles verifies HashFiles hashes existing files with git's own object
// hashing, omits missing and non-file paths instead of aborting, and handles
// paths with spaces and non-ASCII characters.
func TestHashFiles(t *testing.T) {
	g, repo := newTestRepo(t)
	files := map[string]string{
		".dingles/issues/a b/ding-11111111.json":     "first body\n",
		".dingles/issues/ünïcode/ding-22222222.json": "second body\n",
	}
	commitFiles(t, repo, files)

	paths := []string{
		".dingles/issues/a b/ding-11111111.json",
		".dingles/issues/ünïcode/ding-22222222.json",
		".dingles/issues/missing/ding-33333333.json",
		".dingles/issues",
	}
	hashes, err := g.HashFiles(paths)
	if err != nil {
		t.Fatalf("HashFiles failed: %v", err)
	}
	if len(hashes) != 2 {
		t.Fatalf("HashFiles returned %d hashes, want 2: %v", len(hashes), hashes)
	}
	for rel := range files {
		want := gitObjectHash(t, repo, rel)
		if got := hashes[rel]; got != want {
			t.Errorf("HashFiles[%q] = %q, want %q", rel, got, want)
		}
	}

	// Missing paths must not abort the batch, and an all-missing batch is an
	// empty result rather than an error.
	none, err := g.HashFiles([]string{".dingles/issues/nope.json"})
	if err != nil {
		t.Fatalf("HashFiles on missing files failed: %v", err)
	}
	if len(none) != 0 {
		t.Errorf("expected no hashes for missing files, got %v", none)
	}
}

// TestHashFilesAndTreeOfAgreeInSHA256Repo verifies the file hashing follows the
// repository's object format instead of assuming sha1: in a sha256 repository
// both hashes are 64 hex digits and equal. Repositories too old to support
// sha256 skip.
func TestHashFilesAndTreeOfAgreeInSHA256Repo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-b", "main", "--object-format=sha256", dir).CombinedOutput(); err != nil {
		t.Skipf("git does not support sha256 repositories: %v\n%s", err, out)
	}
	gitRun(t, dir, "config", "user.email", "test@test.com")
	gitRun(t, dir, "config", "user.name", "Test")

	files := map[string]string{".dingles/issues/a b/ding-11111111.json": "sha256 body\n"}
	commitFiles(t, dir, files)
	g, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}

	hashes, err := g.HashFiles([]string{".dingles/issues/a b/ding-11111111.json"})
	if err != nil {
		t.Fatalf("HashFiles failed: %v", err)
	}
	commit := strings.TrimSpace(gitRunOutput(t, dir, "rev-parse", "HEAD"))
	tree, err := g.TreeOf(commit, ".dingles/issues")
	if err != nil {
		t.Fatalf("TreeOf failed: %v", err)
	}
	for rel, hash := range hashes {
		if len(hash) != 64 {
			t.Errorf("HashFiles[%q] = %q, want a 64-digit sha256", rel, hash)
		}
		if got := tree[rel]; got != hash {
			t.Errorf("TreeOf[%q] = %q, HashFiles = %q; they must agree", rel, got, hash)
		}
	}
}

// TestCommonDirSharedByWorktrees verifies CommonDir reports the shared git
// directory while GitDir reports the per-worktree one.
func TestCommonDirSharedByWorktrees(t *testing.T) {
	g, repo := newTestRepo(t)

	common, err := g.CommonDir()
	if err != nil {
		t.Fatalf("CommonDir failed: %v", err)
	}
	gitDir, err := g.GitDir()
	if err != nil {
		t.Fatalf("GitDir failed: %v", err)
	}
	if common != gitDir {
		t.Errorf("main worktree: CommonDir = %q, GitDir = %q; want the same", common, gitDir)
	}
	if !filepath.IsAbs(common) {
		t.Errorf("CommonDir = %q, want an absolute path", common)
	}

	worktree := filepath.Join(t.TempDir(), "wt")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "other", worktree)

	wtGit, err := New(worktree)
	if err != nil {
		t.Fatalf("opening worktree failed: %v", err)
	}
	wtCommon, err := wtGit.CommonDir()
	if err != nil {
		t.Fatalf("worktree CommonDir failed: %v", err)
	}
	wtGitDir, err := wtGit.GitDir()
	if err != nil {
		t.Fatalf("worktree GitDir failed: %v", err)
	}
	if wtCommon != common {
		t.Errorf("worktree CommonDir = %q, want the main repository's %q", wtCommon, common)
	}
	if wtGitDir == wtCommon {
		t.Errorf("worktree GitDir = %q; expected the per-worktree directory, distinct from CommonDir", wtGitDir)
	}
}

// gitRunOutput runs git and returns its stdout.
func gitRunOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v failed: %v", args, err)
	}
	return string(out)
}
