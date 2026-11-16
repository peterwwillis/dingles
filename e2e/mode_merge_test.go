package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2E_MergeConsolidatesStorageModes covers decision 24: the two
// storage layouts both live under .dingles/, so switching modes leaves tickets
// the newly configured mode cannot see, and `merge` is how they come across.
func TestDinglesE2E_MergeConsolidatesStorageModes(t *testing.T) {
	t.Run("BranchModePicksUpTheEventLog", func(t *testing.T) {
		r := newStorageRepo(t)
		r.mustRun("init")

		kept := extractCreateID(t, r.mustRun("create", "Filed in current mode"))
		other := extractCreateID(t, r.mustRun("create", "Also filed in current mode"))

		// Switching modes leaves events.jsonl behind; branch mode cannot read it.
		r.setConfigValue("storage_mode", "branch")
		if out := r.mustRun("list"); !strings.Contains(out, "No issues") && strings.Contains(out, kept) {
			t.Fatalf("branch mode still shows the event log's ticket, so there is nothing to merge: %s", out)
		}

		dry := r.run("merge", "--dry-run")
		if dry.code != 0 {
			t.Fatalf("merge --dry-run failed: %s", dry.out)
		}
		if !strings.Contains(dry.out, "Would merge from the working tree (current layout): 2 added") {
			t.Errorf("dry run said %q, want it to name both tickets as pending", dry.out)
		}
		if out := r.run("list").out; strings.Contains(out, kept) {
			t.Errorf("dry run wrote the tickets anyway: %s", out)
		}

		out := r.mustRun("merge")
		if !strings.Contains(out, "Merged from the working tree (current layout): 2 added") {
			t.Errorf("merge said %q, want two tickets added", out)
		}

		listed := r.mustRun("list")
		for _, id := range []string{kept, other} {
			if !strings.Contains(listed, id) {
				t.Errorf("%s is missing after the merge: %s", id, listed)
			}
		}
		if fields := r.issueFields(t, kept); fields["title"] != "Filed in current mode" {
			t.Errorf("title = %q, want the ticket as it was filed", fields["title"])
		}

		// A second merge has nothing left to do: the merge adds, never repeats.
		again := r.mustRun("merge")
		if !strings.Contains(again, "0 added") {
			t.Errorf("second merge said %q, want nothing added", again)
		}
	})

	t.Run("CurrentModePicksUpIssueDocuments", func(t *testing.T) {
		r := newStorageRepo(t)
		r.mustRun("init", "--mode", "branch")

		id := extractCreateID(t, r.mustRun("create", "Filed in branch mode"))

		r.setConfigValue("storage_mode", "current")
		if out := r.mustRun("list"); strings.Contains(out, id) {
			t.Fatalf("current mode already sees the issue document: %s", out)
		}

		out := r.mustRun("merge")
		if !strings.Contains(out, "Merged from the working tree (branch layout): 1 added") {
			t.Errorf("merge said %q, want the issue document imported", out)
		}
		if listed := r.mustRun("list"); !strings.Contains(listed, id) {
			t.Errorf("%s is missing after the merge: %s", id, listed)
		}
	})

	t.Run("ConflictsAreReportedAndLeftAlone", func(t *testing.T) {
		r := newStorageRepo(t)
		r.mustRun("init", "--mode", "branch")

		id := extractCreateID(t, r.mustRun("create", "Filed in branch mode"))
		r.setConfigValue("storage_mode", "current")
		r.mustRun("merge")

		// Both layouts now hold the ticket; change it in one of them only.
		r.mustRun("update", "--title", "Changed in current mode", id)

		out := r.mustRun("merge")
		if !strings.Contains(out, "1 conflicting") {
			t.Errorf("merge said %q, want the drift reported as a conflict", out)
		}
		if !strings.Contains(out, id) {
			t.Errorf("merge said %q, want it to name %s", out, id)
		}
		if title := r.issueFields(t, id)["title"]; title != "Changed in current mode" {
			t.Errorf("title = %q, want the local copy untouched: a merge does not overwrite", title)
		}
	})

	t.Run("BranchArgumentReadsAnotherBranch", func(t *testing.T) {
		r := newStorageRepo(t)
		r.mustRun("init")
		r.commitInit()

		// File a ticket in current mode on a feature branch, then come back.
		r.mustGit("checkout", "-q", "-b", "feature-x")
		onFeature := extractCreateID(t, r.mustRun("create", "Filed on the feature branch"))
		r.mustGit("add", "-A")
		r.mustGit("commit", "-q", "-m", "file a ticket")
		r.mustGit("checkout", "-q", "main")

		if out := r.mustRun("list"); strings.Contains(out, onFeature) {
			t.Fatalf("main already sees the feature branch's ticket: %s", out)
		}

		out := r.mustRun("merge", "feature-x")
		if !strings.Contains(out, "Merged from branch feature-x (current layout): 1 added") {
			t.Errorf("merge said %q, want the branch's ticket imported", out)
		}
		if listed := r.mustRun("list"); !strings.Contains(listed, onFeature) {
			t.Errorf("%s is missing after the merge: %s", onFeature, listed)
		}
	})

	t.Run("RewritingTheTreeUnchangedIsNotAMerge", func(t *testing.T) {
		r := newStorageRepo(t)
		r.mustRun("init", "--mode", "branch")
		r.commitInit()

		id := extractCreateID(t, r.mustRun("create", "Filed in branch mode"))

		// The configured mode's own tickets are read back out of the tree;
		// finding them again is not a merge, and saying so is the whole point
		// of the "already here" count.
		out := r.mustRun("merge")
		if !strings.Contains(out, "1 already here") {
			t.Errorf("merge said %q, want the ticket counted as already present", out)
		}
		if out := r.mustRun("merge", "--dry-run"); !strings.Contains(out, "0 added") {
			t.Errorf("dry run said %q, want nothing to add", out)
		}
		_ = id
	})
}

// TestDinglesE2E_MergeRejectsExtraArguments pins the positional rule: one
// optional source branch, because the working tree is the default source.
func TestDinglesE2E_MergeRejectsExtraArguments(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init")

	result := r.run("merge", "feature-a", "feature-b")
	if result.code == 0 {
		t.Fatalf("merge accepted two source branches: %s", result.out)
	}
	if !strings.Contains(result.out, "unexpected argument") {
		t.Errorf("merge said %q, want it to complain about the extra argument", result.out)
	}
}

// TestDinglesE2E_MergeIgnoresNonIssueFiles makes sure a merge does not try to
// import the files that share the .dingles directory with the issues.
func TestDinglesE2E_MergeIgnoresNonIssueFiles(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	if _, err := os.Stat(filepath.Join(r.dir, ".dingles", "config.json")); err != nil {
		t.Fatalf("expected a config file to exist: %v", err)
	}

	out := r.mustRun("merge")
	if strings.Contains(out, "added") && !strings.Contains(out, "0 added") {
		t.Errorf("merge imported something from a store with no issues: %s", out)
	}
}
