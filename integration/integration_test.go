package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"peterw.io/dingles/internal/commands"
	"peterw.io/dingles/internal/store"
	"peterw.io/dingles/internal/types"
)

func runWorkflow(t *testing.T, mode types.Mode) {
	t.Helper()
	tmpDir := t.TempDir()
	s, err := store.New(tmpDir, mode, nil)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	cli := commands.New(s)

	// 1. Create issues
	issue1, err := cli.Create("Epic One", "Description", string(types.TypeEpic), "alice", "", 0, nil, []string{"mvp"}, false, false)
	if err != nil {
		t.Fatalf("create issue1 failed: %v", err)
	}
	issue2, err := cli.Create("Task One", "Do something", string(types.TypeTask), "", issue1.ID, 1, nil, nil, false, false)
	if err != nil {
		t.Fatalf("create issue2 failed: %v", err)
	}
	issue3, err := cli.Create("Bug One", "Fix crash", string(types.TypeBug), "bob", "", 2, []string{issue2.ID}, nil, false, false)
	if err != nil {
		t.Fatalf("create issue3 failed: %v", err)
	}

	// 2. List
	if err := cli.List("", "", "table", false); err != nil {
		t.Errorf("list failed: %v", err)
	}

	// 3. Show
	if err := cli.Show(issue1.ID, "json"); err != nil {
		t.Errorf("show failed: %v", err)
	}

	// 4. Update
	priority := 2
	updated, err := cli.Update(issue2.ID, "Task One Updated", "Updated desc", "charlie", "", string(types.TypeBug), &priority, nil, nil, "", "", "", "", false, false)
	if err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if updated.Title != "Task One Updated" {
		t.Errorf("title not updated: got %q", updated.Title)
	}
	if updated.Priority != types.PriorityP2 {
		t.Errorf("priority not updated: got %d", updated.Priority)
	}
	if updated.Type != types.TypeBug {
		t.Errorf("type not updated: got %s", updated.Type)
	}

	// 5. Close dependency to unblock issue3
	_, err = cli.Update(issue2.ID, "", "", "", "", "", nil, nil, nil, string(types.StatusClosed), "done", "", "", false, false)
	if err != nil {
		t.Fatalf("close failed: %v", err)
	}

	// 6. Ready should include issue3 now
	readyIssues, err := s.GetReadyIssues(store.ReadyFilter{})
	if err != nil {
		t.Fatalf("get ready issues failed: %v", err)
	}
	found := false
	for _, r := range readyIssues.Ready {
		if r.ID == issue3.ID {
			found = true
			break
		}
	}
	if !found {
		t.Error("issue3 should be ready after dependency closed")
	}

	// 7. Claim issue3
	claimed, err := cli.Claim(issue3.ID, "dave", "", "", false, false)
	if err != nil {
		t.Fatalf("claim failed: %v", err)
	}
	if claimed.Assignee != "dave" {
		t.Errorf("assignee not claimed: got %q", claimed.Assignee)
	}

	// 8. Close issue3
	_, err = cli.Update(issue3.ID, "", "", "", "", "", nil, nil, nil, string(types.StatusClosed), "fixed", "", "", false, false)
	if err != nil {
		t.Fatalf("close issue3 failed: %v", err)
	}

	// 9. Stats
	stats, err := s.GetStats()
	if err != nil {
		t.Fatalf("stats failed: %v", err)
	}
	if stats.Total != 3 {
		t.Errorf("total: got %d, want 3", stats.Total)
	}
	if stats.Open != 1 {
		t.Errorf("open: got %d, want 1", stats.Open)
	}
	if stats.InProgress != 0 {
		t.Errorf("in progress: got %d, want 0 (the claimed issue was closed again)", stats.InProgress)
	}
	if stats.Closed != 2 {
		t.Errorf("closed: got %d, want 2", stats.Closed)
	}
	if stats.Open+stats.InProgress+stats.Closed != stats.Total {
		t.Errorf("state counts do not add up to the total: %+v", stats)
	}

	// 10. Compact
	if err := cli.Compact(false); err != nil {
		t.Fatalf("compact failed: %v", err)
	}
	issues, _ := s.ListIssues()
	if len(issues) != 1 {
		t.Errorf("after compact: got %d issues, want 1", len(issues))
	}
	if issues[0].ID != issue1.ID {
		t.Errorf("remaining issue: got %s, want %s", issues[0].ID, issue1.ID)
	}

	// 11. Delete remaining
	if err := cli.Delete(issue1.ID, false, false); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	issues, _ = s.ListIssues()
	if len(issues) != 0 {
		t.Errorf("after delete: got %d issues, want 0", len(issues))
	}

	// 12. Config check
	cfg, err := s.Config()
	if err != nil {
		t.Fatalf("config failed: %v", err)
	}
	if cfg.StorageMode != mode {
		t.Errorf("config storage mode: got %s, want %s", cfg.StorageMode, mode)
	}
}

