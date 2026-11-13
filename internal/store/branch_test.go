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
		issue, err := s.CreateIssue("Test Issue", "Description", types.TypeTask, types.PriorityP1, "user", "", nil, nil, false)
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
		created, _ := s.CreateIssue("Get Test", "", types.TypeBug, types.PriorityP0, "", "", nil, nil, false)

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
		_, err := s.GetIssue("ding-ffffffff")
		if err != ErrIssueNotFound {
			t.Errorf("expected ErrIssueNotFound, got %v", err)
		}
	})

	t.Run("ListIssues", func(t *testing.T) {
		s.CreateIssue("List Test 1", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		s.CreateIssue("List Test 2", "", types.TypeBug, types.PriorityP1, "", "", nil, nil, false)

		issues, err := s.ListIssues()
		if err != nil {
			t.Fatalf("failed to list issues: %v", err)
		}
		if len(issues) < 2 {
			t.Errorf("expected at least 2 issues, got %d", len(issues))
		}
	})

	t.Run("UpdateIssue", func(t *testing.T) {
		created, _ := s.CreateIssue("Update Test", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		updated, err := s.UpdateIssue(created.ID, "Updated Title", "New description", "newuser", "", "", nil, nil, nil, nil, false)
		if err != nil {
			t.Fatalf("failed to update issue: %v", err)
		}
		if updated.Title != "Updated Title" {
			t.Errorf("expected title 'Updated Title', got '%s'", updated.Title)
		}
		if updated.Status != types.StatusOpen {
			t.Errorf("expected status to stay 'open', got '%s'", updated.Status)
		}
	})

	t.Run("UpdateIssue_AllFields", func(t *testing.T) {
		created, _ := s.CreateIssue("All Fields", "desc", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		priority := types.PriorityP2
		updated, err := s.UpdateIssue(created.ID, "New Title", "New Desc", "bob", "parent-1", types.TypeBug, &priority, nil, nil, nil, false)
		if err != nil {
			t.Fatalf("failed to update: %v", err)
		}
		if updated.Title != "New Title" {
			t.Errorf("title: got %q, want %q", updated.Title, "New Title")
		}
		if updated.Description != "New Desc" {
			t.Errorf("description: got %q, want %q", updated.Description, "New Desc")
		}
		if updated.Assignee != "bob" {
			t.Errorf("assignee: got %q, want %q", updated.Assignee, "bob")
		}
		if updated.Parent != "parent-1" {
			t.Errorf("parent: got %q, want %q", updated.Parent, "parent-1")
		}
		if updated.Type != types.TypeBug {
			t.Errorf("type: got %s, want %s", updated.Type, types.TypeBug)
		}
		if updated.Priority != types.PriorityP2 {
			t.Errorf("priority: got %d, want %d", updated.Priority, types.PriorityP2)
		}
		if updated.Status != types.StatusOpen {
			t.Errorf("status: got %s, want %s", updated.Status, types.StatusOpen)
		}
	})

	t.Run("CloseIssue", func(t *testing.T) {
		created, _ := s.CreateIssue("Close Test", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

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

	t.Run("CloseIssue_AlreadyClosed", func(t *testing.T) {
		created, _ := s.CreateIssue("Double Close Test", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		s.CloseIssue(created.ID, "First close", false)

		_, err := s.CloseIssue(created.ID, "Second close", false)
		if err == nil {
			t.Error("expected error when closing already closed issue")
		}
	})

	t.Run("ClaimIssue", func(t *testing.T) {
		created, _ := s.CreateIssue("Claim Test", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		claimed, err := s.ClaimIssue(created.ID, "claimer", false)
		if err != nil {
			t.Fatalf("failed to claim issue: %v", err)
		}
		if claimed.Status != types.StatusInProgress {
			t.Errorf("expected status 'in_progress', got '%s'", claimed.Status)
		}
		if claimed.Assignee != "claimer" {
			t.Errorf("expected assignee 'claimer', got '%s'", claimed.Assignee)
		}
	})

	t.Run("ClaimIssue_ClosedIssue", func(t *testing.T) {
		created, _ := s.CreateIssue("Claim Closed Test", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		s.CloseIssue(created.ID, "Close it", false)

		_, err := s.ClaimIssue(created.ID, "claimer", false)
		if err == nil {
			t.Error("expected error when claiming closed issue")
		}
	})

	t.Run("ClaimIssueWithComment", func(t *testing.T) {
		created, _ := s.CreateIssue("Claim Comment Test", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		claimed, err := s.ClaimIssueWithComment(created.ID, "claimer", "Starting implementation", "alice", false)
		if err != nil {
			t.Fatalf("failed to claim issue with comment: %v", err)
		}
		if claimed.Status != types.StatusInProgress {
			t.Errorf("expected status 'in_progress', got '%s'", claimed.Status)
		}
		if claimed.Assignee != "claimer" {
			t.Errorf("expected assignee 'claimer', got '%s'", claimed.Assignee)
		}
		if len(claimed.Comments) != 1 {
			t.Fatalf("expected 1 comment, got %d", len(claimed.Comments))
		}
		if claimed.Comments[0].Body != "Starting implementation" {
			t.Errorf("comment body: got %q", claimed.Comments[0].Body)
		}
		if claimed.Comments[0].Author != "alice" {
			t.Errorf("comment author: got %q, want alice", claimed.Comments[0].Author)
		}

		// The comment must be visible from a fresh read (persisted).
		fresh, err := s.GetIssue(created.ID)
		if err != nil {
			t.Fatalf("failed to reload issue: %v", err)
		}
		if len(fresh.Comments) != 1 || fresh.Comments[0].Body != "Starting implementation" {
			t.Errorf("comment not persisted: %+v", fresh.Comments)
		}
	})

	t.Run("ClaimIssueWithComment_EmptyComment", func(t *testing.T) {
		created, _ := s.CreateIssue("Claim Empty Comment Test", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		claimed, err := s.ClaimIssueWithComment(created.ID, "claimer", "", "", false)
		if err != nil {
			t.Fatalf("failed to claim issue: %v", err)
		}
		if len(claimed.Comments) != 0 {
			t.Errorf("expected no comments for empty comment, got %d", len(claimed.Comments))
		}
	})

	t.Run("ClaimIssueWithComment_ClosedIssue", func(t *testing.T) {
		created, _ := s.CreateIssue("Claim Comment Closed Test", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		s.CloseIssue(created.ID, "Close it", false)

		_, err := s.ClaimIssueWithComment(created.ID, "claimer", "should not land", "alice", false)
		if err == nil {
			t.Fatal("expected error when claiming closed issue with comment")
		}

		// All-or-nothing: the comment must not have been applied either.
		fresh, err := s.GetIssue(created.ID)
		if err != nil {
			t.Fatalf("failed to reload issue: %v", err)
		}
		if len(fresh.Comments) != 0 {
			t.Errorf("comment must not be applied when claim fails, got %d comments", len(fresh.Comments))
		}
		if fresh.Status != types.StatusClosed {
			t.Errorf("status must remain closed, got %s", fresh.Status)
		}
	})

	t.Run("GetReadyIssues", func(t *testing.T) {
		s.CreateIssue("Ready 1", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		ready2, _ := s.CreateIssue("Ready 2", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		ready, err := s.GetReadyIssues()
		if err != nil {
			t.Fatalf("failed to get ready issues: %v", err)
		}
		if len(ready) < 2 {
			t.Errorf("expected at least 2 ready issues, got %d", len(ready))
		}

		s.CloseIssue(ready2.ID, "Done", false)
		ready, _ = s.GetReadyIssues()
		found := false
		for _, r := range ready {
			if r.ID == ready2.ID {
				found = true
				break
			}
		}
		if found {
			t.Error("closed issue should not be in ready list")
		}
	})

	t.Run("GetReadyIssues_WithDependencies", func(t *testing.T) {
		parent, _ := s.CreateIssue("Parent Task", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		child, _ := s.CreateIssue("Child Task", "", types.TypeTask, types.PriorityP0, "", "", []string{parent.ID}, nil, false)

		ready, err := s.GetReadyIssues()
		if err != nil {
			t.Fatalf("failed to get ready issues: %v", err)
		}

		for _, r := range ready {
			if r.ID == child.ID {
				t.Error("child with open dependency should not be ready")
			}
		}

		s.CloseIssue(parent.ID, "Done", false)
		ready, _ = s.GetReadyIssues()

		found := false
		for _, r := range ready {
			if r.ID == child.ID {
				found = true
				break
			}
		}
		if !found {
			t.Error("child should be ready after parent is closed")
		}
	})

	t.Run("AddDependency", func(t *testing.T) {
		parent, _ := s.CreateIssue("Dep Parent", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		child, _ := s.CreateIssue("Dep Child", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		err := s.AddDependency(child.ID, parent.ID, false)
		if err != nil {
			t.Fatalf("failed to add dependency: %v", err)
		}

		updated, _ := s.GetIssue(child.ID)
		if len(updated.DependsOn) != 1 || updated.DependsOn[0] != parent.ID {
			t.Error("dependency not added correctly")
		}
	})

	t.Run("AddDependency_Duplicate", func(t *testing.T) {
		parent, _ := s.CreateIssue("Dup Parent", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		child, _ := s.CreateIssue("Dup Child", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		s.AddDependency(child.ID, parent.ID, false)
		err := s.AddDependency(child.ID, parent.ID, false)
		if err != nil {
			t.Error("adding duplicate dependency should not error")
		}
	})

	t.Run("AddDependency_Circular", func(t *testing.T) {
		t1, _ := s.CreateIssue("Circ 1", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		t2, _ := s.CreateIssue("Circ 2", "", types.TypeTask, types.PriorityP0, "", "", []string{t1.ID}, nil, false)

		err := s.AddDependency(t1.ID, t2.ID, false)
		if err != ErrCircularDep {
			t.Errorf("expected ErrCircularDep, got %v", err)
		}
	})

	t.Run("RemoveDependency", func(t *testing.T) {
		parent, _ := s.CreateIssue("Remove Parent", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		child, _ := s.CreateIssue("Remove Child", "", types.TypeTask, types.PriorityP1, "", "", []string{parent.ID}, nil, false)

		err := s.RemoveDependency(child.ID, parent.ID, false)
		if err != nil {
			t.Fatalf("failed to remove dependency: %v", err)
		}

		updated, _ := s.GetIssue(child.ID)
		if len(updated.DependsOn) != 0 {
			t.Error("dependency not removed correctly")
		}
	})

	t.Run("DeleteIssue", func(t *testing.T) {
		created, _ := s.CreateIssue("Delete Test", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		err := s.DeleteIssue(created.ID, false)
		if err != nil {
			t.Fatalf("failed to delete issue: %v", err)
		}

		_, err = s.GetIssue(created.ID)
		if err != ErrIssueNotFound {
			t.Errorf("expected ErrIssueNotFound, got %v", err)
		}
	})

	t.Run("GetStats", func(t *testing.T) {
		s.CreateIssue("Stats Open", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		closedIssue, _ := s.CreateIssue("Stats Closed", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		s.CloseIssue(closedIssue.ID, "Done", false)

		stats, err := s.GetStats()
		if err != nil {
			t.Fatalf("failed to get stats: %v", err)
		}
		if stats.Total < 2 {
			t.Errorf("expected at least 2 total issues, got %d", stats.Total)
		}
		if stats.Closed < 1 {
			t.Errorf("expected at least 1 closed issue, got %d", stats.Closed)
		}
		if stats.Open+stats.InProgress+stats.Closed != stats.Total {
			t.Errorf("state counts do not add up to the total: %+v", stats)
		}
	})

	t.Run("Compact", func(t *testing.T) {
		closed1, _ := s.CreateIssue("Compact 1", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		closed2, _ := s.CreateIssue("Compact 2", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		open, _ := s.CreateIssue("Compact Open", "", types.TypeTask, types.PriorityP0, "", "", nil, nil, false)
		s.CloseIssue(closed1.ID, "Done", false)
		s.CloseIssue(closed2.ID, "Done", false)

		err := s.Compact()
		if err != nil {
			t.Fatalf("failed to compact: %v", err)
		}

		issues, _ := s.ListIssues()
		hasClosed := false
		for _, issue := range issues {
			if issue.Status == types.StatusClosed {
				hasClosed = true
				break
			}
		}
		if hasClosed {
			t.Error("closed issues should be removed after compact")
		}

		found := false
		for _, issue := range issues {
			if issue.ID == open.ID {
				found = true
				break
			}
		}
		if !found {
			t.Error("open issue should still exist after compact")
		}
	})

	t.Run("IssueTypes", func(t *testing.T) {
		task, _ := s.CreateIssue("Type Task", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		if task.Type != types.TypeTask {
			t.Errorf("expected type 'task', got '%s'", task.Type)
		}

		bug, _ := s.CreateIssue("Type Bug", "", types.TypeBug, types.PriorityP1, "", "", nil, nil, false)
		if bug.Type != types.TypeBug {
			t.Errorf("expected type 'bug', got '%s'", bug.Type)
		}

		epic, _ := s.CreateIssue("Type Epic", "", types.TypeEpic, types.PriorityP1, "", "", nil, nil, false)
		if epic.Type != types.TypeEpic {
			t.Errorf("expected type 'epic', got '%s'", epic.Type)
		}
	})

	t.Run("IssueTags", func(t *testing.T) {
		issue, err := s.CreateIssue("Tags Test", "", types.TypeTask, types.PriorityP1, "", "", nil, []string{"frontend", "urgent"}, false)
		if err != nil {
			t.Fatalf("failed to create issue with tags: %v", err)
		}
		if len(issue.Tags) != 2 {
			t.Errorf("expected 2 tags, got %d", len(issue.Tags))
		}
	})

	t.Run("IssueParent", func(t *testing.T) {
		parent, _ := s.CreateIssue("Parent Issue", "", types.TypeEpic, types.PriorityP0, "", "", nil, nil, false)
		child, _ := s.CreateIssue("Child Issue", "", types.TypeTask, types.PriorityP1, "", parent.ID, nil, nil, false)

		if child.Parent != parent.ID {
			t.Errorf("expected parent '%s', got '%s'", parent.ID, child.Parent)
		}
	})

	t.Run("AddComment", func(t *testing.T) {
		issue, _ := s.CreateIssue("Comment Test", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		updated, err := s.AddComment(issue.ID, "alice", "Found the root cause", false)
		if err != nil {
			t.Fatalf("AddComment failed: %v", err)
		}
		if len(updated.Comments) != 1 {
			t.Fatalf("expected 1 comment, got %d", len(updated.Comments))
		}
		if updated.Comments[0].Author != "alice" {
			t.Errorf("expected author 'alice', got '%s'", updated.Comments[0].Author)
		}
		if updated.Comments[0].Body != "Found the root cause" {
			t.Errorf("expected body 'Found the root cause', got '%s'", updated.Comments[0].Body)
		}
		if updated.Comments[0].ID == "" {
			t.Error("expected comment ID to be non-empty")
		}
		if updated.Comments[0].CreatedAt.IsZero() {
			t.Error("expected comment CreatedAt to be set")
		}
		if updated.Version != issue.Version+1 {
			t.Errorf("expected version %d, got %d", issue.Version+1, updated.Version)
		}
	})

	t.Run("AddComment_Multiple", func(t *testing.T) {
		issue, _ := s.CreateIssue("Multi Comment", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

		s.AddComment(issue.ID, "alice", "First comment", false)
		updated, _ := s.AddComment(issue.ID, "bob", "Second comment", false)

		if len(updated.Comments) != 2 {
			t.Fatalf("expected 2 comments, got %d", len(updated.Comments))
		}
		if updated.Comments[0].Author != "alice" || updated.Comments[0].Body != "First comment" {
			t.Error("first comment should be preserved")
		}
		if updated.Comments[1].Author != "bob" || updated.Comments[1].Body != "Second comment" {
			t.Error("second comment should be appended")
		}
	})

	t.Run("AddComment_ClosedIssue", func(t *testing.T) {
		issue, _ := s.CreateIssue("Closed Comment", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
		s.CloseIssue(issue.ID, "Done", false)

		updated, err := s.AddComment(issue.ID, "alice", "Lessons learned after close", false)
		if err != nil {
			t.Fatalf("expected comment on closed issue to succeed: %v", err)
		}
		if updated.Status != types.StatusClosed {
			t.Errorf("status should remain closed, got %q", updated.Status)
		}
		if len(updated.Comments) != 1 {
			t.Errorf("expected 1 comment, got %d", len(updated.Comments))
		} else if updated.Comments[0].Body != "Lessons learned after close" {
			t.Errorf("comment body: got %q", updated.Comments[0].Body)
		}
	})

	t.Run("AddComment_Nonexistent", func(t *testing.T) {
		_, err := s.AddComment("ding-ffffffff", "alice", "body", false)
		if err != ErrIssueNotFound {
			t.Errorf("expected ErrIssueNotFound, got %v", err)
		}
	})
}

func TestBranchStore_IssueFilePath(t *testing.T) {
	tmpDir := t.TempDir()
	s, err := New(tmpDir, types.ModeBranch, nil)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	issue, _ := s.CreateIssue("File Path Test", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)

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

func TestBranchStore_Config(t *testing.T) {
	tmpDir := t.TempDir()
	s, err := New(tmpDir, types.ModeBranch, nil)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	cfg, err := s.Config()
	if err != nil {
		t.Fatalf("failed to get config: %v", err)
	}
	if cfg.StorageMode != types.ModeBranch {
		t.Errorf("expected storage mode %s, got %s", types.ModeBranch, cfg.StorageMode)
	}
	if cfg.AutoCommit || cfg.AutoFetch || cfg.AutoPush {
		t.Errorf("expected all auto flags to default to false: %+v", cfg)
	}
}

func TestBranchStore_UpdateStatus(t *testing.T) {
	tmpDir := t.TempDir()
	s, err := New(tmpDir, types.ModeBranch, nil)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}

	created, err := s.CreateIssue("Status Test", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatalf("failed to create issue: %v", err)
	}

	// open -> in_progress -> open: no close metadata is involved, and the
	// transition back to open must work without --force (ding-dc18dec7).
	inProgress := types.StatusInProgress
	moved, err := s.UpdateIssue(created.ID, "", "", "", "", "", nil, nil, nil, &inProgress, false)
	if err != nil {
		t.Fatalf("failed to move issue to in_progress: %v", err)
	}
	if moved.Status != types.StatusInProgress {
		t.Errorf("status: got %s, want in_progress", moved.Status)
	}

	open := types.StatusOpen
	backToOpen, err := s.UpdateIssue(created.ID, "", "", "", "", "", nil, nil, nil, &open, false)
	if err != nil {
		t.Fatalf("failed to move in_progress issue back to open: %v", err)
	}
	if backToOpen.Status != types.StatusOpen {
		t.Errorf("status: got %s, want open", backToOpen.Status)
	}

	// open -> closed via update stamps the close metadata...
	closedStatus := types.StatusClosed
	closed, err := s.UpdateIssue(created.ID, "", "", "", "", "", nil, nil, nil, &closedStatus, false)
	if err != nil {
		t.Fatalf("failed to close via update: %v", err)
	}
	if closed.Status != types.StatusClosed {
		t.Errorf("status: got %s, want closed", closed.Status)
	}
	if closed.ClosedAt == nil {
		t.Error("expected closed_at to be stamped when entering closed")
	}

	// ...and closed -> open clears it, again without --force.
	reopened, err := s.UpdateIssue(created.ID, "", "", "", "", "", nil, nil, nil, &open, false)
	if err != nil {
		t.Fatalf("failed to reopen closed issue: %v", err)
	}
	if reopened.Status != types.StatusOpen {
		t.Errorf("status after reopen: got %s, want open", reopened.Status)
	}
	if reopened.ClosedAt != nil || reopened.ClosedReason != "" {
		t.Errorf("expected close metadata to be cleared, got closed_at=%v closed_reason=%q", reopened.ClosedAt, reopened.ClosedReason)
	}
	if reopened.Version != closed.Version+1 {
		t.Errorf("expected version bump after reopen: got %d, want %d", reopened.Version, closed.Version+1)
	}
}
