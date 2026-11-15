package store

import (
	"errors"
	"strings"
	"testing"

	"peterw.io/dingles/internal/types"
)

// EachDependencyStore runs fn against a fresh store in every storage mode. The
// dependency contract (decisions 17 and 21) is a rule about tickets, not about
// where they are stored, so both implementations must agree on it.
func eachDependencyStore(t *testing.T, fn func(t *testing.T, s Store)) {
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

func TestAddDependencyValidatesTarget(t *testing.T) {
	eachDependencyStore(t, func(t *testing.T, s Store) {
		child, err := s.CreateIssue("Child", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		if err != nil {
			t.Fatalf("create failed: %v", err)
		}

		err = s.AddDependency(child.ID, "ding-ffffffff", false)
		if !errors.Is(err, ErrDependencyTargetNotFound) {
			t.Fatalf("adding a dependency on an unknown ticket: got %v, want ErrDependencyTargetNotFound", err)
		}
		if !strings.Contains(err.Error(), "ding-ffffffff") {
			t.Errorf("the error should name the missing ID: %v", err)
		}

		// Nothing may have been recorded by the refused call.
		got, err := s.GetIssue(child.ID)
		if err != nil {
			t.Fatalf("get failed: %v", err)
		}
		if len(got.DependsOn) != 0 {
			t.Errorf("the refused dependency was recorded anyway: %v", got.DependsOn)
		}

		// --force records it, because a cross-remote reference is a real
		// workflow and force is how you say "I mean it".
		if err := s.AddDependency(child.ID, "ding-ffffffff", true); err != nil {
			t.Fatalf("--force should record a dangling dependency: %v", err)
		}
		got, _ = s.GetIssue(child.ID)
		if len(got.DependsOn) != 1 || got.DependsOn[0] != "ding-ffffffff" {
			t.Errorf("forced dependency not recorded: %v", got.DependsOn)
		}
	})
}

func TestAddDependencyRespectsAllowDanglingRefs(t *testing.T) {
	eachDependencyStore(t, func(t *testing.T, s Store) {
		cfg, err := s.Config()
		if err != nil {
			t.Fatalf("config failed: %v", err)
		}
		cfg.AllowDanglingRefs = true
		if err := s.SetConfig(cfg); err != nil {
			t.Fatalf("set config failed: %v", err)
		}

		child, _ := s.CreateIssue("Child", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		if err := s.AddDependency(child.ID, "ding-ffffffff", false); err != nil {
			t.Fatalf("allow_dangling_refs should permit a dangling dependency: %v", err)
		}

		got, _ := s.GetIssue(child.ID)
		if len(got.DependsOn) != 1 {
			t.Errorf("dependency not recorded under allow_dangling_refs: %v", got.DependsOn)
		}
	})
}

func TestAddDependencyRejectsSelfDependency(t *testing.T) {
	eachDependencyStore(t, func(t *testing.T, s Store) {
		issue, _ := s.CreateIssue("Self", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		err := s.AddDependency(issue.ID, issue.ID, false)
		if !errors.Is(err, ErrSelfDependency) {
			t.Fatalf("self-dependency: got %v, want ErrSelfDependency", err)
		}
		if !strings.Contains(err.Error(), issue.ID) {
			t.Errorf("the error should name the ticket: %v", err)
		}

		// --force is for the existence check, not for nonsense.
		if err := s.AddDependency(issue.ID, issue.ID, true); !errors.Is(err, ErrSelfDependency) {
			t.Errorf("--force must not allow a self-dependency: got %v", err)
		}
	})
}

func TestRemoveDependencyIsIdempotent(t *testing.T) {
	eachDependencyStore(t, func(t *testing.T, s Store) {
		parent, _ := s.CreateIssue("Parent", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		child, _ := s.CreateIssue("Child", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		// Removing a dependency that was never there is a no-op, not an
		// error and not an edit: the version must not move.
		if err := s.RemoveDependency(child.ID, parent.ID, false); err != nil {
			t.Fatalf("removing an absent dependency should not error: %v", err)
		}
		got, _ := s.GetIssue(child.ID)
		version := got.Version

		if err := s.AddDependency(child.ID, parent.ID, false); err != nil {
			t.Fatalf("add failed: %v", err)
		}
		if err := s.RemoveDependency(child.ID, parent.ID, false); err != nil {
			t.Fatalf("remove failed: %v", err)
		}
		got, _ = s.GetIssue(child.ID)
		if len(got.DependsOn) != 0 {
			t.Errorf("dependency not removed: %v", got.DependsOn)
		}
		afterFirst := got.Version

		// Removing it again must change nothing at all.
		if err := s.RemoveDependency(child.ID, parent.ID, false); err != nil {
			t.Fatalf("re-removing should not error: %v", err)
		}
		got, _ = s.GetIssue(child.ID)
		if got.Version != afterFirst {
			t.Errorf("a repeated remove bumped the version: %d -> %d", afterFirst, got.Version)
		}
		if afterFirst <= version {
			t.Errorf("the add/remove pair should have advanced the version, got %d", afterFirst)
		}
	})
}

func TestClosedTicketStaysEditable(t *testing.T) {
	eachDependencyStore(t, func(t *testing.T, s Store) {
		parent, _ := s.CreateIssue("Parent", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		closed, _ := s.CreateIssue("Closed", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		if _, err := s.CloseIssue(closed.ID, "done", false); err != nil {
			t.Fatalf("close failed: %v", err)
		}

		// Closed is a state, not a lock (decision 21): dependencies can still
		// be added, removed, and the ticket still edited.
		if err := s.AddDependency(closed.ID, parent.ID, false); err != nil {
			t.Fatalf("adding a dependency to a closed ticket should work: %v", err)
		}
		if err := s.RemoveDependency(closed.ID, parent.ID, false); err != nil {
			t.Fatalf("removing a dependency from a closed ticket should work: %v", err)
		}

		updated, err := s.UpdateIssue(closed.ID, "Renamed", "", "", "", "", nil, nil, nil, nil, false)
		if err != nil {
			t.Fatalf("editing a closed ticket should work: %v", err)
		}
		if updated.Title != "Renamed" {
			t.Errorf("title: got %q, want Renamed", updated.Title)
		}
		if updated.Status != types.StatusClosed {
			t.Errorf("status: got %s, want it to stay closed", updated.Status)
		}
	})
}
