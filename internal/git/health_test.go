package git

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// gitRun runs git in dir and fails the test on error.
func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
}

// bareOrigin creates an empty bare repository to push to. Its HEAD names main,
// so a clone of it checks out the branch this test pushes.
func bareOrigin(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, t.TempDir(), "init", "--bare", dir)
	gitRun(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	return dir
}

// cloneOf clones a repository and gives the clone a commit identity, so it can
// act as the "somebody else" whose commits make the local branch diverge.
func cloneOf(t *testing.T, origin string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "other")
	gitRun(t, filepath.Dir(dir), "clone", origin, dir)
	gitRun(t, dir, "config", "user.email", "other@test.com")
	gitRun(t, dir, "config", "user.name", "Other")
	return dir
}

// TestRemoteDivergence verifies decision 15's numbers: the counts the storage
// health check reports come from `rev-list --left-right --count remote...local`,
// where the first column is behind and the second ahead. The cases use
// asymmetric counts so a swapped mapping cannot pass.
func TestRemoteDivergence(t *testing.T) {
	t.Run("equal", func(t *testing.T) {
		g, repo := newTestRepo(t)
		origin := bareOrigin(t)
		gitRun(t, repo, "remote", "add", "origin", origin)
		gitRun(t, repo, "push", "-u", "origin", "main")

		ahead, behind, err := g.RemoteDivergence("main")
		if err != nil {
			t.Fatalf("RemoteDivergence failed: %v", err)
		}
		if ahead != 0 || behind != 0 {
			t.Errorf("an identical branch is 0/0, got ahead=%d behind=%d", ahead, behind)
		}
	})

	t.Run("ahead", func(t *testing.T) {
		g, repo := newTestRepo(t)
		origin := bareOrigin(t)
		gitRun(t, repo, "remote", "add", "origin", origin)
		gitRun(t, repo, "push", "-u", "origin", "main")
		gitRun(t, repo, "commit", "--allow-empty", "-m", "local 1")
		gitRun(t, repo, "commit", "--allow-empty", "-m", "local 2")

		ahead, behind, err := g.RemoteDivergence("main")
		if err != nil {
			t.Fatalf("RemoteDivergence failed: %v", err)
		}
		if ahead != 2 || behind != 0 {
			t.Errorf("two unpushed commits: want ahead=2 behind=0, got ahead=%d behind=%d", ahead, behind)
		}
	})

	t.Run("behind", func(t *testing.T) {
		g, repo := newTestRepo(t)
		origin := bareOrigin(t)
		gitRun(t, repo, "remote", "add", "origin", origin)
		gitRun(t, repo, "push", "-u", "origin", "main")

		other := cloneOf(t, origin)
		for _, msg := range []string{"theirs 1", "theirs 2", "theirs 3"} {
			gitRun(t, other, "commit", "--allow-empty", "-m", msg)
		}
		gitRun(t, other, "push", "origin", "main")
		gitRun(t, repo, "fetch", "origin")

		ahead, behind, err := g.RemoteDivergence("main")
		if err != nil {
			t.Fatalf("RemoteDivergence failed: %v", err)
		}
		if ahead != 0 || behind != 3 {
			t.Errorf("three unfetched commits: want ahead=0 behind=3, got ahead=%d behind=%d", ahead, behind)
		}
	})

	// Divergence is the case that mixes up ahead and behind: one local commit
	// against two on the remote.
	t.Run("both", func(t *testing.T) {
		g, repo := newTestRepo(t)
		origin := bareOrigin(t)
		gitRun(t, repo, "remote", "add", "origin", origin)
		gitRun(t, repo, "push", "-u", "origin", "main")

		other := cloneOf(t, origin)
		gitRun(t, other, "commit", "--allow-empty", "-m", "theirs 1")
		gitRun(t, other, "commit", "--allow-empty", "-m", "theirs 2")
		gitRun(t, other, "push", "origin", "main")

		gitRun(t, repo, "commit", "--allow-empty", "-m", "mine")
		gitRun(t, repo, "fetch", "origin")

		ahead, behind, err := g.RemoteDivergence("main")
		if err != nil {
			t.Fatalf("RemoteDivergence failed: %v", err)
		}
		if ahead != 1 || behind != 2 {
			t.Errorf("diverged branch: want ahead=1 behind=2, got ahead=%d behind=%d", ahead, behind)
		}
	})

	// No remote is not divergence, and neither is a remote that was never
	// fetched: both are ordinary states, and reporting either would nag every
	// repository that does not publish its issue branch.
	t.Run("no remote", func(t *testing.T) {
		g, _ := newTestRepo(t)

		ahead, behind, err := g.RemoteDivergence("main")
		if err != nil {
			t.Fatalf("RemoteDivergence failed: %v", err)
		}
		if ahead != 0 || behind != 0 {
			t.Errorf("no remote: want 0/0, got ahead=%d behind=%d", ahead, behind)
		}
	})

	t.Run("never fetched", func(t *testing.T) {
		g, repo := newTestRepo(t)
		origin := bareOrigin(t)
		gitRun(t, repo, "remote", "add", "origin", origin)

		ahead, behind, err := g.RemoteDivergence("main")
		if err != nil {
			t.Fatalf("RemoteDivergence failed: %v", err)
		}
		if ahead != 0 || behind != 0 {
			t.Errorf("never fetched: want 0/0, got ahead=%d behind=%d", ahead, behind)
		}
	})
}
