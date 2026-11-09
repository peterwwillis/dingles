package e2e

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// listedIssue is the subset of the JSON shape the guard tests read.
type listedIssue struct {
	ID       string `json:"id"`
	Assignee string `json:"assignee"`
	Status   string `json:"status"`
	Version  int    `json:"version"`
}

// onlyIssue returns the single issue in the repository, so the tests can read
// the id, holder and version without parsing human output.
func (r *storageRepo) onlyIssue(t *testing.T) listedIssue {
	t.Helper()
	// --all, because a guard test may be looking at a ticket that a previous
	// step closed: the point is to read the state, not to filter it.
	stdout, stderr, code := r.runSplit("list", "--all", "--format", "json")
	if code != 0 {
		t.Fatalf("list --format json failed: code=%d stderr=%s", code, stderr)
	}
	var issues []listedIssue
	if err := json.Unmarshal([]byte(stdout), &issues); err != nil {
		t.Fatalf("list output is not valid JSON: %v\n%s", err, stdout)
	}
	if len(issues) != 1 {
		t.Fatalf("expected exactly one issue, got %d", len(issues))
	}
	return issues[0]
}

// TestDinglesE2E_ClaimGuard verifies a ticket another assignee holds is refused
// by default and taken over with --force (ding-ede2988b).
func TestDinglesE2E_ClaimGuard(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "Guarded ticket")
	id := r.onlyIssue(t).ID

	if out, _, code := r.runSplit("claim", "--assignee", "alice", id); code != 0 {
		t.Fatalf("the first claim should succeed:\n%s", out)
	}

	stdout, stderr, code := r.runSplit("claim", "--assignee", "bob", id)
	if code == 0 {
		t.Fatalf("bob must not be able to claim alice's ticket:\n%s%s", stdout, stderr)
	}
	combined := stdout + stderr
	for _, want := range []string{"held by alice", "--force"} {
		if !strings.Contains(combined, want) {
			t.Errorf("refusal should mention %q:\n%s", want, combined)
		}
	}
	if got := r.onlyIssue(t).Assignee; got != "alice" {
		t.Errorf("assignee changed despite the refusal: %q", got)
	}

	if out, _, code := r.runSplit("claim", "--assignee", "bob", "--force", id); code != 0 {
		t.Fatalf("--force should take the ticket over:\n%s", out)
	}
	if got := r.onlyIssue(t).Assignee; got != "bob" {
		t.Errorf("assignee = %q after --force, want bob", got)
	}
}

// TestDinglesE2E_CloseGuard verifies closing someone else's ticket is refused
// without --force.
func TestDinglesE2E_CloseGuard(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "Held ticket")
	id := r.onlyIssue(t).ID

	// A holder that cannot be this process's $USER, so the close below is
	// always a foreign close.
	if out, _, code := r.runSplit("claim", "--assignee", "ticket-holder", id); code != 0 {
		t.Fatalf("claim failed:\n%s", out)
	}

	stdout, stderr, code := r.runSplit("close", id)
	if code == 0 {
		t.Fatalf("closing another assignee's ticket must be refused:\n%s%s", stdout, stderr)
	}
	if combined := stdout + stderr; !strings.Contains(combined, "ticket-holder") {
		t.Errorf("refusal should name the holder:\n%s", combined)
	}
	if got := r.onlyIssue(t).Status; got == "closed" {
		t.Errorf("ticket was closed despite the refusal")
	}

	if out, _, code := r.runSplit("close", "--force", id); code != 0 {
		t.Fatalf("--force should close it:\n%s", out)
	}
	if got := r.onlyIssue(t).Status; got != "closed" {
		t.Errorf("status = %q after --force, want closed", got)
	}
}

// TestDinglesE2E_IfUnassigned verifies the flag refuses an assigned ticket even
// for the same identity, which is what a "only take free work" loop needs.
func TestDinglesE2E_IfUnassigned(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "Assigned ticket")
	id := r.onlyIssue(t).ID

	if out, _, code := r.runSplit("claim", "--assignee", "alice", id); code != 0 {
		t.Fatalf("claim failed:\n%s", out)
	}

	stdout, stderr, code := r.runSplit("claim", "--assignee", "alice", "--if-unassigned", id)
	if code == 0 {
		t.Fatalf("--if-unassigned must refuse an assigned ticket:\n%s%s", stdout, stderr)
	}
	if combined := stdout + stderr; !strings.Contains(combined, "--if-unassigned") {
		t.Errorf("refusal should name the flag:\n%s", combined)
	}

	if out, _, code := r.runSplit("claim", "--assignee", "alice", "--if-unassigned", "--force", id); code != 0 {
		t.Fatalf("--force should override --if-unassigned:\n%s", out)
	}
}

// TestDinglesE2E_ExpectVersion verifies the strict compare-and-swap, including
// that it applies to an ordinary update, not only to taking a ticket over.
func TestDinglesE2E_ExpectVersion(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "Versioned ticket")
	issue := r.onlyIssue(t)

	stale := strconv.Itoa(issue.Version + 1)
	stdout, stderr, code := r.runSplit("update", "--status", "open", "--expect-version", stale, issue.ID)
	if code == 0 {
		t.Fatalf("a stale --expect-version must be refused:\n%s%s", stdout, stderr)
	}
	if combined := stdout + stderr; !strings.Contains(combined, "version mismatch") {
		t.Errorf("refusal should explain the version mismatch:\n%s", combined)
	}

	if out, _, code := r.runSplit("update", "--status", "open", "--expect-version", strconv.Itoa(issue.Version), issue.ID); code != 0 {
		t.Fatalf("the matching version should be accepted:\n%s", out)
	}
}
