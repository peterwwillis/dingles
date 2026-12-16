package store

import (
	"testing"

	"peterw.io/dingles/internal/types"
)

// eachStore runs fn against a fresh store in every storage mode. Readiness
// (decision 20) is a rule about tickets, not about where they are stored, so
// both implementations must answer it identically.
func eachStore(t *testing.T, fn func(t *testing.T, s Store)) {
	t.Helper()
	for _, mode := range []types.Mode{types.ModeBranch, types.ModeJSONL} {
		mode := mode
		t.Run(string(mode), func(t *testing.T) {
			s, err := New(t.TempDir(), mode, nil)
			if err != nil {
				t.Fatalf("failed to create store: %v", err)
			}
			fn(t, s)
		})
	}
}

func readyIDs(report ReadyReport) map[string]bool {
	ids := make(map[string]bool, len(report.Ready))
	for _, issue := range report.Ready {
		ids[issue.ID] = true
	}
	return ids
}

func TestReadyExcludesClosedAndBlocked(t *testing.T) {
	eachStore(t, func(t *testing.T, s Store) {
		parent, _ := s.CreateIssue("Parent", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		child, _ := s.CreateIssue("Child", "", types.TypeTask, types.PriorityP0, "", "", []string{parent.ID}, nil, false)
		closed, _ := s.CreateIssue("Done", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		blocked, _ := s.CreateIssue("Blocked", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		free, _ := s.CreateIssue("Free", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
		closeNow(t, s, closed.ID, "done")
		blockedStatus := types.StatusBlocked
		if _, err := s.UpdateIssue(blocked.ID, "", "", "", "", "", nil, nil, nil, &blockedStatus, false); err != nil {
			t.Fatalf("blocking issue failed: %v", err)
		}

		report, err := s.GetReadyIssues(ReadyFilter{})
		if err != nil {
			t.Fatalf("ready failed: %v", err)
		}
		ids := readyIDs(report)
		if !ids[parent.ID] || !ids[free.ID] {
			t.Errorf("unblocked tickets should be ready: got %v", report.Ready)
		}
		if ids[child.ID] {
			t.Error("a ticket with an open dependency is not ready")
		}
		if ids[closed.ID] {
			t.Error("a closed ticket is not ready")
		}
		if ids[blocked.ID] {
			t.Error("a blocked ticket is not ready")
		}

		// Closing the blocker releases the child.
		closeNow(t, s, parent.ID, "done")
		report, _ = s.GetReadyIssues(ReadyFilter{})
		if ids := readyIDs(report); !ids[child.ID] {
			t.Error("the child should be ready once its dependency closes")
		}
	})
}

func TestReadyHidesAndReportsMissingDependencies(t *testing.T) {
	eachStore(t, func(t *testing.T, s Store) {
		// --force records a reference to a ticket this store does not hold, the
		// way a typo or an unsynced branch would.
		orphan, _ := s.CreateIssue("Orphan", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		if err := s.AddDependency(orphan.ID, "ding-ffffffff", true); err != nil {
			t.Fatalf("forced dependency failed: %v", err)
		}
		free, _ := s.CreateIssue("Free", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		report, err := s.GetReadyIssues(ReadyFilter{})
		if err != nil {
			t.Fatalf("ready failed: %v", err)
		}

		if ids := readyIDs(report); ids[orphan.ID] {
			t.Error("a ticket whose dependency does not exist is not ready")
		}
		if !readyIDs(report)[free.ID] {
			t.Error("an unaffected ticket should still be ready")
		}

		if len(report.MissingDependencies) != 1 {
			t.Fatalf("the hidden ticket should be reported: %+v", report.MissingDependencies)
		}
		got := report.MissingDependencies[0]
		if got.IssueID != orphan.ID {
			t.Errorf("reported issue: got %s, want %s", got.IssueID, orphan.ID)
		}
		if len(got.Missing) != 1 || got.Missing[0] != "ding-ffffffff" {
			t.Errorf("reported missing IDs: got %v, want [ding-ffffffff]", got.Missing)
		}
	})
}

func TestReadyHidesOtherPeoplesWork(t *testing.T) {
	eachStore(t, func(t *testing.T, s Store) {
		// Assigned but not started: still open, so it is ready work — for the
		// person who holds it and nobody else.
		alices, _ := s.CreateIssue("Alice's", "", types.TypeTask, types.PriorityP0, "alice", "", nil, nil, false)
		bobs, _ := s.CreateIssue("Bob's", "", types.TypeTask, types.PriorityP0, "bob", "", nil, nil, false)
		free, _ := s.CreateIssue("Free", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		started, _ := s.CreateIssue("Started", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		if _, err := s.ClaimIssue(started.ID, "alice", false); err != nil {
			t.Fatalf("claim failed: %v", err)
		}

		report, err := s.GetReadyIssues(ReadyFilter{Assignee: "alice"})
		if err != nil {
			t.Fatalf("ready failed: %v", err)
		}
		ids := readyIDs(report)
		if !ids[alices.ID] || !ids[free.ID] {
			t.Errorf("alice should see her own and unclaimed work: got %v", ids)
		}
		if ids[bobs.ID] {
			t.Error("alice should not see bob's ticket")
		}
		if ids[started.ID] {
			t.Error("started work is not ready work, even for the person doing it")
		}

		// Hidden, but not reported: somebody else's claim is not a problem.
		if len(report.MissingDependencies) != 0 {
			t.Errorf("another assignee is not a data problem: %+v", report.MissingDependencies)
		}
		held := make(map[string]bool, len(report.HeldElsewhere))
		for _, issue := range report.HeldElsewhere {
			held[issue.ID] = true
		}
		if !held[bobs.ID] || len(held) != 1 {
			t.Errorf("held-elsewhere should be exactly bob's ticket: %v", held)
		}

		// With no identity nothing is hidden for being held: the caller asked
		// about the whole board, not about themselves.
		report, _ = s.GetReadyIssues(ReadyFilter{})
		if ids := readyIDs(report); !ids[bobs.ID] || !ids[alices.ID] {
			t.Errorf("an empty filter should not hide held tickets: %v", ids)
		}
	})
}

func TestReadyOrdersByPriorityThenAge(t *testing.T) {
	eachStore(t, func(t *testing.T, s Store) {
		low, _ := s.CreateIssue("Low", "", types.TypeTask, types.PriorityP3, "", "", nil, nil, false)
		high, _ := s.CreateIssue("High", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		mid, _ := s.CreateIssue("Mid", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		report, err := s.GetReadyIssues(ReadyFilter{})
		if err != nil {
			t.Fatalf("ready failed: %v", err)
		}
		want := []string{high.ID, mid.ID, low.ID}
		if len(report.Ready) != len(want) {
			t.Fatalf("ready count: got %d, want %d", len(report.Ready), len(want))
		}
		for i, id := range want {
			if report.Ready[i].ID != id {
				t.Errorf("position %d: got %s, want %s", i, report.Ready[i].ID, id)
			}
		}
	})
}
