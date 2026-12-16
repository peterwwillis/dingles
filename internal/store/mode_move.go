package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"peterw.io/dingles/internal/types"
)

// otherLayoutIssues reads the tickets held in the storage layout the configured
// store does not use. Branch mode's other layout is the current-mode event log
// (.dingles/events.jsonl); current mode's is the branch-mode issue working copy
// (.dingles/issues/). It is what `doctor --fix` moves across modes (decision
// 32: switching storage modes leaves tickets stranded in the other layout).
func (s *BranchStore) otherLayoutIssues() ([]*types.Issue, []string, error) {
	eventsPath := filepath.Join(s.basePath, "events.jsonl")
	data, err := os.ReadFile(eventsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("failed to read %s: %w", eventsPath, err)
	}
	return collectedIssues(map[string][]byte{"events.jsonl": data})
}

// otherLayoutIssues reads the branch-mode issue files from the working copy.
func (s *JSONLStore) otherLayoutIssues() ([]*types.Issue, []string, error) {
	files, err := mergeFilesFromTree(s.basePath)
	if err != nil {
		return nil, nil, err
	}
	onlyIssues := make(map[string][]byte)
	for path, data := range files {
		if strings.HasPrefix(path, "issues/") && strings.HasSuffix(path, ".json") {
			onlyIssues[path] = data
		}
	}
	return collectedIssues(onlyIssues)
}

