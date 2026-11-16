package store

import (
	"testing"

	"peterw.io/dingles/internal/types"
)

// eachAssignStore runs fn against a fresh store in every storage mode: setting
// the holder is a rule about tickets (decision 14), so both implementations
// must agree on it.
func eachAssignStore(t *testing.T, fn func(t *testing.T, s Store)) {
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

func TestAssignIssueSetsAndClears(t *testing.T) {
	eachAssignStore(t, func(t *testing.T, s Store) {
		issue, err := s.CreateIssue("Assign me", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
		if err != nil {
			t.Fatalf("create failed: %v", err)
		}

		assigned, err := s.AssignIssue(issue.ID, "alice", false)
		if err != nil {
			t.Fatalf("assign failed: %v", err)
		}
		if assigned.Assignee != "alice" {
			t.Errorf("assignee = %q, want alice", assigned.Assignee)
		}
		if assigned.Status != types.StatusOpen {
			t.Errorf("status = %q, want open (assign is not a transition)", assigned.Status)
		}
		if assigned.Version != issue.Version+1 {
			t.Errorf("version = %d, want %d", assigned.Version, issue.Version+1)
		}
		if assigned.Hash != assigned.CalculateHash() {
			t.Error("hash was not recomputed")
		}

		// An empty assignee is the documented unassign, not "leave it alone".
		cleared, err := s.AssignIssue(issue.ID, "", false)
		if err != nil {
			t.Fatalf("unassign failed: %v", err)
		}
		if cleared.Assignee != "" {
			t.Errorf("assignee = %q, want empty", cleared.Assignee)
		}

		// The write is durable, not just reflected in the returned value.
		reread, err := s.GetIssue(issue.ID)
		if err != nil {
			t.Fatalf("re-read failed: %v", err)
		}
		if reread.Assignee != "" {
			t.Errorf("stored assignee = %q, want empty", reread.Assignee)
		}
		if reread.Version != cleared.Version {
			t.Errorf("stored version = %d, want %d", reread.Version, cleared.Version)
		}
	})
}

func TestAssignIssueLeavesClosedTicketClosed(t *testing.T) {
	eachAssignStore(t, func(t *testing.T, s Store) {
		issue, err := s.CreateIssue("Closed then assigned", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
		if err != nil {
			t.Fatalf("create failed: %v", err)
		}
		closed := closeNow(t, s, issue.ID, "done")

		assigned, err := s.AssignIssue(issue.ID, "alice", false)
		if err != nil {
			t.Fatalf("assign on a closed ticket failed: %v", err)
		}
		if assigned.Status != types.StatusClosed {
			t.Errorf("status = %q, want closed", assigned.Status)
		}
		if assigned.ClosedReason != "done" {
			t.Errorf("closed_reason = %q, want done", assigned.ClosedReason)
		}
		if assigned.ClosedAt == nil || closed.ClosedAt == nil || !assigned.ClosedAt.Equal(*closed.ClosedAt) {
			t.Errorf("closed_at moved: %v -> %v", closed.ClosedAt, assigned.ClosedAt)
		}
	})
}

func TestAssignIssueMissing(t *testing.T) {
	eachAssignStore(t, func(t *testing.T, s Store) {
		if _, err := s.AssignIssue("ding-missing", "alice", false); err == nil {
			t.Fatal("assigning a missing ticket succeeded")
		}
	})
}
