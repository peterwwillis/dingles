package store

import (
	"os"
	"path/filepath"
	"testing"

	"peterw.io/dingles/internal/types"
)

func TestBranchStore(t *testing.T) {
	tmpDir := t.TempDir()
	s, err := New(tmpDir, types.ModeBranch, nil)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	t.Run("CreateIssue", func(t *testing.T) {
		issue, err := s.CreateIssue("Test Issue", "Description", types.TypeTask, types.PriorityP1, "user", "", "", nil, nil, false)
		if err != nil {
			t.Fatalf("failed to create issue: %v", err)
		}
		if issue.Title != "Test Issue" {
			t.Errorf("expected title 'Test Issue', got '%s'", issue.Title)
		}
		if issue.Status != types.StatusOpen {
			t.Errorf("expected status 'open', got '%s'", issue.Status)
		}
		if issue.Type != types.TypeTask {
			t.Errorf("expected type 'task', got '%s'", issue.Type)
		}
	})

	t.Run("GetIssue", func(t *testing.T) {
		created, _ := s.CreateIssue("Get Test", "", types.TypeBug, types.PriorityP0, "", "", "", nil, nil, false)

		got, err := s.GetIssue(created.ID)
		if err != nil {
			t.Fatalf("failed to get issue: %v", err)
		}
		if got.ID != created.ID {
			t.Errorf("expected ID '%s', got '%s'", created.ID, got.ID)
		}
		if got.Title != "Get Test" {
			t.Errorf("expected title 'Get Test', got '%s'", got.Title)
		}
	})

	t.Run("GetIssue_NotFound", func(t *testing.T) {
		_, err := s.GetIssue("nonexistent")
		if err != ErrIssueNotFound {
			t.Errorf("expected ErrIssueNotFound, got %v", err)
		}
	})

	t.Run("ListIssues", func(t *testing.T) {
		s.CreateIssue("List Test 1", "", types.TypeTask, types.PriorityP0, "", "", "", nil, nil, false)
		s.CreateIssue("List Test 2", "", types.TypeBug, types.PriorityP1, "", "", "", nil, nil, false)

		issues, err := s.ListIssues()
		if err != nil {
			t.Fatalf("failed to list issues: %v", err)
		}
		if len(issues) < 2 {
			t.Errorf("expected at least 2 issues, got %d", len(issues))
		}
	})

	t.Run("UpdateIssue", func(t *testing.T) {
		created, _ := s.CreateIssue("Update Test", "", types.TypeTask, types.PriorityP1, "", "", "", nil, nil, false)

		status := types.StatusInProgress
		updated, err := s.UpdateIssue(created.ID, "Updated Title", "New description", "newuser", &status, nil, false)
		if err != nil {
			t.Fatalf("failed to update issue: %v", err)
		}
		if updated.Title != "Updated Title" {
			t.Errorf("expected title 'Updated Title', got '%s'", updated.Title)
		}
		if updated.Status != types.StatusInProgress {
			t.Errorf("expected status 'in_progress', got '%s'", updated.Status)
		}
	})

	t.Run("CloseIssue", func(t *testing.T) {
		created, _ := s.CreateIssue("Close Test", "", types.TypeTask, types.PriorityP1, "", "", "", nil, nil, false)

		closed, err := s.CloseIssue(created.ID, "Fixed", false)
		if err != nil {
			t.Fatalf("failed to close issue: %v", err)
		}
		if closed.Status != types.StatusClosed {
			t.Errorf("expected status 'closed', got '%s'", closed.Status)
		}
		if closed.ClosedReason != "Fixed" {
			t.Errorf("expected closed reason 'Fixed', got '%s'", closed.ClosedReason)
		}
	})

	t.Run("DeleteIssue", func(t *testing.T) {
		created, _ := s.CreateIssue("Delete Test", "", types.TypeTask, types.PriorityP1, "", "", "", nil, nil, false)

		err := s.DeleteIssue(created.ID, false)
		if err != nil {
			t.Fatalf("failed to delete issue: %v", err)
		}

		_, err = s.GetIssue(created.ID)
		if err != ErrIssueNotFound {
			t.Errorf("expected ErrIssueNotFound, got %v", err)
		}
	})

	t.Run("IssueTypes", func(t *testing.T) {
		task, _ := s.CreateIssue("Type Task", "", types.TypeTask, types.PriorityP1, "", "", "", nil, nil, false)
		if task.Type != types.TypeTask {
			t.Errorf("expected type 'task', got '%s'", task.Type)
		}

		bug, _ := s.CreateIssue("Type Bug", "", types.TypeBug, types.PriorityP1, "", "", "", nil, nil, false)
		if bug.Type != types.TypeBug {
			t.Errorf("expected type 'bug', got '%s'", bug.Type)
		}

		epic, _ := s.CreateIssue("Type Epic", "", types.TypeEpic, types.PriorityP1, "", "", "", nil, nil, false)
		if epic.Type != types.TypeEpic {
			t.Errorf("expected type 'epic', got '%s'", epic.Type)
		}
	})

	t.Run("IssueTags", func(t *testing.T) {
		issue, err := s.CreateIssue("Tags Test", "", types.TypeTask, types.PriorityP1, "", "", "", nil, []string{"frontend", "urgent"}, false)
		if err != nil {
			t.Fatalf("failed to create issue with tags: %v", err)
		}
		if len(issue.Tags) != 2 {
			t.Errorf("expected 2 tags, got %d", len(issue.Tags))
		}
	})

	t.Run("GetStats", func(t *testing.T) {
		s.CreateIssue("Stats Open", "", types.TypeTask, types.PriorityP1, "", "", "", nil, nil, false)
		closedIssue, _ := s.CreateIssue("Stats Closed", "", types.TypeTask, types.PriorityP1, "", "", "", nil, nil, false)
		s.CloseIssue(closedIssue.ID, "Done", false)

		total, open, closedCount, err := s.GetStats()
		if err != nil {
			t.Fatalf("failed to get stats: %v", err)
		}
		if total < 2 {
			t.Errorf("expected at least 2 total issues, got %d", total)
		}
		if closedCount < 1 {
			t.Errorf("expected at least 1 closed issue, got %d", closedCount)
		}
		_ = open
	})
}

func TestBranchStore_IssueFilePath(t *testing.T) {
	tmpDir := t.TempDir()
	s, err := New(tmpDir, types.ModeBranch, nil)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	issue, _ := s.CreateIssue("File Path Test", "", types.TypeTask, types.PriorityP1, "", "", "", nil, nil, false)

	issueDir := filepath.Join(tmpDir, "issues")
	hash := issueHash(issue.ID)
	mid := len(hash) / 2
	dir1 := hash[:mid]
	dir2 := hash[mid:]
	expectedPath := filepath.Join(issueDir, dir1, dir2, issue.ID+".json")

	if _, err := os.Stat(expectedPath); os.IsNotExist(err) {
		t.Errorf("expected issue file at %s", expectedPath)
	}
}
