package store

import (
	"errors"
	"strings"
	"testing"

	"peterw.io/dingles/internal/types"
)

// removalFixture builds an issue set: a blocker that a dependent depends on, and
// a parent with a child.
func removalFixture() (issues []*types.Issue, byID map[string]*types.Issue) {
	blocker := mergeIssue("ding-00000001", "Blocker", 1)
	dependent := mergeIssue("ding-00000002", "Dependent", 1)
	dependent.DependsOn = []string{blocker.ID}
	parent := mergeIssue("ding-00000003", "Parent", 1)
	child := mergeIssue("ding-00000004", "Child", 1)
	child.Parent = parent.ID
	sibling := mergeIssue("ding-00000005", "Unrelated", 1)

	issues = []*types.Issue{blocker, dependent, parent, child, sibling}
	byID = make(map[string]*types.Issue, len(issues))
	for _, issue := range issues {
		byID[issue.ID] = issue
	}
	return issues, byID
}

func TestPlanRemovalFindsDependentsAndChildren(t *testing.T) {
	issues, byID := removalFixture()

	plan := planRemoval(issues, map[string]bool{
		byID["ding-00000001"].ID: true,
		byID["ding-00000003"].ID: true,
	})

	if got := strings.Join(plan.Dependents["ding-00000002"], ","); got != "ding-00000001" {
		t.Errorf("dependents of the blocker = %q, want the dependent", got)
	}
	if got := strings.Join(plan.Children["ding-00000004"], ","); got != "ding-00000003" {
		t.Errorf("children of the parent = %q, want the child", got)
	}
	if _, ok := plan.Dependents["ding-00000005"]; ok {
		t.Errorf("an unrelated ticket was counted as affected")
	}
	if len(plan.Affected) != 2 {
		t.Errorf("affected = %d tickets, want 2", len(plan.Affected))
	}
}

