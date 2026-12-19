package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/types"
)

// gitRunTest runs a git command in dir and fails the test on error.
func gitRunTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return string(out)
}

// bareOriginTest creates an empty bare repository to act as origin.
func bareOriginTest(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "origin.git")
	if out, err := exec.Command("git", "init", "--bare", "-b", "main", dir).CombinedOutput(); err != nil {
		t.Fatalf("failed to create bare origin: %v\n%s", err, out)
	}
	return dir
}

// writerStoreWithRemote creates a repository whose origin is a bare repository
// and returns the writer store plus the origin path.
func writerStoreWithRemote(t *testing.T) (*BranchStore, *git.Git, string) {
	t.Helper()
	origin := bareOriginTest(t)
	repo := gitRepo(t)
	gitRunTest(t, repo, "remote", "add", "origin", origin)
	gitRunTest(t, repo, "push", "origin", "main")
	s, gitClient := newGitBackedStore(t, repo)
	return s, gitClient, origin
}

// openStoreInRepo opens a fresh branch-mode store in an existing repository
// directory, which is how one command sees the state another one left behind.
func openStoreInRepo(t *testing.T, repo string, autoFetch bool) (*BranchStore, *git.Git) {
	t.Helper()
	gitClient, err := git.New(repo)
	if err != nil {
		t.Fatalf("failed to open git repo: %v", err)
	}
	dinglesPath := filepath.Join(repo, ".dingles")
	if err := os.MkdirAll(dinglesPath, 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := New(dinglesPath, types.ModeBranch, gitClient)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	bs := s.(*BranchStore)
	cfg, err := bs.Config()
	if err != nil {
		t.Fatal(err)
	}
	cfg.AutoFetch = autoFetch
	if err := bs.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	return bs, gitClient
}

// cloneRepo clones origin into a new directory and returns it.
func cloneRepo(t *testing.T, origin string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "clone")
	if out, err := exec.Command("git", "clone", origin, repo).CombinedOutput(); err != nil {
		t.Fatalf("clone failed: %v\n%s", err, out)
	}
	gitRunTest(t, repo, "config", "user.email", "test@test.com")
	gitRunTest(t, repo, "config", "user.name", "Test")
	return repo
}

// publishIssue creates and pushes one issue from the writer store.
func publishIssue(t *testing.T, s *BranchStore, title string) *types.Issue {
	t.Helper()
	issue, err := s.CreateIssue(title, "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if err := s.Commit("dingles: create issue " + issue.ID); err != nil {
		t.Fatalf("commit failed: %v", err)
	}
	if err := s.Push(); err != nil {
		t.Fatalf("push failed: %v", err)
	}
	return issue
}

// settledClone creates a clone whose local issues branch and working copy
// already match the remote as of this moment, so a later remote change is
// genuinely something only a fetch can bring in.
func settledClone(t *testing.T, origin string, autoFetch bool) (string, *BranchStore, *git.Git) {
	t.Helper()
	repo := cloneRepo(t, origin)
	s, gitClient := openStoreInRepo(t, repo, autoFetch)
	if _, err := s.ListIssues(); err != nil {
		t.Fatalf("ListIssues failed: %v", err)
	}
	return repo, s, gitClient
}

// TestBranchStoreReadsNeverFetchWritesDo verifies the fetch policy at the store
// layer: a read stays local even with auto_fetch on, while a ticket-changing
// method fetches first and sees the remote ticket.
func TestBranchStoreReadsNeverFetchWritesDo(t *testing.T) {
	writer, _, origin := writerStoreWithRemote(t)
	first := publishIssue(t, writer, "First issue")

	_, _, readGit := settledClone(t, origin, true)
	before := gitRunTest(t, readGit.RepoPath(), "rev-parse", "refs/heads/issues")
	if first.ID == "" {
		t.Fatal("expected an issue ID")
	}

	// The writer publishes another ticket the clone has not fetched.
	second := publishIssue(t, writer, "Second issue")

	// A read in a fresh store over the same clone must still stay local: no
	// network fetch, no branch move, no remote issue.
	freshRead, _ := openStoreInRepo(t, readGit.RepoPath(), true)
	issues, err := freshRead.ListIssues()
	if err != nil {
		t.Fatalf("ListIssues failed: %v", err)
	}
	for _, issue := range issues {
		if issue.ID == second.ID {
			t.Fatalf("a read fetched from the remote: found %s", second.ID)
		}
	}
	afterRead := gitRunTest(t, readGit.RepoPath(), "rev-parse", "refs/heads/issues")
	if afterRead != before {
		t.Errorf("a read moved the local branch: %s -> %s", before, afterRead)
	}

	// A ticket-changing method fetches first: the new ticket is already in
	// the view when the write's reference checks run.
	freshWrite, _ := openStoreInRepo(t, readGit.RepoPath(), true)
	created, err := freshWrite.CreateIssue("Local after fetch", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatalf("CreateIssue failed: %v", err)
	}
	if _, err := freshWrite.GetIssue(second.ID); err != nil {
		t.Errorf("write did not fetch the remote issue %s: %v", second.ID, err)
	}
	if _, err := freshWrite.GetIssue(created.ID); err != nil {
		t.Errorf("created issue missing: %v", err)
	}
	if notes := freshWrite.SyncNotes(); len(notes) != 0 {
		t.Errorf("unexpected sync notes after a clean fetch: %v", notes)
	}
}

