package e2e

import (
	"strings"
	"testing"
)

// TestDinglesE2E_AssignForms covers the four documented spellings of ownership
// (decision 14) against the real binary: self, an explicit user, --none, and
// the unassign alias.
func TestDinglesE2E_AssignForms(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "Assign me"))
	r.env = []string{"USER=alice"}

	// No user: assign to the caller.
	out := r.mustRun("assign", id)
	if !strings.Contains(out, "Assigned issue "+id+" to alice") {
		t.Errorf("assign without a user should assign to the caller, got:\n%s", out)
	}
	if got, _ := r.issueFields(t, id)["assignee"].(string); got != "alice" {
		t.Fatalf("assignee = %q, want alice", got)
	}

	// Explicit user: alice, who holds it, hands it to bob.
	r.mustRun("assign", id, "bob")
	fields := r.issueFields(t, id)
	if got, _ := fields["assignee"].(string); got != "bob" {
		t.Errorf("assignee = %q, want bob", got)
	}
	// Assigning is not a status transition.
	if got, _ := fields["status"].(string); got != "open" {
		t.Errorf("status = %q, want open", got)
	}

	// --none and the alias both clear it, and say so. Bob holds it now, so he
	// is the one who may give it up.
	r.env = []string{"USER=bob"}
	out = r.mustRun("assign", "--none", id)
	if !strings.Contains(out, "Unassigned issue "+id) {
		t.Errorf("assign --none should report the unassignment, got:\n%s", out)
	}
	if got, _ := r.issueFields(t, id)["assignee"].(string); got != "" {
		t.Errorf("assignee = %q after --none, want empty", got)
	}

	r.mustRun("assign", id, "carol")
	r.env = []string{"USER=carol"}
	out = r.mustRun("unassign", id)
	if !strings.Contains(out, "Unassigned issue "+id) {
		t.Errorf("unassign should report the unassignment, got:\n%s", out)
	}
	if got, _ := r.issueFields(t, id)["assignee"].(string); got != "" {
		t.Errorf("assignee = %q after unassign, want empty", got)
	}
}

// TestDinglesE2E_AssignRefusesForeignHolder covers the guard: taking a ticket
// from its holder is --force, and the refusal names the holder.
func TestDinglesE2E_AssignRefusesForeignHolder(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "Held by alice"))
	r.env = []string{"USER=alice"}
	r.mustRun("claim", id)

	r.env = []string{"USER=bob"}
	stdout, stderr, code := r.runSplit("assign", id, "bob")
	if code == 0 {
		t.Fatalf("bob took alice's ticket without --force:\n%s", stdout)
	}
	if combined := stdout + stderr; !strings.Contains(combined, "alice") {
		t.Errorf("refusal should name the holder, got:\n%s", combined)
	}

	out := r.mustRun("assign", "--force", id, "bob")
	if !strings.Contains(out, "Assigned issue "+id+" to bob") {
		t.Errorf("assign --force should land, got:\n%s", out)
	}
	if got, _ := r.issueFields(t, id)["assignee"].(string); got != "bob" {
		t.Errorf("assignee = %q after forced assign, want bob", got)
	}
}

// TestDinglesE2E_AssignArgumentForms covers what the command refuses: --none
// together with a user, and the wrong number of positionals.
func TestDinglesE2E_AssignArgumentForms(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "Argument forms"))

	for _, args := range [][]string{
		{"assign"},
		{"assign", id, "alice", "bob"},
		{"assign", "--none", id, "alice"},
	} {
		stdout, stderr, code := r.runSplit(args...)
		if code == 0 {
			t.Errorf("%v succeeded, want a usage error:\n%s", args, stdout)
			continue
		}
		if combined := stdout + stderr; !strings.Contains(combined, "assign") {
			t.Errorf("%v should explain the argument form, got:\n%s", args, combined)
		}
	}
}

// TestDinglesE2E_ClaimIsAssignPlusInProgress pins the relation decision 14
// states: claim is assignment to the caller plus the in_progress transition,
// and an unassign after it leaves the status alone.
func TestDinglesE2E_ClaimIsAssignPlusInProgress(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "Claim me"))
	r.env = []string{"USER=alice"}

	r.mustRun("claim", id)
	fields := r.issueFields(t, id)
	if got, _ := fields["assignee"].(string); got != "alice" {
		t.Errorf("assignee = %q, want alice", got)
	}
	if got, _ := fields["status"].(string); got != "in_progress" {
		t.Errorf("status = %q, want in_progress", got)
	}

	// Unassigning does not walk the status back: that is update --status.
	r.mustRun("unassign", id)
	fields = r.issueFields(t, id)
	if got, _ := fields["assignee"].(string); got != "" {
		t.Errorf("assignee = %q, want empty", got)
	}
	if got, _ := fields["status"].(string); got != "in_progress" {
		t.Errorf("status = %q after unassign, want in_progress", got)
	}
}
