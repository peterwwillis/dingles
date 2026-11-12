package store

import (
	"time"

	"peterw.io/dingles/internal/types"
)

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
// records reason, leaving "closed" clears both. A nil status (or the status
// the issue already has) means "unchanged".
func applyStatusFields(issue *types.Issue, status *types.Status, reason string) {
	if status == nil || *status == issue.Status {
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
