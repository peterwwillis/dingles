package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestDinglesE2E_BlockedStatus covers decision 39: blocked is a fifth status
// set through the normal update path, hidden from ready, shown by list and tree
// (marked !), and counted by stats.
func TestDinglesE2E_BlockedStatus(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	blocked := extractCreateID(t, r.mustRun("create", "Waiting on vendor"))
	open := extractCreateID(t, r.mustRun("create", "Ready work"))
	dependent := extractCreateID(t, r.mustRun("create", "Needs the waiting ticket"))
	r.mustRun("dep", "add", dependent, blocked)

	r.mustRun("update", "--status", "blocked", blocked)

	fields := r.issueFields(t, blocked)
	if got, _ := fields["status"].(string); got != "blocked" {
		t.Fatalf("status = %q, want blocked", got)
	}
	if _, ok := fields["closed_at"]; ok {
		t.Errorf("blocked must not carry closed_at: %v", fields["closed_at"])
	}
	if _, ok := fields["closed_reason"]; ok {
		t.Errorf("blocked must not carry closed_reason: %v", fields["closed_reason"])
	}

	// list shows blocked by default (it is not closed) and filters by it.
	listAll := r.mustRun("list")
	if !strings.Contains(listAll, blocked) {
		t.Errorf("list should show blocked tickets by default:\n%s", listAll)
	}
	if out := r.mustRun("list", "--status", "blocked"); !strings.Contains(out, blocked) || strings.Contains(out, open) {
		t.Errorf("list --status blocked should show only the blocked ticket:\n%s", out)
	}
	if out := r.mustRun("list", "--status", "open"); strings.Contains(out, blocked) {
		t.Errorf("list --status open should exclude blocked tickets:\n%s", out)
	}

	// ready excludes the blocked ticket and anything depending on it.
	ready := r.mustRun("ready")
	if strings.Contains(ready, blocked) {
		t.Errorf("blocked ticket must not be ready:\n%s", ready)
	}
	if strings.Contains(ready, dependent) {
		t.Errorf("a ticket depending on a blocked ticket must not be ready:\n%s", ready)
	}
	if !strings.Contains(ready, open) {
		t.Errorf("the open ticket should still be ready:\n%s", ready)
	}

	// tree shows blocked tickets (non-closed) and marks them.
	tree := r.mustRun("tree")
	line := treeLine(tree, blocked)
	if line == "" {
		t.Fatalf("tree should draw the blocked ticket:\n%s", tree)
	}
	if !strings.Contains(line, "[!]") {
		t.Errorf("tree should mark a blocked ticket with !, got %q", line)
	}

	// stats counts it as blocked under the published JSON key.
	stdout, stderr, code := r.runSplit("stats", "--format", "json")
	if code != 0 {
		t.Fatalf("stats --format json failed (%d): %s", code, stderr)
	}
	var doc statsDoc
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stats --format json is not valid JSON: %v\n%s", err, stdout)
	}
	if doc.Total != 3 || doc.Open != 2 || doc.Blocked != 1 {
		t.Errorf("unexpected counts: %+v\n%s", doc, stdout)
	}

	// Claiming a blocked ticket moves it to in_progress: states are not locks.
	r.mustRun("claim", "--force", blocked)
	if got, _ := r.issueFields(t, blocked)["status"].(string); got != "in_progress" {
		t.Errorf("status after claim = %q, want in_progress", got)
	}
	if out := r.mustRun("ready"); strings.Contains(out, blocked) {
		t.Errorf("the claimed ticket is in progress, not ready:\n%s", out)
	}
}

// TestDinglesE2E_BlockingClosedTicketClearsCloseMetadata verifies the blocked
// state carries no close metadata: moving a closed ticket to blocked drops
// closed_at and closed_reason like any other departure from closed.
func TestDinglesE2E_BlockingClosedTicketClearsCloseMetadata(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "Close then block"))
	r.mustRun("close", "--reason", "done", id)

	r.mustRun("update", "--status", "blocked", id)

	fields := r.issueFields(t, id)
	if got, _ := fields["status"].(string); got != "blocked" {
		t.Fatalf("status = %q, want blocked", got)
	}
	if _, ok := fields["closed_reason"]; ok {
		t.Errorf("blocking a closed ticket must clear closed_reason: %v", fields["closed_reason"])
	}
	if _, ok := fields["closed_at"]; ok {
		t.Errorf("blocking a closed ticket must clear closed_at: %v", fields["closed_at"])
	}
}
