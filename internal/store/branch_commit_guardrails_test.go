package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"peterw.io/dingles/internal/audit"
	"peterw.io/dingles/internal/types"
)

// branchCommitMessage returns the full message of the storage branch tip.
func branchCommitMessage(t *testing.T, repo string) string {
	t.Helper()
	return runGitOutput(t, repo, "log", "-1", "--format=%B", "issues")
}

// backupRefs lists the tip-preserving refs a commit left behind.
func backupRefs(t *testing.T, repo string) []string {
	t.Helper()
	out := strings.TrimSpace(runGitOutput(t, repo, "for-each-ref", "--format=%(objectname) %(refname)", "refs/dingles/backup"))
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

// TestCommitMessageNamesTheIssueDelta pins the fix for the half of the
// 2026-11-11 incident that made it invisible: a commit that deleted 92 tickets
// was labelled `create issue ...` and said nothing about the deletion.
func TestCommitMessageNamesTheIssueDelta(t *testing.T) {
	repo := gitRepo(t)
	s, _ := newGitBackedStore(t, repo)

	first, err := s.CreateIssue("First", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateIssue("Second", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("dingles: create issue " + first.ID); err != nil {
		t.Fatal(err)
	}

	message := branchCommitMessage(t, repo)
	if !strings.HasPrefix(message, "dingles: create issue "+first.ID) {
		t.Errorf("the command's own message must stay the subject:\n%s", message)
	}
	if !strings.Contains(message, "issue files: added 2, removed 0") {
		t.Errorf("commit message does not report what it added:\n%s", message)
	}

	issues, err := s.ListIssues()
	if err != nil {
		t.Fatal(err)
	}
	var doomed string
	for _, issue := range issues {
		if issue.Title == "Second" {
			doomed = issue.ID
		}
	}
	if doomed == "" {
		t.Fatal("the second issue vanished from the working copy")
	}

	if err := s.DeleteIssue(doomed, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("dingles: delete issue " + doomed); err != nil {
		t.Fatal(err)
	}

	message = branchCommitMessage(t, repo)
	if !strings.Contains(message, "issue files: added 0, removed 1") {
		t.Errorf("commit message hides the deletion:\n%s", message)
	}
	if !strings.Contains(message, "previous tip kept as") {
		t.Errorf("a commit that removes a ticket should name its backup ref:\n%s", message)
	}
}

// TestCommitKeepsTheTipItShrinks verifies the other half: removing issues leaves
// a ref pointing at what was there, so the removal is recoverable even after the
// storage branch was pushed and its old tip is gone from history.
func TestCommitKeepsTheTipItShrinks(t *testing.T) {
	repo := gitRepo(t)
	s, _ := newGitBackedStore(t, repo)

	kept, err := s.CreateIssue("Kept", "", types.TypeTask, types.PriorityP3, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	doomed, err := s.CreateIssue("Doomed", "", types.TypeTask, types.PriorityP3, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("seed"); err != nil {
		t.Fatal(err)
	}

	if refs := backupRefs(t, repo); len(refs) != 0 {
		t.Fatalf("a commit that only adds must not leave backup refs behind: %v", refs)
	}
	tip := strings.TrimSpace(runGitOutput(t, repo, "rev-parse", "issues"))

	if err := s.DeleteIssue(doomed.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("dingles: delete issue " + doomed.ID); err != nil {
		t.Fatal(err)
	}

	refs := backupRefs(t, repo)
	if len(refs) != 1 {
		t.Fatalf("removing an issue should keep exactly one backup ref, got %v", refs)
	}
	if !strings.Contains(refs[0], tip) {
		t.Errorf("backup ref %q does not point at the tip the commit shrank (%s)", refs[0], tip)
	}
	if !strings.Contains(branchCommitMessage(t, repo), "previous tip kept as refs/dingles/backup/") {
		t.Errorf("the commit message should name the backup ref:\n%s", branchCommitMessage(t, repo))
	}

	// The removed ticket is still reachable from the ref that was kept.
	keptTipFiles := runGitOutput(t, repo, "ls-tree", "-r", "--name-only", tip)
	if !strings.Contains(keptTipFiles, doomed.ID+".json") {
		t.Errorf("the preserved tip %s does not hold the removed ticket", tip)
	}
	if !strings.Contains(keptTipFiles, kept.ID+".json") {
		t.Errorf("the preserved tip %s lost an unrelated ticket", tip)
	}

	// The branch itself really did shrink.
	branchFiles := runGitOutput(t, repo, "ls-tree", "-r", "--name-only", "issues")
	if strings.Contains(branchFiles, doomed.ID+".json") {
		t.Errorf("the deleted ticket is still on the storage branch")
	}
}

// TestBranchStoreKeepsAnAuditLog verifies every write is logged where the
// working copy cannot take the log with it. Branch mode had no command log at
// all, which is why the incident's trigger could never be established.
func TestBranchStoreKeepsAnAuditLog(t *testing.T) {
	repo := gitRepo(t)
	s, gitClient := newGitBackedStore(t, repo)

	issue, err := s.CreateIssue("Audited", "", types.TypeTask, types.PriorityP3, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("dingles: create issue " + issue.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteIssue(issue.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("dingles: delete issue " + issue.ID); err != nil {
		t.Fatal(err)
	}

	gitDir, err := gitClient.GitDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(gitDir, audit.File)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no audit log in the git directory: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected write, commit, remove and commit in the audit log, got %d line(s):\n%s", len(lines), data)
	}

	entries := make([]audit.Entry, 0, len(lines))
	for _, line := range lines {
		var entry audit.Entry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("audit line is not valid JSON (%q): %v", line, err)
		}
		entries = append(entries, entry)
	}

	events := []string{entries[0].Event, entries[1].Event, entries[2].Event, entries[3].Event}
	if got := strings.Join(events, ","); got != "write,commit,remove,commit" {
		t.Errorf("audit log records %s, want write,commit,remove,commit", got)
	}
	for _, entry := range entries {
		if entry.Time == "" || entry.PID == 0 || len(entry.Argv) == 0 || entry.Dir == "" {
			t.Errorf("audit entry is missing who/when/where: %+v", entry)
		}
	}
	if !strings.Contains(entries[0].Detail, issue.ID) {
		t.Errorf("the write entry does not name the ticket: %q", entries[0].Detail)
	}
	if !strings.Contains(entries[1].Detail, "added 1, removed 0") {
		t.Errorf("the create commit's audit detail lost its counts: %q", entries[1].Detail)
	}
	if !strings.Contains(entries[2].Detail, issue.ID) {
		t.Errorf("the removal entry does not name the ticket: %q", entries[2].Detail)
	}
	if !strings.Contains(entries[3].Detail, "removed 1") || !strings.Contains(entries[3].Detail, "refs/dingles/backup/") {
		t.Errorf("the delete commit's audit detail lost its counts or backup ref: %q", entries[3].Detail)
	}

	// It lives in the git directory, which `git clean -xdf` does not touch.
	if _, err := os.Stat(filepath.Join(repo, ".dingles", audit.File)); !os.IsNotExist(err) {
		t.Errorf("the audit log must not live in the issue working copy")
	}
}

// TestAuditLogCanBeDisabled verifies the config opt-out: with
// disable_audit_log true no audit file is written, while ticket writes still
// succeed.
func TestAuditLogCanBeDisabled(t *testing.T) {
	repo := gitRepo(t)
	s, gitClient := newGitBackedStore(t, repo)

	cfg, err := s.Config()
	if err != nil {
		t.Fatal(err)
	}
	cfg.DisableAuditLog = true
	if err := s.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}

	if _, err := s.CreateIssue("No audit", "", types.TypeTask, types.PriorityP3, "", "", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("dingles: create issue"); err != nil {
		t.Fatal(err)
	}

	gitDir, err := gitClient.GitDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(gitDir, audit.File)); !os.IsNotExist(err) {
		t.Errorf("disable_audit_log did not stop the audit log from being written")
	}
}