func TestPlanCheckDemandsIntent(t *testing.T) {
	issues, byID := removalFixture()
	plan := planRemoval(issues, map[string]bool{byID["ding-00000001"].ID: true})

	err := plan.Check(ReferenceOptions{})
	if !errors.Is(err, ErrReferencedByDependents) {
		t.Fatalf("error = %v, want ErrReferencedByDependents", err)
	}
	for _, want := range []string{"--update-deps", "--allow-dangling-refs", "ding-00000002 (depends on ding-00000001)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}

	if err := plan.Check(ReferenceOptions{UpdateDeps: true}); err != nil {
		t.Errorf("--update-deps was refused: %v", err)
	}
	if err := plan.Check(ReferenceOptions{AllowDanglingRefs: true}); err != nil {
		t.Errorf("--allow-dangling-refs was refused: %v", err)
	}
}

func TestPlanCheckRefusesChildrenWithoutAllowOrphans(t *testing.T) {
	issues, byID := removalFixture()
	plan := planRemoval(issues, map[string]bool{byID["ding-00000003"].ID: true})

	err := plan.Check(ReferenceOptions{UpdateDeps: true})
	if !errors.Is(err, ErrParentWithChildren) {
		t.Fatalf("error = %v, want ErrParentWithChildren", err)
	}
	if !strings.Contains(err.Error(), "--allow-orphans") {
		t.Errorf("error %q does not name --allow-orphans", err)
	}
	if !strings.Contains(err.Error(), "ding-00000004 (has parent ding-00000003)") {
		t.Errorf("error %q does not name the child", err)
	}

	if err := plan.Check(ReferenceOptions{UpdateDeps: true, AllowOrphans: true}); err != nil {
		t.Errorf("--update-deps --allow-orphans was refused: %v", err)
	}
}

func TestDropRemovedReferences(t *testing.T) {
	issue := mergeIssue("ding-00000002", "Dependent", 3)
	issue.DependsOn = []string{"ding-00000001", "ding-00000009"}
	issue.Parent = "ding-00000003"

	changed := dropRemovedReferences(issue, map[string]bool{"ding-00000001": true, "ding-00000003": true})
	if !changed {
		t.Fatal("nothing changed, want the dependency and the parent dropped")
	}
	if got := strings.Join(issue.DependsOn, ","); got != "ding-00000009" {
		t.Errorf("depends_on = %q, want only the surviving edge", got)
	}
	if issue.Parent != "" {
		t.Errorf("parent = %q, want it cleared", issue.Parent)
	}
	if issue.Version != 4 {
		t.Errorf("version = %d, want 4: a rewrite is an edit", issue.Version)
	}
	if issue.Hash != issue.CalculateHash() {
		t.Errorf("hash was not recomputed for the rewritten content")
	}

	untouched := mergeIssue("ding-00000005", "Unrelated", 1)
	before := untouched.Hash
	if dropRemovedReferences(untouched, map[string]bool{"ding-00000001": true}) {
		t.Error("an unrelated ticket was rewritten")
	}
	if untouched.Hash != before {
		t.Error("an unrelated ticket's hash moved")
	}
}

// TestStoresRefuseReferencedRemoval runs the same expectations against both
// storage modes: the rule is the store's, not the layout's.
func TestStoresRefuseReferencedRemoval(t *testing.T) {
	for _, mode := range []types.Mode{types.ModeCurrent, types.ModeBranch} {
		t.Run(string(mode), func(t *testing.T) {
			s, err := New(t.TempDir(), mode, nil)
			if err != nil {
				t.Fatal(err)
			}

			blocker, _ := s.CreateIssue("Blocker", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
			dependent, _ := s.CreateIssue("Dependent", "", types.TypeTask, types.PriorityP1, "", "", []string{blocker.ID}, nil, false)

			if _, err := s.RemoveIssues([]string{blocker.ID}, ReferenceOptions{}); !errors.Is(err, ErrReferencedByDependents) {
				t.Fatalf("removal without intent: error = %v, want ErrReferencedByDependents", err)
			}
			if _, err := s.GetIssue(blocker.ID); err != nil {
				t.Fatalf("a refused removal removed the ticket anyway: %v", err)
			}

			outcome, err := s.RemoveIssues([]string{blocker.ID}, ReferenceOptions{UpdateDeps: true})
			if err != nil {
				t.Fatalf("removal with --update-deps failed: %v", err)
			}
			if got := strings.Join(outcome.Rewritten, ","); got != dependent.ID {
				t.Errorf("rewritten = %q, want %q", got, dependent.ID)
			}
			if _, err := s.GetIssue(blocker.ID); !errors.Is(err, ErrIssueNotFound) {
				t.Errorf("the blocker still exists: %v", err)
			}

			updated, err := s.GetIssue(dependent.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(updated.DependsOn) != 0 {
				t.Errorf("dependent still depends on the removed ticket: %v", updated.DependsOn)
			}
			if updated.Version != 2 {
				t.Errorf("version = %d, want 2: the rewrite is one edit", updated.Version)
			}
		})
	}
}

func TestStoresKeepDanglingRefsOnRequest(t *testing.T) {
	for _, mode := range []types.Mode{types.ModeCurrent, types.ModeBranch} {
		t.Run(string(mode), func(t *testing.T) {
			s, err := New(t.TempDir(), mode, nil)
			if err != nil {
				t.Fatal(err)
			}

			blocker, _ := s.CreateIssue("Blocker", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
			dependent, _ := s.CreateIssue("Dependent", "", types.TypeTask, types.PriorityP1, "", "", []string{blocker.ID}, nil, false)

			outcome, err := s.RemoveIssues([]string{blocker.ID}, ReferenceOptions{AllowDanglingRefs: true})
			if err != nil {
				t.Fatalf("removal with --allow-dangling-refs failed: %v", err)
			}
			if len(outcome.Dangling) != 1 || !strings.Contains(outcome.Dangling[0], blocker.ID) {
				t.Errorf("dangling = %v, want the broken edge named", outcome.Dangling)
			}

			updated, err := s.GetIssue(dependent.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(updated.DependsOn) != 1 || updated.DependsOn[0] != blocker.ID {
				t.Errorf("depends_on = %v, want the reference kept broken", updated.DependsOn)
			}
		})
	}
}

// TestStoresCompactRefusesReferencedClosedTickets is decision 23: compact is not
// a way to launder a reference delete refused.
func TestStoresCompactRefusesReferencedClosedTickets(t *testing.T) {
	for _, mode := range []types.Mode{types.ModeCurrent, types.ModeBranch} {
		t.Run(string(mode), func(t *testing.T) {
			s, err := New(t.TempDir(), mode, nil)
			if err != nil {
				t.Fatal(err)
			}

			closed, _ := s.CreateIssue("Closed", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
			open, _ := s.CreateIssue("Open", "", types.TypeTask, types.PriorityP1, "", "", []string{closed.ID}, nil, false)
			closeNow(t, s, closed.ID, "done")

			if _, err := s.CompactIssues(RemovalOptions{}); !errors.Is(err, ErrReferencedByDependents) {
				t.Fatalf("compact without intent: error = %v, want ErrReferencedByDependents", err)
			}
			if _, err := s.GetIssue(closed.ID); err != nil {
				t.Fatalf("a refused compact removed the ticket anyway: %v", err)
			}

			dry, err := s.CompactIssues(RemovalOptions{ReferenceOptions: ReferenceOptions{UpdateDeps: true}, DryRun: true})
			if err != nil {
				t.Fatalf("dry compact failed: %v", err)
			}
			if got := strings.Join(dry.Removed, ","); got != closed.ID {
				t.Errorf("dry run would remove %q, want %q", got, closed.ID)
			}
			if got := strings.Join(dry.Rewritten, ","); got != open.ID {
				t.Errorf("dry run would rewrite %q, want %q", got, open.ID)
			}
			if _, err := s.GetIssue(closed.ID); err != nil {
				t.Fatalf("the dry run compacted anyway: %v", err)
			}

			outcome, err := s.CompactIssues(RemovalOptions{ReferenceOptions: ReferenceOptions{UpdateDeps: true}})
			if err != nil {
				t.Fatalf("compact with --update-deps failed: %v", err)
			}
			if len(outcome.Removed) != 1 {
				t.Errorf("removed = %v, want the closed ticket", outcome.Removed)
			}
			if _, err := s.GetIssue(closed.ID); !errors.Is(err, ErrIssueNotFound) {
				t.Errorf("the closed ticket survived the compact: %v", err)
			}

			survivor, err := s.GetIssue(open.ID)
			if err != nil {
				t.Fatalf("the referencing ticket disappeared: %v", err)
			}
			if len(survivor.DependsOn) != 0 {
				t.Errorf("depends_on = %v, want the reference dropped", survivor.DependsOn)
			}
		})
	}
}