func TestWorkflow_BranchMode(t *testing.T) {
	runWorkflow(t, types.ModeBranch)
}

func TestWorkflow_JSONLMode(t *testing.T) {
	runWorkflow(t, types.ModeJSONL)
}

func TestInit_ConfigPersistence(t *testing.T) {
	tmpDir := t.TempDir()
	dinglesPath := filepath.Join(tmpDir, ".dingles")
	if err := os.MkdirAll(dinglesPath, 0755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}

	s, err := store.New(dinglesPath, types.ModeJSONL, nil)
	if err != nil {
		t.Fatalf("store new failed: %v", err)
	}

	configPath := filepath.Join(dinglesPath, "config.json")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		t.Error("config.json should exist after store init")
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("failed to read config: %v", err)
	}
	if !strings.Contains(string(data), "storage_mode") {
		t.Error("config should contain storage_mode")
	}
	if !strings.Contains(string(data), "_documentation") {
		t.Error("config should document its options")
	}

	cfg, err := s.Config()
	if err != nil {
		t.Fatalf("failed to get config: %v", err)
	}
	if cfg.StorageMode != types.ModeCurrent {
		t.Errorf("config storage mode: got %s, want %s", cfg.StorageMode, types.ModeCurrent)
	}
}

func TestCircularDependency_Detected(t *testing.T) {
	tmpDir := t.TempDir()
	s, _ := store.New(tmpDir, types.ModeJSONL, nil)
	cli := commands.New(s)

	a, _ := cli.Create("A", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	b, _ := cli.Create("B", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	c, _ := cli.Create("C", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)

	cli.DepAdd(b.ID, a.ID, false, false)
	cli.DepAdd(c.ID, b.ID, false, false)

	if err := cli.DepAdd(a.ID, c.ID, false, false); err == nil {
		t.Error("expected circular dependency error")
	}
}

func TestReopenClosedIssue(t *testing.T) {
	tmpDir := t.TempDir()
	s, _ := store.New(tmpDir, types.ModeJSONL, nil)
	cli := commands.New(s)

	issue, _ := cli.Create("Lifecycle", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	if _, err := cli.Update(issue.ID, "", "", "", "", "", nil, nil, nil, string(types.StatusClosed), "done", "", "", false, false); err != nil {
		t.Fatalf("close via update --status failed: %v", err)
	}

	reopened, err := cli.Update(issue.ID, "", "", "", "", "", nil, nil, nil, string(types.StatusOpen), "", "", "", false, false)
	if err != nil {
		t.Fatalf("reopen via update --status failed: %v", err)
	}
	if reopened.Status != types.StatusOpen {
		t.Errorf("status: got %s, want open", reopened.Status)
	}
	if reopened.ClosedReason != "" {
		t.Errorf("closed_reason should be cleared, got %q", reopened.ClosedReason)
	}
	if reopened.ClosedAt != nil {
		t.Error("closed_at should be nil after reopen")
	}
}

// TestStatusTransitionRoundTrip exercises every status transition through the
// single update path, including the in_progress -> open move that the removed
// reopen command could not perform (ding-dc18dec7).
func TestStatusTransitionRoundTrip(t *testing.T) {
	tmpDir := t.TempDir()
	s, _ := store.New(tmpDir, types.ModeBranch, nil)
	cli := commands.New(s)

	issue, err := cli.Create("Transitions", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}

	transitions := []struct {
		from types.Status
		to   types.Status
	}{
		{types.StatusOpen, types.StatusInProgress},
		{types.StatusInProgress, types.StatusOpen},
		{types.StatusOpen, types.StatusClosed},
		{types.StatusClosed, types.StatusOpen},
	}

	for _, tr := range transitions {
		updated, err := cli.Update(issue.ID, "", "", "", "", "", nil, nil, nil, string(tr.to), "", "", "", false, false)
		if err != nil {
			t.Fatalf("%s -> %s failed: %v", tr.from, tr.to, err)
		}
		if updated.Status != tr.to {
			t.Fatalf("%s -> %s: got status %s", tr.from, tr.to, updated.Status)
		}
		if tr.to == types.StatusClosed && updated.ClosedAt == nil {
			t.Fatalf("%s -> %s: closed_at should be stamped", tr.from, tr.to)
		}
		if tr.to != types.StatusClosed && (updated.ClosedAt != nil || updated.ClosedReason != "") {
			t.Fatalf("%s -> %s: close metadata should be cleared", tr.from, tr.to)
		}
	}
}