// collectedIssues interprets one layout's files and returns its tickets sorted
// by ID, plus any integrity problems reading them. A single layout cannot
// dispute itself, so there is no conflict case inside the source here.
func collectedIssues(files map[string][]byte) ([]*types.Issue, []string, error) {
	if len(files) == 0 {
		return nil, nil, nil
	}
	sources, _, problems := collectMergeIssues(files)
	ids := make([]string, 0, len(sources))
	for id := range sources {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	issues := make([]*types.Issue, 0, len(ids))
	for _, id := range ids {
		source := sources[id]
		if source.disputed {
			continue
		}
		issues = append(issues, source.issue)
	}
	return issues, problems, nil
}

// strandedTickets splits the other layout's tickets into the ones this store
// lacks and the ones it holds with different content. Conflicts are reported
// and never overwritten (decision 24's merge rule).
func strandedTickets(source, existing []*types.Issue) (missing []*types.Issue, conflicts []string) {
	have := make(map[string]*types.Issue, len(existing))
	for _, issue := range existing {
		have[issue.ID] = issue
	}
	for _, issue := range source {
		current, ok := have[issue.ID]
		if !ok {
			missing = append(missing, issue)
			continue
		}
		if current.CalculateHash() != issue.CalculateHash() {
			conflicts = append(conflicts, issue.ID)
		}
	}
	sort.Strings(conflicts)
	return missing, conflicts
}

// otherModeFinding builds the finding that tells the user tickets are waiting
// in the other storage layout, or nil when there are none.
func otherModeFinding(layout string, missing []*types.Issue, conflicts, problems []string) *Finding {
	if len(missing) == 0 && len(conflicts) == 0 && len(problems) == 0 {
		return nil
	}
	var parts []string
	if len(missing) > 0 {
		parts = append(parts, fmt.Sprintf("%s missing from this store", pluralCount(len(missing), "ticket")))
	}
	if len(conflicts) > 0 {
		parts = append(parts, fmt.Sprintf("conflicting: %s", strings.Join(conflicts, ", ")))
	}
	if len(problems) > 0 {
		parts = append(parts, strings.Join(problems, "; "))
	}
	return &Finding{
		Code:     FindingOtherModeTickets,
		Severity: SeverityWarning,
		Message: fmt.Sprintf("the other storage layout (%s) still holds tickets this store does not have: %s",
			layout, strings.Join(parts, "; ")),
		Repair: "dingles doctor --fix moves them into this store",
	}
}

func describeMove(moveTarget string, missing int, conflicts []string) string {
	var parts []string
	if missing > 0 {
		parts = append(parts, fmt.Sprintf("moved %s from the other storage layout into %s", pluralCount(missing, "ticket"), moveTarget))
	} else {
		parts = append(parts, "nothing to move")
	}
	if len(conflicts) > 0 {
		parts = append(parts, fmt.Sprintf("left conflicting ticket(s) alone: %s", strings.Join(conflicts, ", ")))
	}
	return strings.Join(parts, "; ")
}

func conflictsError(conflicts []string) error {
	return fmt.Errorf("%s hold different content in the other storage layout; nothing was overwritten",
		pluralCount(len(conflicts), "ticket"))
}

// otherModeFindings reports tickets stranded in the storage layout the
// configured mode does not use (decision 32).
func (s *BranchStore) otherModeFindings(existing []*types.Issue) []Finding {
	source, problems, err := s.otherLayoutIssues()
	if err != nil {
		return []Finding{*otherModeFinding(".dingles/events.jsonl", nil, nil, []string{err.Error()})}
	}
	missing, conflicts := strandedTickets(source, existing)
	if f := otherModeFinding(".dingles/events.jsonl", missing, conflicts, problems); f != nil {
		return []Finding{*f}
	}
	return nil
}

func (s *JSONLStore) otherModeFindings(existing []*types.Issue) []Finding {
	source, problems, err := s.otherLayoutIssues()
	if err != nil {
		return []Finding{*otherModeFinding(".dingles/issues/", nil, nil, []string{err.Error()})}
	}
	missing, conflicts := strandedTickets(source, existing)
	if f := otherModeFinding(".dingles/issues/", missing, conflicts, problems); f != nil {
		return []Finding{*f}
	}
	return nil
}

// repairOtherModeTickets moves tickets from the current-mode event log into
// the branch store. Tickets this store already holds with identical content are
// skipped; conflicting ones are left alone and flagged, and the old event log is
// never removed while anything remains unmoved (see repairStrayEventLog).
func (s *BranchStore) repairOtherModeTickets() RepairResult {
	result := RepairResult{Code: FindingOtherModeTickets}

	source, problems, err := s.otherLayoutIssues()
	if err != nil {
		result.Err = err
		return result
	}
	if len(problems) > 0 {
		result.Err = fmt.Errorf("could not read tickets from the other storage layout: %s", strings.Join(problems, "; "))
		return result
	}

	existing, err := s.listIssuesNoRefresh()
	if err != nil {
		result.Err = err
		return result
	}
	missing, conflicts := strandedTickets(source, existing)
	for _, issue := range missing {
		if err := s.importIssue(issue); err != nil {
			result.Err = err
			return result
		}
	}
	if len(missing) > 0 {
		if err := s.Commit("dingles: move tickets from the other storage layout"); err != nil {
			result.Err = err
			return result
		}
	}
	result.Action = describeMove("the branch store", len(missing), conflicts)
	if len(conflicts) > 0 {
		result.Err = conflictsError(conflicts)
	}
	return result
}

// repairOtherModeTickets moves tickets from the branch-mode issue working copy
// into the current-mode event log. The branch layout is left in place (it may be
// shared history on the issues branch); only the content is copied across, as
// `merge` does. Conflicts are reported and never overwritten.
func (s *JSONLStore) repairOtherModeTickets() RepairResult {
	result := RepairResult{Code: FindingOtherModeTickets}

	source, problems, err := s.otherLayoutIssues()
	if err != nil {
		result.Err = err
		return result
	}
	if len(problems) > 0 {
		result.Err = fmt.Errorf("could not read tickets from the other storage layout: %s", strings.Join(problems, "; "))
		return result
	}

	existing, err := s.ListIssues()
	if err != nil {
		result.Err = err
		return result
	}
	missing, conflicts := strandedTickets(source, existing)
	for _, issue := range missing {
		if err := s.importIssue(issue); err != nil {
			result.Err = err
			return result
		}
	}
	result.Action = describeMove("the current-mode event log", len(missing), conflicts)
	if len(conflicts) > 0 {
		result.Err = conflictsError(conflicts)
	}
	return result
}
