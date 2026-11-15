package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestDinglesE2E_CurrentModeHealthReport covers the current-mode side of the
// storage-health renderer: the report names the mode, has no storage branch to
// name, and both commands say "nothing to do" with wording that matches their
// job (status reports, doctor repairs).
func TestDinglesE2E_CurrentModeHealthReport(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "current")

	out := r.mustRun("status")
	if !strings.Contains(out, "current") {
		t.Errorf("status should name the current mode:\n%s", out)
	}
	if strings.Contains(out, "Storage branch") {
		t.Errorf("current mode has no storage branch to report:\n%s", out)
	}
	if !strings.Contains(out, "No problems found.") {
		t.Errorf("a fresh current-mode repository is healthy:\n%s", out)
	}

	// The machine-readable document keeps the same shape: the branch field is
	// absent rather than empty, so a consumer can tell the modes apart.
	stdout, stderr, code := r.runSplit("status", "--format", "json")
	if code != 0 {
		t.Fatalf("status --format json failed: exit %d\n%s%s", code, stdout, stderr)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &doc); err != nil {
		t.Fatalf("status --format json is not one JSON document: %v\n%s", err, stdout)
	}
	if doc["mode"] != "current" {
		t.Errorf("mode field: got %v, want current", doc["mode"])
	}
	if _, ok := doc["storage_branch"]; ok {
		t.Errorf("current mode should omit storage_branch entirely: %v", doc)
	}
	if doc["healthy"] != true {
		t.Errorf("a fresh current-mode repository is healthy: %v", doc)
	}

	if out := r.mustRun("doctor"); !strings.Contains(out, "Nothing to repair.") {
		t.Errorf("doctor should have nothing to repair:\n%s", out)
	}
}

// TestDinglesE2E_BranchModeWithoutGit covers the --no-git path: with no git
// client the git-backed checks are skipped, not failed, so status still produces
// a report and exits 0 in a repository that is otherwise unreadable to the store.
func TestDinglesE2E_BranchModeWithoutGit(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	stdout, stderr, code := r.runSplit("--no-git", "status")
	if code != 0 {
		t.Fatalf("status --no-git should not fail: exit %d\n%s%s", code, stdout, stderr)
	}
	if strings.Contains(stdout, "not initialized") {
		t.Errorf("--no-git should skip git checks, not fail the command:\n%s", stdout)
	}
	if !strings.Contains(stdout, "Storage mode:") || !strings.Contains(stdout, "branch") {
		t.Errorf("the report should still name the storage mode:\n%s", stdout)
	}
	if !strings.Contains(stdout, "No problems found.") {
		t.Errorf("a repository the store cannot inspect is not a failing repository:\n%s", stdout)
	}

	out := r.mustRun("--no-git", "doctor")
	if !strings.Contains(out, "Nothing to repair.") {
		t.Errorf("doctor --no-git should report nothing to repair:\n%s", out)
	}
}
