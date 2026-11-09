package store

import (
	"strings"
	"testing"

	"peterw.io/dingles/internal/types"
)

// ownedIssue is the fixture for the guard matrix: an in-progress ticket held by
// alice at version 3.
func ownedIssue() *types.Issue {
	return &types.Issue{
		ID:       "ding-00000001",
		Title:    "Held ticket",
		Status:   types.StatusInProgress,
		Assignee: "alice",
		Version:  3,
	}
}

// TestCheckOwnership covers the whole matrix the claim guards rely on
// (ding-ede2988b).
func TestCheckOwnership(t *testing.T) {
	tests := []struct {
		name        string
		issue       *types.Issue
		guard       OwnershipGuard
		wantErr     bool
		wantInError []string
	}{
		{
			name:  "zero guard stays permissive for library callers",
			issue: ownedIssue(),
			guard: OwnershipGuard{},
		},
		{
			name:  "the holder may act",
			issue: ownedIssue(),
			guard: OwnershipGuard{Assignee: "alice"},
		},
		{
			name:        "another identity is refused",
			issue:       ownedIssue(),
			guard:       OwnershipGuard{Assignee: "bob"},
			wantErr:     true,
			wantInError: []string{"held by alice", "not by bob", "--force"},
		},
		{
			name:  "force takes it over",
			issue: ownedIssue(),
			guard: OwnershipGuard{Assignee: "bob", Force: true},
		},
		{
			name:  "an unassigned ticket may be claimed",
			issue: &types.Issue{ID: "ding-00000002", Status: types.StatusOpen},
			guard: OwnershipGuard{Assignee: "bob"},
		},
		{
			name:        "if-unassigned refuses an assigned ticket even for its holder",
			issue:       ownedIssue(),
			guard:       OwnershipGuard{Assignee: "alice", IfUnassigned: true},
			wantErr:     true,
			wantInError: []string{"held by alice", "--if-unassigned"},
		},
		{
			name:  "if-unassigned allows an unassigned ticket",
			issue: &types.Issue{ID: "ding-00000003", Status: types.StatusOpen},
			guard: OwnershipGuard{Assignee: "bob", IfUnassigned: true},
		},
		{
			name:    "identity matching is exact",
			issue:   ownedIssue(),
			guard:   OwnershipGuard{Assignee: "Alice"},
			wantErr: true,
		},
		{
			name:        "expect-version refuses a stale read",
			issue:       ownedIssue(),
			guard:       OwnershipGuard{Assignee: "alice", ExpectVersion: 2},
			wantErr:     true,
			wantInError: []string{"version mismatch", "version 3", "expected 2"},
		},
		{
			name:  "expect-version allows the matching version",
			issue: ownedIssue(),
			guard: OwnershipGuard{Assignee: "alice", ExpectVersion: 3},
		},
		{
			name:        "force does not relax an explicit version assertion",
			issue:       ownedIssue(),
			guard:       OwnershipGuard{Assignee: "alice", Force: true, ExpectVersion: 2},
			wantErr:     true,
			wantInError: []string{"version mismatch"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := CheckOwnership(test.issue, test.guard)
			if test.wantErr {
				if err == nil {
					t.Fatalf("expected a refusal, got none")
				}
				for _, want := range test.wantInError {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error should contain %q: %v", want, err)
					}
				}
				if !types.IsConflict(err) {
					t.Errorf("refusal should be a conflict, got %T: %v", err, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("expected no refusal, got: %v", err)
			}
		})
	}
}

// TestCheckOwnershipMissingIssue verifies a missing issue is an error rather
// than a silent allow.
func TestCheckOwnershipMissingIssue(t *testing.T) {
	if err := CheckOwnership(nil, OwnershipGuard{Assignee: "alice"}); err == nil {
		t.Fatal("a nil issue must not be accepted")
	}
}
