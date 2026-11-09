package store

import (
	"fmt"

	"peterw.io/dingles/internal/types"
)

// OwnershipGuard is the ownership condition a mutation must satisfy.
//
// The zero value guards nothing, which keeps the CLI usable as a library: a
// caller that never declares an identity gets the old permissive behaviour,
// while every command sets an identity and therefore gets the guard. That is
// deliberate — refusing by default is a command-level decision, and the rule
// itself is the same code in both cases.
type OwnershipGuard struct {
	// Assignee is the acting identity. An empty identity cannot be compared to
	// the issue's assignee, so it only enables the flags below.
	Assignee string
	// IfUnassigned refuses when the issue already carries any assignee.
	IfUnassigned bool
	// ExpectVersion, when not 0, refuses unless the issue is at that version.
	// It is a caller assertion about state, so Force does not relax it.
	ExpectVersion int
	// Force skips the ownership checks, and is the documented escape hatch for
	// deliberately taking a ticket over.
	Force bool
}

// CheckOwnership reports whether guard allows acting on issue.
//
// The reasons are written for the person or agent reading the failure: they
// name the current holder and the flag that overrides the refusal.
func CheckOwnership(issue *types.Issue, guard OwnershipGuard) error {
	if issue == nil {
		return fmt.Errorf("cannot check ownership of a missing issue")
	}

	if guard.ExpectVersion != 0 && issue.Version != guard.ExpectVersion {
		return &types.ConflictError{
			IssueID: issue.ID,
			Reason: fmt.Sprintf("version mismatch: the issue is at version %d, not the expected %d; re-read it and retry",
				issue.Version, guard.ExpectVersion),
			Current:  issue,
			Expected: guard.ExpectVersion,
		}
	}

	if guard.Force {
		return nil
	}

	if guard.IfUnassigned && issue.Assignee != "" {
		return &types.ConflictError{
			IssueID:  issue.ID,
			Reason:   fmt.Sprintf("refusing to touch an assigned issue: it is held by %s (drop --if-unassigned, or use --force to take it over)", issue.Assignee),
			Current:  issue,
			Expected: issue.Version,
		}
	}

	// No declared identity: nothing to compare against, so only the flags above
	// can refuse.
	if guard.Assignee == "" {
		return nil
	}
	if issue.Assignee != "" && issue.Assignee != guard.Assignee {
		return &types.ConflictError{
			IssueID:  issue.ID,
			Reason:   fmt.Sprintf("issue is held by %s, not by %s (use --force to take it over)", issue.Assignee, guard.Assignee),
			Current:  issue,
			Expected: issue.Version,
		}
	}
	return nil
}
