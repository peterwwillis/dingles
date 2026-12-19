package store

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"peterw.io/dingles/internal/types"
)

// ErrReferencedByDependents reports a removal that would leave a dependency
// pointing at a ticket that no longer exists (decision 22).
var ErrReferencedByDependents = fmt.Errorf("tickets still depend on this one")

// ErrParentWithChildren reports a removal that would leave children without the
// parent they name (decision 22).
var ErrParentWithChildren = fmt.Errorf("this ticket still has children")

// ReferenceOptions is the intent a caller declares about the tickets pointing
// at the ones it is about to remove (decisions 22 and 23).
//
// None of it belongs with --force: force answers "may I touch somebody else's
// ticket", these answer "what happens to the references into this one", and
// keeping them apart is the whole point — a removal cannot break a reference by
// accident.
type ReferenceOptions struct {
	// UpdateDeps rewrites the survivors so no reference into the removed
	// tickets is left behind: dependency edges are dropped and a parent
	// pointer at one is cleared.
	UpdateDeps bool
	// AllowDanglingRefs removes anyway, leaving the references broken. It is
	// the escape hatch for a reference this clone cannot reason about, and the
	// outcome reports every reference it left behind.
	AllowDanglingRefs bool
	// AllowOrphans removes a parent whose children then have no parent.
	AllowOrphans bool
}

// RemovalOptions is ReferenceOptions plus whether to only report.
type RemovalOptions struct {
	ReferenceOptions
	// DryRun reports what would be removed and rewritten without writing.
	DryRun bool
}

// RemovalOutcome is what a removal did, or would do in a dry run.
type RemovalOutcome struct {
	// Removed names the tickets that are gone (or would be).
	Removed []string
	// Rewritten names the surviving tickets whose references were dropped.
	Rewritten []string
	// Dangling describes each reference deliberately left pointing at a
	// removed ticket, e.g. "ding-a depends on ding-b".
	Dangling []string
}

// RemovalPlan is what removing a set of tickets would break.
type RemovalPlan struct {
	remove map[string]bool
	// Affected are the surviving tickets holding a reference into the removed
	// set, sorted by ID.
	Affected []*types.Issue
	// Dependents maps a surviving ticket to the removed tickets it depends on.
	Dependents map[string][]string
	// Children maps a surviving ticket to the removed parent it names.
	Children map[string][]string
}

// planRemoval collects the references into the tickets about to be removed.
func planRemoval(issues []*types.Issue, remove map[string]bool) RemovalPlan {
	plan := RemovalPlan{
		remove:     remove,
		Dependents: make(map[string][]string),
		Children:   make(map[string][]string),
	}

	for _, issue := range issues {
		if remove[issue.ID] {
			continue
		}
		for _, dep := range issue.DependsOn {
			if remove[dep] {
				plan.Dependents[issue.ID] = append(plan.Dependents[issue.ID], dep)
			}
		}
		if issue.Parent != "" && remove[issue.Parent] {
			plan.Children[issue.ID] = append(plan.Children[issue.ID], issue.Parent)
		}
		if len(plan.Dependents[issue.ID]) > 0 || len(plan.Children[issue.ID]) > 0 {
			plan.Affected = append(plan.Affected, issue)
		}
	}

	sort.Slice(plan.Affected, func(i, j int) bool {
		return plan.Affected[i].ID < plan.Affected[j].ID
	})
	return plan
}

// Check enforces decisions 22 and 23: a removal that would break a reference
// must say what happens to it first. --force is deliberately absent from the
// advice — it does not reach this question.
func (p RemovalPlan) Check(opts ReferenceOptions) error {
	if len(p.Dependents) > 0 && !opts.UpdateDeps && !opts.AllowDanglingRefs {
		return fmt.Errorf("%w: %s\n  --update-deps drops those references\n  --allow-dangling-refs removes it anyway, leaving them broken\n  --force does not override this",
			ErrReferencedByDependents, p.describe(p.Dependents, "depends on"))
	}
	if len(p.Children) > 0 && !opts.AllowOrphans {
		return fmt.Errorf("%w: %s\n  --allow-orphans removes the parent and leaves them without one\n  --update-deps also clears their parent, so no reference is left behind\n  --force does not override this",
			ErrParentWithChildren, p.describe(p.Children, "has parent"))
	}
	return nil
}

