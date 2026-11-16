package commands

import (
	"errors"
	"strings"
	"testing"

	"peterw.io/dingles/internal/store"
	"peterw.io/dingles/internal/types"
)

func TestCLI_AssignSetsHolder(t *testing.T) {
	cli := newTestCLI(t)
	issue, err := cli.Create("Assign me", "", string(types.TypeTask), "", "", 2, nil, nil, false, false)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}

	assigned, err := cli.Assign(issue.ID, "alice", false, false)
	if err != nil {
		t.Fatalf("assign failed: %v", err)
	}
	if assigned.Assignee != "alice" {
		t.Errorf("assignee = %q, want alice", assigned.Assignee)
	}
	// Ownership is not a status transition: assign leaves the state alone.
	if assigned.Status != types.StatusOpen {
		t.Errorf("status = %q, want open", assigned.Status)
	}
	if assigned.Version != issue.Version+1 {
		t.Errorf("version = %d, want %d", assigned.Version, issue.Version+1)
	}
}

func TestCLI_AssignEmptyUnassigns(t *testing.T) {
	cli := newTestCLI(t)
	issue, _ := cli.Create("Unassign me", "", string(types.TypeTask), "alice", "", 2, nil, nil, false, false)

	cleared, err := cli.Assign(issue.ID, "", false, false)
	if err != nil {
		t.Fatalf("unassign failed: %v", err)
	}
	if cleared.Assignee != "" {
		t.Errorf("assignee = %q after unassign, want empty", cleared.Assignee)
	}
	// Reassigning after unassigning works, because nobody holds it.
	if _, err := cli.Assign(issue.ID, "bob", false, false); err != nil {
		t.Fatalf("reassign failed: %v", err)
	}
}

func TestCLI_AssignRefusesForeignHolder(t *testing.T) {
	cli := newTestCLI(t)
	issue, _ := cli.Create("Held by alice", "", string(types.TypeTask), "alice", "", 2, nil, nil, false, false)

	// The caller acts as bob, who does not hold the ticket.
	cli.SetOwnershipGuard(store.OwnershipGuard{Assignee: "bob"})

	_, err := cli.Assign(issue.ID, "bob", false, false)
	if err == nil {
		t.Fatal("assigning a ticket held by alice succeeded for bob")
	}
	var conflict *types.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("error = %v, want a ConflictError", err)
	}
	if !strings.Contains(conflict.Reason, "alice") {
		t.Errorf("refusal should name the holder, got %q", conflict.Reason)
	}

	// --force is the documented takeover.
	forced, err := cli.Assign(issue.ID, "bob", false, true)
	if err != nil {
		t.Fatalf("forced assign failed: %v", err)
	}
	if forced.Assignee != "bob" {
		t.Errorf("assignee = %q after forced assign, want bob", forced.Assignee)
	}
}

func TestCLI_AssignKeepsClosedTicketClosed(t *testing.T) {
	cli := newTestCLI(t)
	issue, _ := cli.Create("Closed then assigned", "", string(types.TypeTask), "", "", 2, nil, nil, false, false)
	closeNow(t, cli, issue.ID, "done")

	// Closed is a state, not a lock (decision 21): assigning is an edit.
	assigned, err := cli.Assign(issue.ID, "alice", false, false)
	if err != nil {
		t.Fatalf("assign on a closed ticket failed: %v", err)
	}
	if assigned.Status != types.StatusClosed {
		t.Errorf("status = %q, want closed", assigned.Status)
	}
	if assigned.ClosedReason != "done" {
		t.Errorf("closed_reason = %q, want done", assigned.ClosedReason)
	}
}

func TestCLI_AssignMissingIssue(t *testing.T) {
	cli := newTestCLI(t)
	if _, err := cli.Assign("ding-missing", "alice", false, false); err == nil {
		t.Fatal("assigning a missing ticket succeeded")
	}
}