// TestBranchStoreDryRunsDoNotFetch verifies that commands which change no
// tickets stay local even with auto_fetch on.
func TestBranchStoreDryRunsDoNotFetch(t *testing.T) {
	writer, _, origin := writerStoreWithRemote(t)
	publishIssue(t, writer, "First issue")

	_, store, gitClient := settledClone(t, origin, true)
	before := gitRunTest(t, gitClient.RepoPath(), "rev-parse", "refs/heads/issues")

	// The remote moves ahead.
	publishIssue(t, writer, "Second issue")

	if _, err := store.CompactIssues(RemovalOptions{DryRun: true}); err != nil {
		t.Fatalf("CompactIssues dry run failed: %v", err)
	}
	if _, err := store.MergeIssues("", true); err != nil {
		t.Fatalf("MergeIssues dry run failed: %v", err)
	}
	after := gitRunTest(t, gitClient.RepoPath(), "rev-parse", "refs/heads/issues")
	if after != before {
		t.Errorf("a dry run fetched: branch moved %s -> %s", before, after)
	}
}

// TestBranchStoreExplicitFetchAndSyncPaths verifies that the paths that ask
// for remote work fetch even with auto_fetch off: Fetch, PrepareWrite(true)
// (--sync), PrepareSync, and Push.
func TestBranchStoreExplicitFetchAndSyncPaths(t *testing.T) {
	writer, _, origin := writerStoreWithRemote(t)
	publishIssue(t, writer, "First issue")

	t.Run("Fetch updates the working copy without auto_fetch", func(t *testing.T) {
		_, s, _ := settledClone(t, origin, false)
		second := publishIssue(t, writer, "Second issue")
		outcome, err := s.Fetch()
		if err != nil {
			t.Fatalf("Fetch failed: %v", err)
		}
		if !outcome.Fetched || !outcome.Moved || outcome.BranchAbsent {
			t.Errorf("Fetch outcome = %+v, want fetched and moved", outcome)
		}
		if _, err := s.GetIssue(second.ID); err != nil {
			t.Errorf("Fetch did not update the working copy: %v", err)
		}
	})

	t.Run("PrepareWrite(true) fetches with auto_fetch off", func(t *testing.T) {
		_, s, _ := settledClone(t, origin, false)
		third := publishIssue(t, writer, "Third issue")
		if err := s.PrepareWrite(true); err != nil {
			t.Fatalf("PrepareWrite(true) failed: %v", err)
		}
		if _, err := s.GetIssue(third.ID); err != nil {
			t.Errorf("PrepareWrite(true) did not fetch: %v", err)
		}
	})

	t.Run("PrepareWrite(false) does not fetch with auto_fetch off", func(t *testing.T) {
		_, s, gitClient := settledClone(t, origin, false)
		before := gitRunTest(t, gitClient.RepoPath(), "rev-parse", "refs/heads/issues")
		fourth := publishIssue(t, writer, "Fourth issue")
		if err := s.PrepareWrite(false); err != nil {
			t.Fatalf("PrepareWrite(false) failed: %v", err)
		}
		after := gitRunTest(t, gitClient.RepoPath(), "rev-parse", "refs/heads/issues")
		if after != before {
			t.Errorf("PrepareWrite(false) fetched with auto_fetch off: %s -> %s", before, after)
		}
		if _, err := s.GetIssue(fourth.ID); err == nil {
			t.Error("auto_fetch off still brought the remote issue in")
		}
	})

	t.Run("PrepareSync fetches before the commit", func(t *testing.T) {
		_, s, _ := settledClone(t, origin, false)
		fifth := publishIssue(t, writer, "Fifth issue")
		if err := s.PrepareSync(); err != nil {
			t.Fatalf("PrepareSync failed: %v", err)
		}
		if _, err := s.GetIssue(fifth.ID); err != nil {
			t.Errorf("PrepareSync did not fetch: %v", err)
		}
	})

	t.Run("Push fetches and fast-forwards first", func(t *testing.T) {
		_, s, gitClient := settledClone(t, origin, false)
		sixth := publishIssue(t, writer, "Sixth issue")
		if err := s.Push(); err != nil {
			t.Fatalf("Push failed: %v", err)
		}
		local := gitRunTest(t, gitClient.RepoPath(), "rev-parse", "refs/heads/issues")
		remote := gitRunTest(t, origin, "rev-parse", "refs/heads/issues")
		if local != remote {
			t.Errorf("push did not bring the local branch up to date: local %s remote %s", local, remote)
		}
		if _, err := s.GetIssue(sixth.ID); err != nil {
			t.Errorf("push path did not fetch the remote issue: %v", err)
		}
	})
}
