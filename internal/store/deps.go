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

// ErrSelfParent reports a ticket that would be its own parent. A tree node
// cannot contain itself, and unlike a dependency cycle the loop is silent: every
// tree walk simply never finishes descending.
var ErrSelfParent = fmt.Errorf("an issue cannot be its own parent")

// ErrParentTargetNotFound reports a parent pointer at a ticket this repository
// does not hold.
var ErrParentTargetNotFound = fmt.Errorf("parent issue not found")

// allowsDanglingRefs reports whether the config declares unresolvable
// references deliberate (decision 17's escape hatch for tickets kept on other
// branches or remotes). Both the write-time validation and doctor's repair read
// it, so the option means the same thing in both places (decision 19).
func allowsDanglingRefs(config *types.Config) bool {
	return config != nil && config.AllowDanglingRefs
}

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

// validateReferenceTargets is decision 17 for the write paths that carry
// references as fields (create and update): a parent or dependency the caller is
// setting must name a ticket this repository knows, and nothing may reference
// itself.
//
// Only the references the caller sets are checked. Data that already exists is
// not re-adjudicated — a dangling edge recorded with --force, or inherited from
// another branch, does not block editing the ticket that carries it. Decision 18
// keeps existing inconsistency a read-time warning, not an edit-time wall.
func validateReferenceTargets(selfID, parent string, dependsOn []string, exists func(string) bool, force, allowDanglingRefs bool) error {
	if parent != "" {
		if parent == selfID {
			return fmt.Errorf("%w: %s", ErrSelfParent, selfID)
		}
		if !force && !allowDanglingRefs && !exists(parent) {
			return fmt.Errorf("%w: %s (pass --force to record it anyway, or set allow_dangling_refs in the dingles config)", ErrParentTargetNotFound, parent)
		}
	}
	for _, dep := range dependsOn {
		if err := validateDependencyTarget(selfID, dep, exists, force, allowDanglingRefs); err != nil {
			return err
		}
	}
	return nil
}

// validateUpdatedReferences applies validateReferenceTargets to the references an
// update actually changes, so re-saving a ticket whose existing references this
// clone cannot resolve stays possible.
func validateUpdatedReferences(issue *types.Issue, parent string, dependsOn []string, exists func(string) bool, force, allowDanglingRefs bool) error {
	changedParent := ""
	if parent != "" && parent != issue.Parent {
		changedParent = parent
	}
	var addedDeps []string
	for _, dep := range dependsOn {
		if !containsID(issue.DependsOn, dep) {
			addedDeps = append(addedDeps, dep)
		}
	}
	return validateReferenceTargets(issue.ID, changedParent, addedDeps, exists, force, allowDanglingRefs)
}

// danglingRefsIntended builds the result doctor reports instead of repairing
// when the config declares unresolvable references deliberate (decision 19).
// Pruning them would delete exactly the edges the user asked to keep.
func danglingRefsIntended(config *types.Config) (RepairResult, bool) {
	if !allowsDanglingRefs(config) {
		return RepairResult{}, false
	}
	return RepairResult{
		Code:    FindingDanglingDependency,
		Action:  "not repaired: allow_dangling_refs is on, so unresolvable references are intended",
		Skipped: true,
	}, true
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
// ClearField names a field an update resets to empty.
//
// A string cannot say "set this to empty" without also saying "leave this
// alone": the empty value is a legitimate setting for a description or a
// parent, and it is the value a caller sends when it has nothing to say. Only
// the command line knows which of those it means (decision 15), so that intent
// travels here as an explicit argument instead of being guessed from the value.
// A field absent from the clear list keeps the usual "empty means unchanged"
// rule.
type ClearField int

const (
	// ClearDescription empties the description.
	ClearDescription ClearField = iota
	// ClearParent detaches the ticket from its parent.
	ClearParent
)

// applyIssueFields applies the field changes an update carries. Empty strings
// mean "unchanged" unless the field is named in clears.
func applyIssueFields(issue *types.Issue, title, description, assignee, parent string, issueType types.IssueType, priority *types.Priority, tags []string, clears []ClearField) {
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
	for _, clear := range clears {
		switch clear {
		case ClearDescription:
			issue.Description = ""
		case ClearParent:
			issue.Parent = ""
		}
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