// describe renders "ding-a (depends on ding-b), ding-c (...)" for the events in
// one of the plan's maps.
func (p RemovalPlan) describe(refs map[string][]string, relation string) string {
	ids := make([]string, 0, len(refs))
	for id := range refs {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, fmt.Sprintf("%s (%s %s)", id, relation, strings.Join(refs[id], ", ")))
	}
	return strings.Join(parts, ", ")
}

// apply carries out the rewrites the caller asked for and records what the
// removal does to every reference. A dry run reports the same outcome without
// writing anything.
func (p RemovalPlan) apply(opts ReferenceOptions, dryRun bool, rewrite func(*types.Issue) error) (RemovalOutcome, error) {
	var outcome RemovalOutcome

	for _, issue := range p.Affected {
		if opts.UpdateDeps {
			// A dry run must not change the caller's issues: the store's view may
			// be shared with the next read, and a dry run changes nothing.
			target := issue
			if dryRun {
				target = issue.Clone()
			}
			if !dropRemovedReferences(target, p.remove) {
				continue
			}
			if !dryRun {
				if err := rewrite(target); err != nil {
					return outcome, err
				}
			}
			outcome.Rewritten = append(outcome.Rewritten, target.ID)
			continue
		}

		// The references are kept broken on purpose, so the run names every one
		// it leaves behind: "allow" is not the same as "ignore".
		for _, dep := range p.Dependents[issue.ID] {
			outcome.Dangling = append(outcome.Dangling, fmt.Sprintf("%s depends on %s", issue.ID, dep))
		}
		for _, parent := range p.Children[issue.ID] {
			outcome.Dangling = append(outcome.Dangling, fmt.Sprintf("%s has parent %s", issue.ID, parent))
		}
	}

	return outcome, nil
}

// dropRemovedReferences rewrites an issue so it points at nothing that is going
// away: the dependency edges into the removed set are dropped and a parent
// pointer at one of its tickets is cleared. The version and hash move with the
// content, like every other write.
func dropRemovedReferences(issue *types.Issue, remove map[string]bool) bool {
	changed := false

	kept := make([]string, 0, len(issue.DependsOn))
	for _, dep := range issue.DependsOn {
		if remove[dep] {
			changed = true
			continue
		}
		kept = append(kept, dep)
	}
	if changed {
		if len(kept) == 0 {
			kept = nil
		}
		issue.DependsOn = kept
	}

	if remove[issue.Parent] {
		issue.Parent = ""
		changed = true
	}

	if !changed {
		return false
	}

	issue.UpdatedAt = time.Now().UTC()
	issue.Version++
	issue.Hash = issue.CalculateHash()
	return true
}

// removalTarget is how the shared removal logic reaches a store's own write
// path: rewriting a survivor, and dropping a removed ticket.
type removalTarget interface {
	rewriteIssue(issue *types.Issue) error
	dropIssue(id string) error
}

// removeIssues is decision 22 for both stores: check what points at the tickets
// first, apply the rewrites the caller asked for, then remove them.
func removeIssues(target removalTarget, issues []*types.Issue, ids []string, opts RemovalOptions) (RemovalOutcome, error) {
	known := make(map[string]bool, len(issues))
	for _, issue := range issues {
		known[issue.ID] = true
	}

	remove := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !known[id] {
			return RemovalOutcome{}, ErrIssueNotFound
		}
		remove[id] = true
	}

	plan := planRemoval(issues, remove)
	if err := plan.Check(opts.ReferenceOptions); err != nil {
		return RemovalOutcome{}, err
	}

	outcome, err := plan.apply(opts.ReferenceOptions, opts.DryRun, target.rewriteIssue)
	if err != nil {
		return outcome, err
	}

	outcome.Removed = sortedIDs(remove)
	if opts.DryRun {
		return outcome, nil
	}

	for _, id := range outcome.Removed {
		if err := target.dropIssue(id); err != nil {
			return outcome, err
		}
	}
	return outcome, nil
}

// sortedIDs returns the map's keys in a stable order, so a report reads the same
// way every run.
func sortedIDs(set map[string]bool) []string {
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
