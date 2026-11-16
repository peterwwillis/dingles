package store

import (
	"errors"
	"strings"
	"testing"

	"peterw.io/dingles/internal/types"
)

// eachRefStore runs fn against a fresh store in every storage mode: validating
// the references a write carries is a rule about tickets (decision 17), so both
// implementations must apply it identically.
func eachRefStore(t *testing.T, fn func(t *testing.T, s Store)) {
	t.Helper()
	for _, mode := range []types.Mode{types.ModeBranch, types.ModeJSONL} {
		mode := mode
		t.Run(string(mode), func(t *testing.T) {
			s, err := New(t.TempDir(), mode, nil)
			if err != nil {
				t.Fatalf("failed to create store: %v", err)
			}
			fn(t, s)
		})
	}
}

func TestCreateIssueValidatesParent(t *testing.T) {
	eachRefStore(t, func(t *testing.T, s Store) {
		_, err := s.CreateIssue("Child", "", types.TypeTask, types.PriorityP2, "", "ding-missing", nil, nil, false)
		if !errors.Is(err, ErrParentTargetNotFound) {
			t.Fatalf("error = %v, want ErrParentTargetNotFound", err)
		}
		if !strings.Contains(err.Error(), "ding-missing") {
			t.Errorf("the error should name the missing ID, got %q", err)
		}
		if !strings.Contains(err.Error(), "--force") || !strings.Contains(err.Error(), "allow_dangling_refs") {
			t.Errorf("the error should point at both escapes, got %q", err)
		}

		// Nothing was written: a refused create leaves no ticket behind.
		issues, err := s.ListIssues()
		if err != nil {
			t.Fatalf("list failed: %v", err)
		}
		if len(issues) != 0 {
			t.Errorf("a refused create wrote %d issue(s)", len(issues))
		}
	})
}

