package store

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/types"
)

// gitRepo creates a repository with one commit and returns its root.
func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@test.com"},
		{"config", "user.name", "Test"},
		{"commit", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	return dir
}

// newGitBackedStore opens a branch-mode store for a repository, with the issue
// storage branch initialized as init would create it.
func newGitBackedStore(t *testing.T, repo string) (*BranchStore, *git.Git) {
	t.Helper()
	gitClient, err := git.New(repo)
	if err != nil {
		t.Fatalf("failed to open git repo: %v", err)
	}
	if err := gitClient.CreateOrphanBranch("issues", "dingles: initialize issue storage"); err != nil {
		t.Fatalf("failed to create issues branch: %v", err)
	}

	dinglesPath := filepath.Join(repo, ".dingles")
	if err := os.MkdirAll(dinglesPath, 0o755); err != nil {
		t.Fatal(err)
	}

	s, err := New(dinglesPath, types.ModeBranch, gitClient)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	return s.(*BranchStore), gitClient
}

// TestBranchStoreCommitAndPending verifies issue changes land on the storage
// branch and that the working branch is never touched.
func TestBranchStoreCommitAndPending(t *testing.T) {
	repo := gitRepo(t)
	s, gitClient := newGitBackedStore(t, repo)

	issue, err := s.CreateIssue("Stored issue", "desc", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}

	pending, err := s.HasPendingChanges()
	if err != nil {
		t.Fatalf("HasPendingChanges failed: %v", err)
	}
	if !pending {
		t.Error("a freshly created issue should be pending")
	}

	if err := s.Commit("dingles: create issue " + issue.ID); err != nil {
		t.Fatalf("commit failed: %v", err)
	}

	pending, err = s.HasPendingChanges()
	if err != nil {
		t.Fatalf("HasPendingChanges failed: %v", err)
	}
	if pending {
		t.Error("issue should be committed after Commit")
	}

	files, err := gitClient.SnapshotBranch("refs/heads/issues", ".dingles/issues")
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("storage branch has %d files, want 1: %v", len(files), files)
	}

	// The working branch must stay clean: issue files are gitignored there.
	status, err := gitClient.PendingPaths(".")
	if err != nil {
		t.Fatalf("status failed: %v", err)
	}
	for _, line := range status {
		if strings.Contains(line, ".dingles/issues") {
			t.Errorf("issue files leaked onto the working branch: %s", line)
		}
	}
}

