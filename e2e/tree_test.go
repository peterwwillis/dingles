package e2e

import (
	"strings"
	"testing"
)

// treeLine finds the line that draws the ticket id (not a see-above reference).
func treeLine(out, id string) string {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, id+"  ") {
			return line
		}
	}
	return ""
}

// TestDinglesE2E_TreeExcludesClosed covers decision 27's default: every ticket
// appears except closed ones, which --closed and its alias --all bring back.
func TestDinglesE2E_TreeExcludesClosed(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	open := extractCreateID(t, r.mustRun("create", "Open ticket"))
	closed := extractCreateID(t, r.mustRun("create", "Closed ticket"))
	r.mustRun("close", closed)

	stdout := r.mustRun("tree")
	if !strings.Contains(stdout, open) {
		t.Errorf("tree should draw open tickets:\n%s", stdout)
	}
	if strings.Contains(stdout, closed) {
		t.Errorf("tree should leave closed tickets out by default:\n%s", stdout)
	}

	for _, flag := range []string{"--closed", "--all"} {
		withClosed := r.mustRun("tree", flag)
		if !strings.Contains(withClosed, closed) {
			t.Errorf("tree %s should include closed tickets:\n%s", flag, withClosed)
		}
	}
}

// TestDinglesE2E_TreeNestsDependents verifies drawing B: a blocked ticket is
// nested beneath its blocker, and a ticket with two blockers is drawn once with
// the later reference pointing back.
func TestDinglesE2E_TreeNestsDependents(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	firstBlocker := extractCreateID(t, r.mustRun("create", "First blocker"))
	secondBlocker := extractCreateID(t, r.mustRun("create", "Second blocker"))
	shared := extractCreateID(t, r.mustRun("create", "Shared dependent"))
	r.mustRun("dep", "add", shared, firstBlocker)
	r.mustRun("dep", "add", shared, secondBlocker)

	stdout := r.mustRun("tree")
	sharedLine := treeLine(stdout, shared)
	if sharedLine == "" {
		t.Fatalf("tree should draw the blocked ticket:\n%s", stdout)
	}
	if !strings.HasPrefix(sharedLine, "  ") {
		t.Errorf("blocked ticket should nest beneath its blocker, got %q in:\n%s", sharedLine, stdout)
	}
	if !strings.Contains(stdout, "→ "+shared+" (see above)") {
		t.Errorf("the second reference should point back to the first drawing:\n%s", stdout)
	}
	if drawn := strings.Count(stdout, shared+"  Shared dependent"); drawn != 1 {
		t.Errorf("the shared ticket should be drawn once, got %d:\n%s", drawn, stdout)
	}
}

// TestDinglesE2E_TreeMissingIssueIsFatal covers the one fatal case in decision
// 27: a tree on a ticket that does not exist fails and names it.
func TestDinglesE2E_TreeMissingIssueIsFatal(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	_, stderr, code := r.runSplit("tree", "ding-00000000")
	if code == 0 {
		t.Fatal("tree on a non-existent ticket should fail")
	}
	if !strings.Contains(stderr, "ding-00000000") {
		t.Errorf("the failure should name the ticket: %s", stderr)
	}
}
