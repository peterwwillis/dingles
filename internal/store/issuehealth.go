package store

import (
	"fmt"
	"strings"
	"time"

	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/types"
)

// timeNowUTC is the single place a repair stamps "now", kept as a variable so
// tests can pin it.
var timeNowUTC = func() time.Time { return time.Now().UTC() }

const (
	// FindingDanglingDependency: an issue depends on an ID that does not
	// exist, so it can never become ready and the dependency is unrepairable
	// through the normal commands unless it is removed.
	FindingDanglingDependency FindingCode = "dangling-dependency"
	// FindingUnknownParent: an issue names a parent that does not exist, so it
	// never appears under a tree root.
	FindingUnknownParent FindingCode = "unknown-parent"
	// FindingCorruptIssueData: part of the store could not be read back, so
	// issues are missing from every listing until it is repaired.
	FindingCorruptIssueData FindingCode = "corrupt-issue-data"
	// FindingMissingGitIdentity: git has no user.name/user.email, so a commit
	// dingles is about to make would fail.
	FindingMissingGitIdentity FindingCode = "missing-git-identity"
)

// issueFindings reports referential problems across the issue set: dependencies
// and parents that point at nothing. Each dangling edge is its own finding so
// the repair line is a runnable command rather than a list to sort through.
func issueFindings(issues []*types.Issue) []Finding {
	known := make(map[string]bool, len(issues))
	for _, issue := range issues {
		known[issue.ID] = true
	}

	var findings []Finding
	for _, issue := range issues {
		for _, dep := range issue.DependsOn {
			switch {
			case dep == issue.ID:
				findings = append(findings, Finding{
					Code:     FindingDanglingDependency,
					Severity: SeverityWarning,
					Message:  fmt.Sprintf("%s depends on itself, so it can never be ready", issue.ID),
					Repair:   fmt.Sprintf("dingles dep remove %s %s", issue.ID, issue.ID),
				})
			case !known[dep]:
				findings = append(findings, Finding{
					Code:     FindingDanglingDependency,
					Severity: SeverityWarning,
					Message:  fmt.Sprintf("%s depends on %s, which does not exist", issue.ID, dep),
					Repair:   fmt.Sprintf("dingles dep remove %s %s", issue.ID, dep),
				})
			}
		}
		if issue.Parent != "" && !known[issue.Parent] {
			findings = append(findings, Finding{
				Code:     FindingUnknownParent,
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("%s has parent %s, which does not exist", issue.ID, issue.Parent),
				Repair: "dingles doctor --fix (clears a parent that points at nothing); " +
					"to keep the child, point it at an existing issue first",
			})
		}
	}
	return findings
}

// dataFindings turns store-level integrity problems recorded while reading the
// store (unreadable or unparseable entries, unknown event types, hash
// mismatches) into findings. They are warnings: content that cannot be read is
// content every command is silently missing.
func dataFindings(problems []string) []Finding {
	findings := make([]Finding, 0, len(problems))
	for _, problem := range problems {
		findings = append(findings, Finding{
			Code:     FindingCorruptIssueData,
			Severity: SeverityWarning,
			Message:  problem,
			Repair:   "repair the named file by hand (or restore it from git); dingles will not guess what it said",
		})
	}
	return findings
}

// identityFindings reports a repository that cannot commit because git has no
// identity configured. The failure would otherwise appear only when dingles
// tries to write, after the issue change has already been made.
func identityFindings(gitClient *git.Git) []Finding {
	if gitClient == nil || !gitClient.IsRepo() {
		return nil
	}
	name, email := gitClient.Identity()
	var missing []string
	if name == "" {
		missing = append(missing, "user.name")
	}
	if email == "" {
		missing = append(missing, "user.email")
	}
	if len(missing) == 0 {
		return nil
	}
	return []Finding{{
		Code:     FindingMissingGitIdentity,
		Severity: SeverityWarning,
		Message: fmt.Sprintf("git has no %s configured, so committing issue changes will fail",
			strings.Join(missing, " or ")),
		Repair: "git config user.name \"Your Name\" && git config user.email you@example.com",
	}}
}

// unresolvedReferences lists, per issue, the dependency edges and the parent
// pointer that name an issue which does not exist. It is the repair plan for
// FindingDanglingDependency and FindingUnknownParent.
func unresolvedReferences(issues []*types.Issue) map[string]*referenceClearPlan {
	known := make(map[string]bool, len(issues))
	for _, issue := range issues {
		known[issue.ID] = true
	}

	plans := make(map[string]*referenceClearPlan)
	for _, issue := range issues {
		for _, dep := range issue.DependsOn {
			if dep == issue.ID || !known[dep] {
				if plans[issue.ID] == nil {
					plans[issue.ID] = &referenceClearPlan{}
				}
				plans[issue.ID].dropDeps = append(plans[issue.ID].dropDeps, dep)
			}
		}
		if issue.Parent != "" && !known[issue.Parent] {
			if plans[issue.ID] == nil {
				plans[issue.ID] = &referenceClearPlan{}
			}
			plans[issue.ID].clearParent = true
		}
	}
	return plans
}

// summarizeClear renders a repair action for the cleared references.
func summarizeClear(cleared []string) string {
	if len(cleared) == 0 {
		return "no unresolvable references to clear"
	}
	return "cleared " + strings.Join(cleared, "; ")
}

// repairUnresolvableReferences clears dangling dependencies and unknown
// parents in branch mode by rewriting the affected issue files. Doctor commits
// nothing here: the working copy is the cache the next command syncs.
func (s *BranchStore) repairUnresolvableReferences() RepairResult {
	if intended, skip := danglingRefsIntended(s.config); skip {
		return intended
	}

	result := RepairResult{Code: FindingDanglingDependency}
	issues, err := s.listIssuesNoRefresh()
	if err != nil {
		result.Err = err
		return result
	}
	cleared, err := clearUnresolvableReferences(issues, s.writeIssue)
	result.Action = summarizeClear(cleared)
	result.Err = err
	return result
}

type referenceClearPlan struct {
	dropDeps    []string
	clearParent bool
}

// clearUnresolvableReferences applies the plans through write, which each store
// supplies (a file write for branch mode, an appended event for current mode).
// It returns one human-readable line per change so the repair report can say
// exactly what it removed.
func clearUnresolvableReferences(issues []*types.Issue, write func(*types.Issue) error) ([]string, error) {
	plans := unresolvedReferences(issues)
	if len(plans) == 0 {
		return nil, nil
	}

	byID := make(map[string]*types.Issue, len(issues))
	for _, issue := range issues {
		byID[issue.ID] = issue
	}

	var changed []string
	for _, issue := range issues {
		plan := plans[issue.ID]
		if plan == nil {
			continue
		}
		kept := issue.DependsOn[:0:0]
		for _, dep := range issue.DependsOn {
			drop := false
			for _, candidate := range plan.dropDeps {
				if dep == candidate {
					drop = true
					break
				}
			}
			if drop {
				changed = append(changed, fmt.Sprintf("%s: dropped dependency on %s", issue.ID, dep))
				continue
			}
			kept = append(kept, dep)
		}
		if kept == nil && issue.DependsOn != nil {
			kept = []string{}
		}
		issue.DependsOn = kept
		if plan.clearParent {
			changed = append(changed, fmt.Sprintf("%s: cleared parent %s", issue.ID, issue.Parent))
			issue.Parent = ""
		}
		issue.UpdatedAt = timeNowUTC()
		issue.Version++
		issue.Hash = issue.CalculateHash()
		if err := write(issue); err != nil {
			return changed, err
		}
	}
	return changed, nil
}
