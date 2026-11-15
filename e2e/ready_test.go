package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestDinglesE2E_ReadyIsPerPerson covers decision 20's "tickets claimed by
// somebody else are not ready for you": the answer depends on who is asking, the
// default is the caller, and --assignee asks on somebody else's behalf.
func TestDinglesE2E_ReadyIsPerPerson(t *testing.T) {
	r := newStorageRepo(t)
	r.env = []string{"USER=carol"}
	r.mustRun("init", "--mode", "branch")

	alices := extractCreateID(r.mustRun("create", "--assignee", "alice", "Alice's ticket"))
	bobs := extractCreateID(r.mustRun("create", "--assignee", "bob", "Bob's ticket"))
	free := extractCreateID(r.mustRun("create", "Nobody's ticket yet"))

	// Default: carol's readiness. She holds nothing, so she sees the unclaimed
	// ticket and neither colleague's.
	out := r.mustRun("ready")
	if !strings.Contains(out, free) {
		t.Errorf("an unclaimed ticket should be ready for anybody:\n%s", out)
	}
	for _, hidden := range []string{alices, bobs} {
		if strings.Contains(out, hidden) {
			t.Errorf("a ticket held by somebody else is not ready for carol:\n%s", out)
		}
	}

	// Asking for alice is a question about alice, not about carol.
	out = r.mustRun("ready", "--assignee", "alice")
	if !strings.Contains(out, alices) {
		t.Errorf("alice's ticket should be ready for alice:\n%s", out)
	}
	if strings.Contains(out, bobs) {
		t.Errorf("bob's ticket is not ready for alice:\n%s", out)
	}

	// Working on a ticket takes it out of ready altogether: started work is not
	// work to start.
	r.mustRun("claim", "--assignee", "alice", alices)
	if out := r.mustRun("ready", "--assignee", "alice"); strings.Contains(out, alices) {
		t.Errorf("claimed work should not be listed as ready:\n%s", out)
	}
	if out := r.mustRun("ready", "--assignee", "alice"); !strings.Contains(out, free) {
		t.Errorf("the unclaimed ticket should still be ready:\n%s", out)
	}
}

// TestDinglesE2E_ReadyReportsMissingDependency covers the rest of decision 20: an
// unresolvable dependency hides the ticket, the command says so, and it names
// both the command that lists the ticket and the one that removes the reference.
// It also keeps decision 29's promise: the JSON on stdout stays a plain array,
// because the warning goes to stderr.
func TestDinglesE2E_ReadyReportsMissingDependency(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	// Create first: a read warning would otherwise become the first output line
	// and extractCreateID only reads the first line.
	orphan := extractCreateID(r.mustRun("create", "Orphan"))
	free := extractCreateID(r.mustRun("create", "Free"))
	r.mustRun("dep", "add", "--force", orphan, "ding-ffffffff")

	stdout, stderr, code := r.runSplit("ready", "--format", "json")
	if code != 0 {
		t.Fatalf("a hidden ticket is not a failure: exit %d\n%s%s", code, stdout, stderr)
	}

	// The warning is a warning: it names the ticket, the dependency, and the two
	// commands that repair it.
	for _, want := range []string{orphan, "ding-ffffffff", "dingles list", "dingles dep remove " + orphan} {
		if !strings.Contains(stderr, want) {
			t.Errorf("the warning should mention %q:\n%s", want, stderr)
		}
	}
	if strings.Contains(stderr, free) {
		t.Errorf("the warning should only name the ticket it hid:\n%s", stderr)
	}

	// stdout is one JSON array and nothing else, with the hidden ticket absent.
	var ready []map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &ready); err != nil {
		t.Fatalf("ready --format json is not a JSON array: %v\n%s", err, stdout)
	}
	if len(ready) != 1 {
		t.Fatalf("expected exactly the ready ticket, got %d:\n%s", len(ready), stdout)
	}
	if ready[0]["id"] != free {
		t.Errorf("ready should list %s, got %v", free, ready[0]["id"])
	}

	// Removing the dangling reference makes the ticket workable again.
	r.mustRun("dep", "remove", orphan, "ding-ffffffff")
	if out := r.mustRun("ready"); !strings.Contains(out, orphan) {
		t.Errorf("the repaired ticket should be ready:\n%s", out)
	}
}
