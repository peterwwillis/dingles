package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/types"
)

// RepairOptions selects what a repair pass is allowed to change.
type RepairOptions struct {
	// Branches allows ref surgery: creating a missing storage branch and
	// trimming one that still carries code files. It is off by default
	// because a moved ref is shared with every clone that fetches it, while
	// the other repairs only touch the index, .gitignore and config.json.
	Branches bool
}

// RepairResult records one repair a pass performed or declined.
type RepairResult struct {
	Code    FindingCode
	Action  string
	Skipped bool
	Err     error
}

// RepairReport is what a repair pass did, in the order it did it.
type RepairReport struct {
	Results []RepairResult
}

// Empty reports whether the pass had nothing to do.
func (r RepairReport) Empty() bool {
	return len(r.Results) == 0
}

// String renders the pass as one audit-log line, so the log says what a repair
// changed instead of only that doctor ran.
func (r RepairReport) String() string {
	parts := make([]string, 0, len(r.Results))
	for _, result := range r.Results {
		detail := result.Action
		if result.Err != nil {
			detail = "failed: " + result.Err.Error()
		}
		parts = append(parts, string(result.Code)+": "+detail)
	}
	return strings.Join(parts, "; ")
}

// Failed returns the first repair error, so a caller can fail the command while
// still having rendered every result.
func (r RepairReport) Failed() error {
	for _, result := range r.Results {
		if result.Err != nil {
			return fmt.Errorf("%s: %w", result.Code, result.Err)
		}
	}
	return nil
}

// Repair applies the repairs for every finding it can fix, in a fixed order:
// index and ignore-file hygiene first, then the config, then the storage branch.
//
// It never pushes and never deletes issue data; the only destructive-looking
// step, trimming a storage branch, is done through a normal commit that keeps
// the old tip as a backup ref and keeps the history intact.
func (s *BranchStore) Repair(opts RepairOptions) (RepairReport, error) {
	report := RepairReport{}
	health, err := s.Health()
	if err != nil {
		return report, err
	}

	// Which findings need a commit of their own? The branch repairs commit the
	// working copy as part of moving the branch, so a separate commit for
	// pending changes would move the tip they are about to inspect.
	byCode := make(map[FindingCode]bool, len(health.Findings))
	for _, finding := range health.Findings {
		byCode[finding.Code] = true
	}

	// Move tickets stranded in the other storage layout first: the stray-event-log
	// repair removes the old event log, so importing has to happen before it.
	if byCode[FindingOtherModeTickets] {
		report.Results = append(report.Results, s.repairOtherModeTickets())
	}

	referencesRepaired := false
	for _, finding := range health.Findings {
		if finding.Code == FindingOtherModeTickets {
			continue
		}
		switch finding.Code {
		case FindingTrackedIssueCache:
			report.Results = append(report.Results, s.repairTrackedCache())
		case FindingMissingIgnoreEntries:
			report.Results = append(report.Results, s.repairIgnoreEntries())
		case FindingStrayEventLog:
			report.Results = append(report.Results, s.repairStrayEventLog())
		case FindingPendingChanges:
			// Committing the working copy to the storage branch is the safe
			// direction: Commit restores every issue file the branch holds and
			// the working copy lost (unless this working copy deleted it on
			// purpose, which the removal ledger records), so a repair can only
			// add or edit what the branch has, never remove a ticket from it.
			if byCode[FindingMissingStorageBranch] || byCode[FindingStorageBranchHasCode] {
				// The branch repair does this commit, and only with
				// --fix-branches. Saying nothing here keeps the report honest:
				// the finding below names the flag.
				continue
			}
			if len(s.pendingRemovals()) > 0 {
				// A deliberate delete is the user's decision, not drift. It is
				// recorded in the removal ledger, and `dingles sync` is the
				// command that commits it.
				report.Results = append(report.Results, RepairResult{
					Code:    finding.Code,
					Action:  "not committed: the working copy records deliberate deletions, and `dingles sync` is the command that commits those",
					Skipped: true,
				})
				continue
			}
			report.Results = append(report.Results, s.repairPendingChanges())
		case FindingIncompleteWorkingCopy:
			// Repairing the cache is not ref surgery: it writes issues from the
			// storage branch into the working copy and moves nothing shared, so
			// it does not need --fix-branches. Declining it was the gap left by
			// the commit-side restore: the command a user runs to fix drift is
			// the one place the dangerous direction has to be repairable.
			report.Results = append(report.Results, s.repairIncompleteWorkingCopy())
		case FindingLegacyConfig, FindingSchemaAhead:
			// A config file is never rewritten by a repair. Regenerating it from
			// the keys this build knows would drop every key it does not, and in
			// the schema-ahead case it would also downgrade the declared version.
			// See CONFIG_REPAIRS.md for the narrow cases that are safe to fix by
			// hand.
			report.Results = append(report.Results, RepairResult{
				Code:    finding.Code,
				Action:  "not repaired: dingles never rewrites an existing config (see CONFIG_REPAIRS.md)",
				Skipped: true,
			})
		case FindingMissingStorageBranch:
			if !opts.Branches {
				report.Results = append(report.Results, RepairResult{
					Code:    finding.Code,
					Action:  "moving the storage branch needs --fix-branches",
					Skipped: true,
				})
				continue
			}
			report.Results = append(report.Results, s.repairMissingBranch())
		case FindingDanglingDependency, FindingUnknownParent:
			// Only added once, even though each dangling edge is its own
			// finding: one pass clears every unresolvable reference.
			if !referencesRepaired {
				referencesRepaired = true
				report.Results = append(report.Results, s.repairUnresolvableReferences())
			}
		case FindingStorageBranchHasCode:
			if !opts.Branches {
				report.Results = append(report.Results, RepairResult{
					Code:    finding.Code,
					Action:  "trimming the storage branch needs --fix-branches",
					Skipped: true,
				})
				continue
			}
			report.Results = append(report.Results, s.repairBranchWithCode())
		}
	}
	if !report.Empty() {
		s.recordAudit("repair", report.String())
	}
	return report, nil
}

