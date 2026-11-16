package store

import (
	"os"
	"strings"
	"testing"

	"peterw.io/dingles/internal/types"
)

// TestRepairRestoresIncompleteWorkingCopy covers the gap left by the
// commit-side restore: `doctor --fix` is the command a user runs to fix drift,
// so it has to repair the dangerous direction too — and only that direction.
//
// The three files it must tell apart are identical on disk (each is simply not
// there) and differ only in what this working copy did: one was lost, one was
// edited locally, one was removed on purpose.
func TestRepairRestoresIncompleteWorkingCopy(t *testing.T) {
	repo := gitRepo(t)
	s, _ := newGitBackedStore(t, repo)

	lost, err := s.CreateIssue("Lost", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := s.CreateIssue("Edited", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	doomed, err := s.CreateIssue("Doomed", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("seed"); err != nil {
		t.Fatal(err)
	}

	lostFile := findIssueFile(t, repo, lost.ID)
	editedFile := findIssueFile(t, repo, edited.ID)
	doomedFile := findIssueFile(t, repo, doomed.ID)

	// Lost behind dingles' back.
	if err := os.Remove(lostFile); err != nil {
		t.Fatal(err)
	}
	// Edited locally, not committed.
	original, err := os.ReadFile(editedFile)
	if err != nil {
		t.Fatal(err)
	}
	localEdit := strings.Replace(string(original), `"Edited"`, `"Edited locally"`, 1)
	if localEdit == string(original) {
		t.Fatal("the test could not stage a local edit")
	}
	if err := os.WriteFile(editedFile, []byte(localEdit), 0o644); err != nil {
		t.Fatal(err)
	}
	// Removed on purpose: delete records it in the removal ledger.
	if err := s.DeleteIssue(doomed.ID, false); err != nil {
		t.Fatal(err)
	}

	health, err := s.Health()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := findingsByCode(health)[FindingIncompleteWorkingCopy]; !ok {
		t.Fatalf("the incomplete working copy was not reported: %+v", health.Findings)
	}

	report, err := s.Repair(RepairOptions{})
	if err != nil {
		t.Fatal(err)
	}

	var repaired *RepairResult
	for i, result := range report.Results {
		if result.Code == FindingIncompleteWorkingCopy {
			repaired = &report.Results[i]
		}
	}
	if repaired == nil {
		t.Fatalf("doctor --fix declined to repair the incomplete working copy: %+v", report.Results)
	}
	if repaired.Err != nil {
		t.Fatalf("the repair failed: %v", repaired.Err)
	}
	if !strings.Contains(repaired.Action, "restored 1 issue file") {
		t.Errorf("the repair does not report what it restored: %q", repaired.Action)
	}

	// The lost file is back, with the branch's content.
	restored, err := os.ReadFile(lostFile)
	if err != nil {
		t.Fatalf("the lost issue was not restored to disk: %v", err)
	}
	if !strings.Contains(string(restored), `"Lost"`) {
		t.Errorf("the restored file is not the ticket from the branch: %s", restored)
	}

	// A file the working copy still has is never rewritten.
	after, err := os.ReadFile(editedFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != localEdit {
		t.Errorf("the repair overwrote a local edit:\nwant: %s\ngot:  %s", localEdit, after)
	}

	// A deliberate removal stays removed, and stays recorded for the next commit.
	if _, err := os.Stat(doomedFile); !os.IsNotExist(err) {
		t.Errorf("the repair resurrected a ticket this working copy removed on purpose")
	}
	rel, err := s.gitRepoRel(doomedFile)
	if err != nil {
		t.Fatal(err)
	}
	if !s.pendingRemovals()[rel] {
		t.Errorf("the repair dropped the removal ledger entry the delete recorded")
	}

	repairedHealth, err := s.Health()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := findingsByCode(repairedHealth)[FindingIncompleteWorkingCopy]; ok {
		t.Errorf("the finding survived the repair: %+v", repairedHealth.Findings)
	}
}