// TestBranchStoreHydratesFromStorageBranch verifies a fresh working copy is
// populated from the storage branch without checking it out.
func TestBranchStoreHydratesFromStorageBranch(t *testing.T) {
	repo := gitRepo(t)
	s, gitClient := newGitBackedStore(t, repo)

	issue, err := s.CreateIssue("Remote issue", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if err := s.Commit("seed"); err != nil {
		t.Fatalf("commit failed: %v", err)
	}

	// Simulate a fresh clone: no working copy, storage branch intact.
	if err := os.RemoveAll(filepath.Join(repo, ".dingles", "issues")); err != nil {
		t.Fatal(err)
	}

	fresh, err := New(filepath.Join(repo, ".dingles"), types.ModeBranch, gitClient)
	if err != nil {
		t.Fatalf("failed to reopen store: %v", err)
	}
	issues, err := fresh.ListIssues()
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	if len(issues) != 1 || issues[0].ID != issue.ID {
		t.Fatalf("hydration did not restore the issue: %+v", issues)
	}
	if branch, _ := gitClient.Branch(); branch != "main" {
		t.Errorf("hydration switched the working branch to %q", branch)
	}
}

// TestBranchStoreRefreshPreservesLocalWork verifies refresh never overwrites an
// uncommitted local edit, while still applying branch changes to untouched
// files.
func TestBranchStoreRefreshPreservesLocalWork(t *testing.T) {
	repo := gitRepo(t)
	s, gitClient := newGitBackedStore(t, repo)

	edited, err := s.CreateIssue("Edited locally", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	untouched, err := s.CreateIssue("Untouched", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("seed"); err != nil {
		t.Fatal(err)
	}

	// Remember the synced working copy, so it can be restored after the
	// branch moves (standing in for another clone pushing a change).
	saved := map[string][]byte{}
	for _, id := range []string{edited.ID, untouched.ID} {
		data, err := os.ReadFile(s.issuePath(id))
		if err != nil {
			t.Fatal(err)
		}
		saved[id] = data
	}

	// The storage branch moves on for both issues.
	stored, err := gitClient.SnapshotBranch("refs/heads/issues", ".dingles/issues")
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range stored {
		var issue types.Issue
		if err := json.Unmarshal(data, &issue); err != nil {
			t.Fatal(err)
		}
		issue.Title += " (renamed remotely)"
		updated, err := json.MarshalIndent(&issue, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, filepath.FromSlash(path)), updated, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := gitClient.CommitToBranch("issues", "remote change", []string{".dingles/issues"}); err != nil {
		t.Fatal(err)
	}

	// This working copy has not caught up yet.
	for id, data := range saved {
		if err := os.WriteFile(s.issuePath(id), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// An uncommitted local edit on top of the older content.
	if _, err := s.AddComment(edited.ID, "me", "local work", false); err != nil {
		t.Fatal(err)
	}

	fresh, err := New(filepath.Join(repo, ".dingles"), types.ModeBranch, gitClient)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := fresh.ListIssues()
	if err != nil {
		t.Fatal(err)
	}

	byID := map[string]*types.Issue{}
	for _, issue := range issues {
		byID[issue.ID] = issue
	}
	if got := byID[untouched.ID]; got == nil || !strings.Contains(got.Title, "renamed remotely") {
		t.Errorf("untouched issue was not refreshed from the branch: %+v", got)
	}
	if got := byID[edited.ID]; got == nil || strings.Contains(got.Title, "renamed remotely") {
		t.Errorf("locally edited issue was overwritten by the branch: %+v", got)
	}
	if got := byID[edited.ID]; got != nil && !strings.Contains(got.Comments[len(got.Comments)-1].Body, "local work") {
		t.Errorf("local comment lost: %+v", got)
	}
}

// TestBranchStoreRefreshKeepsLocalDeletion verifies an uncommitted local
// deletion is not resurrected by refresh.
func TestBranchStoreRefreshKeepsLocalDeletion(t *testing.T) {
	repo := gitRepo(t)
	s, gitClient := newGitBackedStore(t, repo)

	issue, err := s.CreateIssue("Doomed", "", types.TypeTask, types.PriorityP3, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("seed"); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteIssue(issue.ID, false); err != nil {
		t.Fatalf("delete failed: %v", err)
	}

	fresh, err := New(filepath.Join(repo, ".dingles"), types.ModeBranch, gitClient)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := fresh.ListIssues()
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 {
		t.Errorf("locally deleted issue was resurrected: %+v", issues)
	}

	// Committing the deletion removes it from the storage branch too.
	if err := fresh.Commit("dingles: delete issue " + issue.ID); err != nil {
		t.Fatalf("commit failed: %v", err)
	}
	stored, err := gitClient.SnapshotBranch("refs/heads/issues", ".dingles/issues")
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 0 {
		t.Errorf("deletion not recorded on the storage branch: %v", stored)
	}
}

// TestCommitRestoresIssuesLostFromWorkingCopy is the 2026-11-11 incident.
//
// A working copy that lost ticket files to something outside dingles — a
// `git clean -xdf` over the gitignored cache, a crash, an interrupted sync —
// used to be read as "these tickets were deleted", and the next --commit
// published that loss as the branch's new state. Absence is not intent, so the
// branch copy is restored before the commit instead.
func TestCommitRestoresIssuesLostFromWorkingCopy(t *testing.T) {
	repo := gitRepo(t)
	s, gitClient := newGitBackedStore(t, repo)

	kept, err := s.CreateIssue("Kept", "", types.TypeTask, types.PriorityP3, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	victim, err := s.CreateIssue("Lost", "", types.TypeTask, types.PriorityP3, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("seed"); err != nil {
		t.Fatal(err)
	}

	// Someone else's cleanup removes one file behind dingles' back.
	removedFile := findIssueFile(t, repo, victim.ID)
	if err := os.Remove(removedFile); err != nil {
		t.Fatal(err)
	}

	// A normal write, committed the way --commit does it.
	if _, err := s.CreateIssue("Created after the loss", "", types.TypeTask, types.PriorityP3, "", "", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("dingles: create issue"); err != nil {
		t.Fatal(err)
	}

	stored, err := gitClient.SnapshotBranch("refs/heads/issues", ".dingles/issues")
	if err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]bool, len(stored))
	for relPath := range stored {
		ids[filepath.Base(relPath)] = true
	}
	if !ids[victim.ID+".json"] {
		t.Fatalf("commit deleted an issue the working copy had merely lost; branch holds %d issue(s)", len(stored))
	}
	if !ids[kept.ID+".json"] {
		t.Fatalf("unrelated issue disappeared from the branch")
	}
	if _, err := os.Stat(removedFile); err != nil {
		t.Errorf("lost issue file was not restored to the working copy: %v", err)
	}

	// The repair is reported rather than done in silence: it is a finding about
	// this commit, so the CLI drains and prints it as the usual warning.
	restored := false
	for _, finding := range s.TakePendingFindings() {
		if finding.Code == FindingIncompleteWorkingCopy && strings.Contains(finding.Message, "restored") {
			restored = true
		}
	}
	if !restored {
		t.Errorf("restoring a lost issue was not reported as a finding about the commit")
	}
}

// findIssueFile locates the on-disk file for an issue id.
func findIssueFile(t *testing.T, repo, id string) string {
	t.Helper()
	var found string
	err := filepath.WalkDir(filepath.Join(repo, ".dingles", "issues"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if d.Name() == id+".json" {
			found = path
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found == "" {
		t.Fatalf("no file on disk for %s", id)
	}
	return found
}

// TestBranchStoreCustomIssuesBranch verifies issues_branch is honoured.
func TestBranchStoreCustomIssuesBranch(t *testing.T) {
	repo := gitRepo(t)
	gitClient, err := git.New(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := gitClient.CreateOrphanBranch("tickets", "init"); err != nil {
		t.Fatal(err)
	}

	dinglesPath := filepath.Join(repo, ".dingles")
	if err := os.MkdirAll(dinglesPath, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := types.DefaultConfig()
	cfg.StorageMode = types.ModeBranch
	cfg.IssuesBranch = "tickets"
	data, err := cfg.DocumentedJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dinglesPath, "config.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := New(dinglesPath, types.ModeBranch, gitClient)
	if err != nil {
		t.Fatal(err)
	}
	issue, err := s.CreateIssue("Custom branch issue", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("seed"); err != nil {
		t.Fatal(err)
	}

	files, err := gitClient.SnapshotBranch("refs/heads/tickets", ".dingles/issues")
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	if len(files) != 1 {
		t.Errorf("issue not stored on the configured branch: %v", files)
	}
	if tip, err := gitClient.ResolveCommit("refs/heads/issues"); err == nil {
		t.Errorf("unexpected commit on the default branch: %s", tip)
	}
	_ = issue
}
