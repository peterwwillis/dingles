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

	for _, finding := range health.Findings {
		switch finding.Code {
		case FindingTrackedIssueCache:
			report.Results = append(report.Results, s.repairTrackedCache())
		case FindingMissingIgnoreEntries:
			report.Results = append(report.Results, s.repairIgnoreEntries())
		case FindingStrayEventLog:
			report.Results = append(report.Results, s.repairStrayEventLog())
		case FindingLegacyConfig:
			report.Results = append(report.Results, s.repairConfig())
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
	return report, nil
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

// repairConfig rewrites an old config file in the documented current format.
func (s *BranchStore) repairConfig() RepairResult {
	result := RepairResult{Code: FindingLegacyConfig}

	cfg, err := s.Config()
	if err != nil {
		result.Err = err
		return result
	}
	cfg.SchemaVersion = types.CurrentSchemaVersion
	if err := s.saveConfig(); err != nil {
		result.Err = err
		return result
	}
	result.Action = fmt.Sprintf("rewrote .dingles/config.json with schema_version %d", types.CurrentSchemaVersion)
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

// Repair rewrites an old config file in current storage mode. Nothing else in
// current mode is an invariant this store can violate.
func (s *JSONLStore) Repair(opts RepairOptions) (RepairReport, error) {
	report := RepairReport{}
	health, err := s.Health()
	if err != nil {
		return report, err
	}
	for _, finding := range health.Findings {
		if finding.Code != FindingLegacyConfig {
			continue
		}
		result := RepairResult{Code: finding.Code}
		cfg, err := s.Config()
		if err != nil {
			result.Err = err
			report.Results = append(report.Results, result)
			continue
		}
		cfg.SchemaVersion = types.CurrentSchemaVersion
		if err := s.saveConfig(); err != nil {
			result.Err = err
			report.Results = append(report.Results, result)
			continue
		}
		result.Action = fmt.Sprintf("rewrote .dingles/config.json with schema_version %d", types.CurrentSchemaVersion)
		report.Results = append(report.Results, result)
	}
	return report, nil
}
