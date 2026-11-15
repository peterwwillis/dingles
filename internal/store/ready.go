package store

import (
	"sort"

	"peterw.io/dingles/internal/types"
)

// ReadyFilter selects whose ready work the report describes. An empty Assignee
// means "anybody": nothing is hidden for being held by somebody else.
type ReadyFilter struct {
	Assignee string
}

// MissingDependency names one ticket `ready` hid because a reference it carries
// does not resolve.
type MissingDependency struct {
	IssueID string
	Missing []string
}

// ReadyReport is what `ready` can offer the caller, and what it hid and why.
//
// The three lists are separated because they call for different treatment:
// Ready is the answer to the question; HeldElsewhere is a claim by a colleague,
// which is ordinary and passes without comment; MissingDependencies is broken
// data, which the caller must be told about, since the ticket can never be
// worked until the reference is repaired.
type ReadyReport struct {
	Ready               []*types.Issue
	HeldElsewhere       []*types.Issue
	MissingDependencies []MissingDependency
}

// buildReadyReport applies the readiness rule to every ticket in the store.
//
// Ready means: open, no dependency of it is still open, every dependency it
// names exists, and nobody else holds it. The rule is written once here and used
// by both storage modes, because "ready" is a statement about tickets, not about
// where they are stored.
func buildReadyReport(issues []*types.Issue, filter ReadyFilter) ReadyReport {
	known := make(map[string]*types.Issue, len(issues))
	for _, issue := range issues {
		known[issue.ID] = issue
	}

	report := ReadyReport{}
	for _, issue := range issues {
		if issue.Status != types.StatusOpen {
			continue
		}

		missing, blocked := dependencyState(issue, known)
		if len(missing) > 0 {
			report.MissingDependencies = append(report.MissingDependencies, MissingDependency{
				IssueID: issue.ID,
				Missing: missing,
			})
			continue
		}
		if blocked {
			continue
		}
		// A ticket held by somebody else is not ready for this caller, but it is
		// not a problem either: it is somebody's work in progress.
		if filter.Assignee != "" && issue.Assignee != "" && issue.Assignee != filter.Assignee {
			report.HeldElsewhere = append(report.HeldElsewhere, issue)
			continue
		}
		report.Ready = append(report.Ready, issue)
	}

	sortForWork(report.Ready)
	sortForWork(report.HeldElsewhere)
	sort.Slice(report.MissingDependencies, func(i, j int) bool {
		return report.MissingDependencies[i].IssueID < report.MissingDependencies[j].IssueID
	})
	return report
}

// dependencyState splits an issue's dependencies into the ones no ticket holds
// and whether any dependency that does exist is still unfinished.
func dependencyState(issue *types.Issue, known map[string]*types.Issue) (missing []string, blocked bool) {
	for _, depID := range issue.DependsOn {
		dep, ok := known[depID]
		if !ok {
			missing = append(missing, depID)
			continue
		}
		if dep.Status != types.StatusClosed {
			blocked = true
		}
	}
	return missing, blocked
}

// sortForWork orders tickets the way work is picked up: highest priority first,
// then oldest, so the queue is stable between runs.
func sortForWork(issues []*types.Issue) {
	sort.Slice(issues, func(i, j int) bool {
		if issues[i].Priority != issues[j].Priority {
			return issues[i].Priority < issues[j].Priority
		}
		return issues[i].CreatedAt.Before(issues[j].CreatedAt)
	})
}
