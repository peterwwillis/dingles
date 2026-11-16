package store

import (
	"fmt"
	"time"

	"peterw.io/dingles/internal/types"
)

// ErrSelfDependency reports a ticket that would depend on itself. It has its own
// error because a self-dependency is the one cycle a user creates by mistyping
// the ticket's own ID, and "circular dependency detected" never said which ID
// was the mistake.
var ErrSelfDependency = fmt.Errorf("an issue cannot depend on itself")

// ErrDependencyTargetNotFound reports a dependency on a ticket this repository
// does not hold.
var ErrDependencyTargetNotFound = fmt.Errorf("dependency target not found")

// validateDependencyTarget is decision 17 ("dangling dependencies are validated
// at write time") for `dep add`: the target must be a ticket this repository
// knows, and a ticket cannot depend on itself.
//
// --force and the allow_dangling_refs config option both turn off the existence
// half — the option exists for workflows that keep tickets on separate branches
// or remotes — but neither can make a self-dependency mean anything, so that
// check is never relaxed.
func validateDependencyTarget(childID, parentID string, exists func(string) bool, force, allowDanglingRefs bool) error {
	if childID == parentID {
		return fmt.Errorf("%w: %s", ErrSelfDependency, childID)
	}
	if force || allowDanglingRefs {
		return nil
	}
	if !exists(parentID) {
		return fmt.Errorf("%w: %s (pass --force to record it anyway, or set allow_dangling_refs in the dingles config)", ErrDependencyTargetNotFound, parentID)
	}
	return nil
}

// containsID reports whether ids holds want. Dependency and tag slices are
// short, compared by identity, so a linear scan is the whole implementation.
func containsID(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func checkCircularDeps(listIssues func() ([]*types.Issue, error), id string, dependsOn []string) error {
	issues, err := listIssues()
	if err != nil {
		return err
	}
	deps := make(map[string][]string)
	for _, issue := range issues {
		deps[issue.ID] = issue.DependsOn
	}
	deps[id] = dependsOn

	var visit func(node string, path map[string]bool) bool
	visit = func(node string, path map[string]bool) bool {
		if path[node] {
			return true
		}
		path[node] = true
		for _, dep := range deps[node] {
			if visit(dep, path) {
				return true
			}
		}
		delete(path, node)
		return false
	}

	path := make(map[string]bool)
	if visit(id, path) {
		return ErrCircularDep
	}
	return nil
}

// applyIssueFields applies the settable fields of an update to issue in
// place; empty strings, nil pointers and nil slices mean "unchanged".
// Shared by the update write paths of both store implementations.
func applyIssueFields(issue *types.Issue, title, description, assignee, parent string, issueType types.IssueType, priority *types.Priority, tags []string) {
	if title != "" {
		issue.Title = title
	}
	if description != "" {
		issue.Description = description
	}
	if assignee != "" {
		issue.Assignee = assignee
	}
	if parent != "" {
		issue.Parent = parent
	}
	if issueType != "" {
		issue.Type = issueType
	}
	if priority != nil {
		issue.Priority = *priority
	}
	if tags != nil {
		// A non-nil empty slice clears the tag list; nil leaves it alone.
		issue.Tags = tags
	}
}

// applyStatusFields moves issue to status while keeping the close metadata
// consistent with the lifecycle: entering "closed" stamps closed_at and
// records reason, leaving "closed" clears both, and re-closing re-records the
// reason only when it actually differs. A nil status means "unchanged".
func applyStatusFields(issue *types.Issue, status *types.Status, reason string) {
	if status == nil {
		return
	}

	if *status == issue.Status {
		// Re-closing a closed ticket is not a new closure: the timestamp it
		// was closed at is the fact being recorded, so it only moves when a
		// different reason says this is a second closure (decision 12). The
		// same reason, or none, leaves the ticket entirely alone.
		if *status == types.StatusClosed && reason != "" && reason != issue.ClosedReason {
			now := time.Now().UTC()
			issue.ClosedAt = &now
			issue.ClosedReason = reason
		}
		return
	}

	if *status == types.StatusClosed {
		now := time.Now().UTC()
		issue.ClosedAt = &now
		issue.ClosedReason = reason
	} else {
		issue.ClosedAt = nil
		issue.ClosedReason = ""
	}
	issue.Status = *status
}