// repairPendingChanges stores the working copy on the storage branch, so a
// ticket that only exists in the gitignored cache becomes durable. This is the
// one drift a user can lose data to by running `git clean -xdf` afterwards, and
// it used to be the one drift `doctor --fix` declined.
func (s *BranchStore) repairPendingChanges() RepairResult {
	result := RepairResult{Code: FindingPendingChanges}

	// An earlier repair in this pass may already have made the working copy
	// match the branch (restoring files a cache lost). Say that instead of
	// claiming a commit that had nothing to record.
	pending, err := s.HasPendingChanges()
	if err != nil {
		result.Err = err
		return result
	}
	if !pending {
		result.Action = fmt.Sprintf("the working copy already matches the %q branch", s.issuesBranch)
		return result
	}

	if err := s.Commit("dingles: store pending issue changes"); err != nil {
		result.Err = err
		return result
	}
	result.Action = fmt.Sprintf("committed the working copy to the %q branch", s.issuesBranch)
	return result
}

// repairIncompleteWorkingCopy puts back the issue files the storage branch holds
// and the working copy lost, and nothing else.
//
// A file the working copy still has is left exactly as it is, even with local
// edits, and a file this working copy removed on purpose (delete, compact) stays
// removed: the removal ledger is the only evidence of intent, so absence from
// disk alone restores rather than deletes. Rebuilding replaces the advice that
// sent the user to `dingles merge` with a command they already run.
func (s *BranchStore) repairIncompleteWorkingCopy() RepairResult {
	result := RepairResult{Code: FindingIncompleteWorkingCopy}

	restored, err := s.restoreMissingFromBranch()
	if err != nil {
		result.Err = err
		return result
	}
	if len(restored) == 0 {
		result.Action = fmt.Sprintf("the working copy already matches the %q branch", s.issuesBranch)
		return result
	}
	result.Action = fmt.Sprintf("restored %s from the %q branch",
		pluralCount(len(restored), "issue file"), s.issuesBranch)
	return result
}

// repairTrackedCache stops git tracking the issue working copy. The files stay
// on disk: they are the cache the store reads.
func (s *BranchStore) repairTrackedCache() RepairResult {
	result := RepairResult{Code: FindingTrackedIssueCache}

	cachePaths := s.cachePaths()
	tracked, err := s.git.TrackedPaths(cachePaths...)
	if err != nil {
		result.Err = err
		return result
	}
	roots := trackedRoots(cachePaths, tracked)
	if len(roots) == 0 {
		result.Action = "the issue working copy is not tracked"
		return result
	}
	if err := s.git.UntrackPaths(roots...); err != nil {
		result.Err = err
		return result
	}
	result.Action = fmt.Sprintf("untracked %s (the files stay on disk)", strings.Join(roots, ", "))
	return result
}

// repairIgnoreEntries appends the cache entries to .gitignore.
func (s *BranchStore) repairIgnoreEntries() RepairResult {
	result := RepairResult{Code: FindingMissingIgnoreEntries}

	cachePaths := s.cachePaths()
	if len(cachePaths) == 0 {
		result.Action = "cannot locate the issue working copy"
		return result
	}
	changed, err := git.EnsureIgnoreEntries(filepath.Join(s.git.RepoPath(), ".gitignore"), cachePaths...)
	if err != nil {
		result.Err = err
		return result
	}
	if !changed {
		result.Action = "the ignore entries are already present"
		return result
	}
	result.Action = fmt.Sprintf("added %s to .gitignore", strings.Join(cachePaths, " and "))
	return result
}

