package e2e

import (
	"strings"
	"testing"
)

// TestDinglesE2E_EveryOperationIsGuarded verifies decision 13 as settled by
// ding-f08d45b1: a foreign holder blocks every operation on a ticket — a plain
// field edit, a comment, a dependency edit and a delete — not only claim,
// update --status in_progress and close. --force is the override each time.
func TestDinglesE2E_EveryOperationIsGuarded(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	held := extractCreateID(t, r.mustRun("create", "Held ticket"))
	free := extractCreateID(t, r.mustRun("create", "Free ticket"))
	if out, _, code := r.runSplit("claim", "--assignee", "ticket-holder", held); code != 0 {
		t.Fatalf("claim failed:\n%s", out)
	}

	refusals := []struct {
		op   string
		args []string
	}{
		{"rename", []string{"update", "--title", "Renamed", held}},
		{"reword", []string{"update", "--description", "Reworded", held}},
		{"comment", []string{"update", "--comment", "a note", held}},
		{"reprioritise", []string{"update", "--priority", "3", held}},
		{"change dependencies", []string{"dep", "add", held, free}},
		{"delete", []string{"delete", held}},
	}
	for _, tc := range refusals {
		stdout, stderr, code := r.runSplit(tc.args...)
		if code == 0 {
			t.Errorf("bob must not be able to %s alice's ticket:\n%s%s", tc.op, stdout, stderr)
			continue
		}
		combined := stdout + stderr
		for _, want := range []string{"ticket-holder", "--force"} {
			if !strings.Contains(combined, want) {
				t.Errorf("the refusal for %q should mention %q:\n%s", tc.op, want, combined)
			}
		}
	}

	// Nothing above may have changed the ticket.
	if out := r.mustRun("show", held); !strings.Contains(out, "Held ticket") || !strings.Contains(out, "ticket-holder") {
		t.Errorf("a refused operation changed the ticket:\n%s", out)
	}
	if out := r.mustRun("show", held); strings.Contains(out, free) {
		t.Errorf("the refused dep add still landed:\n%s", out)
	}

	// --force is what makes the refusals above succeed.
	r.mustRun("update", "--title", "Renamed", "--force", held)
	r.mustRun("update", "--comment", "a note", "--force", held)
	r.mustRun("dep", "add", "--force", held, free)
	if out := r.mustRun("show", held); !strings.Contains(out, free) {
		t.Errorf("--force dep add did not land:\n%s", out)
	}
	r.mustRun("delete", "--force", held)
	if out := r.mustRun("list", "--all"); strings.Contains(out, held) {
		t.Errorf("--force delete left the ticket behind:\n%s", out)
	}
}

// TestDinglesE2E_UnaffectedTicketsStayEditable is the control for the guard: a
// ticket nobody holds is still freely editable, so decision 13 does not turn
// unassigned work into a lock.
func TestDinglesE2E_UnaffectedTicketsStayEditable(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "Free ticket"))
	other := extractCreateID(t, r.mustRun("create", "Another free ticket"))

	r.mustRun("update", "--title", "Renamed", id)
	r.mustRun("update", "--comment", "a note", id)
	r.mustRun("dep", "add", id, other)
	if out := r.mustRun("show", id); !strings.Contains(out, "Renamed") || !strings.Contains(out, "a note") {
		t.Errorf("an unassigned ticket should stay editable:\n%s", out)
	}
}

// TestDinglesE2E_CreateFormCommentIsAllowed verifies the one case that stays
// ungated: the comment typed into the create form belongs to the creation that
// just happened, so creating a ticket for another assignee does not trip the
// ownership guard on the follow-up comment (decision 13's "cannot be
// attributed" exception).
func TestDinglesE2E_CreateFormCommentIsAllowed(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	// The comment section is the last thing in the form, so appending below its
	// marker is enough; the seed in the marker varies per run, hence the regex.
	r.env = append(r.env, `EDITOR=sed -i '/:comment>>>/a handover note'`)
	if out, stderr, code := r.runSplit("create", "--edit", "--assignee", "alice", "Created for alice"); code != 0 {
		t.Fatalf("creating a ticket for another assignee with a comment should work: code=%d\n%s%s", code, out, stderr)
	}

	out := r.mustRun("show", r.onlyIssue(t).ID)
	if !strings.Contains(out, "handover note") {
		t.Errorf("the creation comment was not recorded:\n%s", out)
	}
}