func TestCreateIssueValidatesDependencies(t *testing.T) {
	eachRefStore(t, func(t *testing.T, s Store) {
		_, err := s.CreateIssue("Blocked", "", types.TypeTask, types.PriorityP2, "", "", []string{"ding-missing"}, nil, false)
		if !errors.Is(err, ErrDependencyTargetNotFound) {
			t.Fatalf("error = %v, want ErrDependencyTargetNotFound", err)
		}

		// An existing target is accepted.
		parent, _ := s.CreateIssue("Target", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		if _, err := s.CreateIssue("Blocked", "", types.TypeTask, types.PriorityP2, "", "", []string{parent.ID}, nil, false); err != nil {
			t.Fatalf("a create naming an existing ticket failed: %v", err)
		}
	})
}

func TestCreateIssueForceAndConfigAllowDangling(t *testing.T) {
	eachRefStore(t, func(t *testing.T, s Store) {
		// --force records the reference anyway.
		forced, err := s.CreateIssue("Forced", "", types.TypeTask, types.PriorityP2, "", "ding-missing", []string{"ding-also-missing"}, nil, true)
		if err != nil {
			t.Fatalf("forced create failed: %v", err)
		}
		if forced.Parent != "ding-missing" {
			t.Errorf("parent = %q, want ding-missing", forced.Parent)
		}

		// The config option turns validation off for every later write.
		cfg, err := s.Config()
		if err != nil {
			t.Fatalf("config failed: %v", err)
		}
		cfg.AllowDanglingRefs = true
		if err := s.SetConfig(cfg); err != nil {
			t.Fatalf("set config failed: %v", err)
		}
		if _, err := s.CreateIssue("Config Allows", "", types.TypeTask, types.PriorityP2, "", "ding-missing", nil, nil, false); err != nil {
			t.Fatalf("create with allow_dangling_refs failed: %v", err)
		}
	})
}

// A create cannot name itself: the ID is derived from the title, so there is no
// self-reference to catch until the ticket exists. Update covers that case.

func TestUpdateIssueValidatesChangedParent(t *testing.T) {
	eachRefStore(t, func(t *testing.T, s Store) {
		created, _ := s.CreateIssue("Child", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)

		_, err := s.UpdateIssueWithComment(created.ID, "", "", "", "ding-missing", "", nil, nil, nil, nil, "", "", "", false)
		if !errors.Is(err, ErrParentTargetNotFound) {
			t.Fatalf("error = %v, want ErrParentTargetNotFound", err)
		}

		// The refusal left the ticket untouched.
		unchanged, err := s.GetIssue(created.ID)
		if err != nil {
			t.Fatalf("get failed: %v", err)
		}
		if unchanged.Parent != "" || unchanged.Version != created.Version {
			t.Errorf("refused update changed the ticket: parent=%q version=%d", unchanged.Parent, unchanged.Version)
		}
	})
}

func TestUpdateIssueRefusesSelfParent(t *testing.T) {
	eachRefStore(t, func(t *testing.T, s Store) {
		created, _ := s.CreateIssue("Self Parent", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)

		// --force cannot make a ticket its own parent mean anything.
		_, err := s.UpdateIssueWithComment(created.ID, "", "", "", created.ID, "", nil, nil, nil, nil, "", "", "", true)
		if !errors.Is(err, ErrSelfParent) {
			t.Fatalf("error = %v, want ErrSelfParent", err)
		}
	})
}

func TestUpdateIssueValidatesAddedDependency(t *testing.T) {
	eachRefStore(t, func(t *testing.T, s Store) {
		created, _ := s.CreateIssue("Blocked", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)

		_, err := s.UpdateIssueWithComment(created.ID, "", "", "", "", "", nil, []string{"ding-missing"}, nil, nil, "", "", "", false)
		if !errors.Is(err, ErrDependencyTargetNotFound) {
			t.Fatalf("error = %v, want ErrDependencyTargetNotFound", err)
		}
	})
}

// TestUpdateIssueDoesNotRevalidateUnchangedReferences covers decision 18's
// split: data that is already dangling is a read-time warning, so recording a
// note on the ticket that carries it must still work.
func TestUpdateIssueDoesNotRevalidateUnchangedReferences(t *testing.T) {
	eachRefStore(t, func(t *testing.T, s Store) {
		dangling, err := s.CreateIssue("Inherited breakage", "", types.TypeTask, types.PriorityP2, "", "ding-missing", []string{"ding-also-missing"}, nil, true)
		if err != nil {
			t.Fatalf("forced create failed: %v", err)
		}

		// Same references, new title: nothing the caller sets is unresolvable.
		updated, err := s.UpdateIssueWithComment(dangling.ID, "Renamed", "", "", dangling.Parent, "", nil, dangling.DependsOn, nil, nil, "", "note", "alice", false)
		if err != nil {
			t.Fatalf("editing a ticket with inherited dangling refs failed: %v", err)
		}
		if updated.Title != "Renamed" {
			t.Errorf("title = %q, want Renamed", updated.Title)
		}
		if len(updated.Comments) != 1 {
			t.Errorf("the comment did not land: %+v", updated.Comments)
		}
	})
}

// TestRepairLeavesDanglingRefsAloneWhenConfigured covers decision 19's exception.
func TestRepairLeavesDanglingRefsAloneWhenConfigured(t *testing.T) {
	eachRefStore(t, func(t *testing.T, s Store) {
		broken, err := s.CreateIssue("Intended breakage", "", types.TypeTask, types.PriorityP2, "", "ding-missing", nil, nil, true)
		if err != nil {
			t.Fatalf("forced create failed: %v", err)
		}

		cfg, _ := s.Config()
		cfg.AllowDanglingRefs = true
		if err := s.SetConfig(cfg); err != nil {
			t.Fatalf("set config failed: %v", err)
		}

		report, err := s.Repair(RepairOptions{})
		if err != nil {
			t.Fatalf("repair failed: %v", err)
		}
		for _, result := range report.Results {
			if result.Code == FindingDanglingDependency || result.Code == FindingUnknownParent {
				if !result.Skipped {
					t.Errorf("repair acted on dangling references while allow_dangling_refs is on: %+v", result)
				}
				if !strings.Contains(result.Action, "allow_dangling_refs") {
					t.Errorf("the skip should explain the option, got %q", result.Action)
				}
			}
		}

		// The reference is still there.
		reread, _ := s.GetIssue(broken.ID)
		if reread.Parent != "ding-missing" {
			t.Errorf("parent = %q, want the intended dangling reference kept", reread.Parent)
		}
	})
}