// repairStrayEventLog removes the leftover current-mode event log, untracking it
// first if git committed it.
func (s *BranchStore) repairStrayEventLog() RepairResult {
	result := RepairResult{Code: FindingStrayEventLog}

	// Never remove an event log that still holds tickets the branch store does
	// not have: the move repair runs first, and a stuck or conflicting ticket
	// must keep the file rather than lose the only copy.
	if data, readErr := os.ReadFile(s.eventsPath()); readErr == nil {
		if src, problems, convErr := collectedIssues(map[string][]byte{"events.jsonl": data}); convErr == nil {
			if existing, listErr := s.listIssuesNoRefresh(); listErr == nil {
				missing, conflicts := strandedTickets(src, existing)
				if len(missing) > 0 || len(conflicts) > 0 || len(problems) > 0 {
					result.Skipped = true
					if n := len(missing) + len(conflicts); n > 0 {
						result.Action = fmt.Sprintf("left .dingles/events.jsonl in place: it still holds %s that did not move into the branch store", pluralCount(n, "ticket"))
					} else {
						result.Action = "left .dingles/events.jsonl in place: it could not be read cleanly"
					}
					return result
				}
			}
		}
	}

	eventsPath := s.eventsPath()
	if rel := s.relToRepo(eventsPath); rel != "" {
		tracked, err := s.git.TrackedPaths(rel)
		if err != nil {
			result.Err = err
			return result
		}
		if len(tracked) > 0 {
			if err := s.git.UntrackPaths(rel); err != nil {
				result.Err = err
				return result
			}
			result.Action = "untracked .dingles/events.jsonl and removed it"
		} else {
			result.Action = "removed .dingles/events.jsonl"
		}
	}
	if err := os.Remove(eventsPath); err != nil && !os.IsNotExist(err) {
		result.Err = err
		return result
	}
	if result.Action == "" {
		result.Action = "removed .dingles/events.jsonl"
	}
	return result
}

// repairMissingBranch creates the storage branch from the working copy, so the
// issues stop living only in a local cache.
func (s *BranchStore) repairMissingBranch() RepairResult {
	result := RepairResult{Code: FindingMissingStorageBranch}

	cfg, err := s.Config()
	if err != nil {
		result.Err = err
		return result
	}
	if err := s.Commit("dingles: create the issue storage branch"); err != nil {
		result.Err = err
		return result
	}
	if _, err := s.git.ResolveCommit("refs/heads/" + cfg.IssuesBranch); err != nil {
		result.Err = fmt.Errorf("the %q branch was not created: %w", cfg.IssuesBranch, err)
		return result
	}
	result.Action = fmt.Sprintf("created the %q branch from the working copy", cfg.IssuesBranch)
	return result
}

// repairBranchWithCode trims a storage branch that an older version pointed at a
// code commit. The old tip is preserved as a backup ref, and the new commit
// keeps the old one as its parent, so history is not rewritten.
func (s *BranchStore) repairBranchWithCode() RepairResult {
	result := RepairResult{Code: FindingStorageBranchHasCode}

	cfg, err := s.Config()
	if err != nil {
		result.Err = err
		return result
	}
	ref := "refs/heads/" + cfg.IssuesBranch
	tip, err := s.git.ResolveCommit(ref)
	if err != nil {
		result.Err = err
		return result
	}
	backupRef, err := s.git.BackupRef(cfg.IssuesBranch, tip)
	if err != nil {
		result.Err = err
		return result
	}
	if err := s.Commit("dingles: keep the issue storage branch issues-only"); err != nil {
		result.Err = err
		return result
	}
	result.Action = fmt.Sprintf("trimmed %q to issue files only (previous tip saved as %s)", cfg.IssuesBranch, backupRef)
	return result
}

// Repair has nothing to do in current mode: the config is reported by Health but
// never rewritten, and nothing else in this mode is an invariant this store can
// violate.
func (s *JSONLStore) Repair(opts RepairOptions) (RepairReport, error) {
	report := RepairReport{}
	health, err := s.Health()
	if err != nil {
		return report, err
	}
	referencesRepaired := false
	otherTicketsMoved := false
	for _, finding := range health.Findings {
		if finding.Code == FindingOtherModeTickets {
			if !otherTicketsMoved {
				otherTicketsMoved = true
				report.Results = append(report.Results, s.repairOtherModeTickets())
			}
			continue
		}
		switch finding.Code {
		case FindingLegacyConfig, FindingSchemaAhead:
			report.Results = append(report.Results, RepairResult{
				Code:    finding.Code,
				Action:  "not repaired: dingles never rewrites an existing config (see CONFIG_REPAIRS.md)",
				Skipped: true,
			})
		case FindingDanglingDependency, FindingUnknownParent:
			if !referencesRepaired {
				referencesRepaired = true
				report.Results = append(report.Results, s.repairUnresolvableReferences())
			}
		}
	}
	return report, nil
}

// repairUnresolvableReferences clears dependency edges and parent pointers that
// name issues which do not exist. Every change is an ordinary update event, so
// the removal is part of the log rather than a silent rewrite.
func (s *JSONLStore) repairUnresolvableReferences() RepairResult {
	if intended, skip := danglingRefsIntended(s.config); skip {
		return intended
	}

	result := RepairResult{Code: FindingDanglingDependency}
	issues, err := s.ListIssues()
	if err != nil {
		result.Err = err
		return result
	}
	cleared, err := clearUnresolvableReferences(issues, func(issue *types.Issue) error {
		return s.appendEvent("update", issue, nil)
	})
	result.Action = summarizeClear(cleared)
	result.Err = err
	return result
}
