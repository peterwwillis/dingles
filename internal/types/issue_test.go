package types

import (
	"encoding/json"
	"testing"
	"time"
)

func TestIssueJSON(t *testing.T) {
	issue := &Issue{
		ID:          "test-123",
		Title:       "Test Issue",
		Description: "Description",
		Type:        TypeTask,
		Priority:    PriorityP1,
		Status:      StatusOpen,
		Assignee:    "user",
		Parent:      "parent-123",
		DependsOn:   []string{"dep-1", "dep-2"},
		Tags:        []string{"tag1", "tag2"},
	}

	data, err := json.Marshal(issue)
	if err != nil {
		t.Fatalf("failed to marshal issue: %v", err)
	}

	var unmarshaled Issue
	if err := json.Unmarshal(data, &unmarshaled); err != nil {
		t.Fatalf("failed to unmarshal issue: %v", err)
	}

	if unmarshaled.ID != issue.ID {
		t.Errorf("expected ID '%s', got '%s'", issue.ID, unmarshaled.ID)
	}
	if unmarshaled.Title != issue.Title {
		t.Errorf("expected Title '%s', got '%s'", issue.Title, unmarshaled.Title)
	}
	if unmarshaled.Type != issue.Type {
		t.Errorf("expected Type '%s', got '%s'", issue.Type, unmarshaled.Type)
	}
	if len(unmarshaled.DependsOn) != len(issue.DependsOn) {
		t.Errorf("expected %d depends_on, got %d", len(issue.DependsOn), len(unmarshaled.DependsOn))
	}
	if len(unmarshaled.Tags) != len(issue.Tags) {
		t.Errorf("expected %d tags, got %d", len(issue.Tags), len(unmarshaled.Tags))
	}
}

func TestIssueEventJSON(t *testing.T) {
	issue := &Issue{
		ID:     "test-456",
		Title:  "Event Test",
		Type:   TypeBug,
		Status: StatusOpen,
	}

	event := IssueEvent{
		Type:      "create",
		Issue:     issue,
		Timestamp: time.Now().UTC(),
	}

	data, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("failed to marshal event: %v", err)
	}

	var unmarshaled IssueEvent
	if err := json.Unmarshal(data, &unmarshaled); err != nil {
		t.Fatalf("failed to unmarshal event: %v", err)
	}

	if unmarshaled.Type != "create" {
		t.Errorf("expected type 'create', got '%s'", unmarshaled.Type)
	}
	if unmarshaled.Issue == nil {
		t.Fatal("expected Issue to be unmarshaled")
	}
	if unmarshaled.Issue.ID != issue.ID {
		t.Errorf("expected Issue.ID '%s', got '%s'", issue.ID, unmarshaled.Issue.ID)
	}
}

func TestStatusConstants(t *testing.T) {
	if StatusOpen != "open" {
		t.Errorf("expected StatusOpen to be 'open', got '%s'", StatusOpen)
	}
	if StatusInProgress != "in_progress" {
		t.Errorf("expected StatusInProgress to be 'in_progress', got '%s'", StatusInProgress)
	}
	if StatusBlocked != "blocked" {
		t.Errorf("expected StatusBlocked to be 'blocked', got '%s'", StatusBlocked)
	}
	if StatusClosed != "closed" {
		t.Errorf("expected StatusClosed to be 'closed', got '%s'", StatusClosed)
	}
}

func TestPriorityConstants(t *testing.T) {
	if PriorityP0 != 0 {
		t.Errorf("expected PriorityP0 to be 0, got %d", PriorityP0)
	}
	if PriorityP1 != 1 {
		t.Errorf("expected PriorityP1 to be 1, got %d", PriorityP1)
	}
	if PriorityP4 != 4 {
		t.Errorf("expected PriorityP4 to be 4, got %d", PriorityP4)
	}
}

func TestTypeConstants(t *testing.T) {
	if TypeTask != "task" {
		t.Errorf("expected TypeTask to be 'task', got '%s'", TypeTask)
	}
	if TypeBug != "bug" {
		t.Errorf("expected TypeBug to be 'bug', got '%s'", TypeBug)
	}
	if TypeEpic != "epic" {
		t.Errorf("expected TypeEpic to be 'epic', got '%s'", TypeEpic)
	}
}

func TestCommentJSON(t *testing.T) {
	now := time.Now().UTC()
	cmt := Comment{
		ID:        "cmt-abc123",
		Author:    "alice",
		Body:      "Found the root cause",
		CreatedAt: now,
	}

	data, err := json.Marshal(cmt)
	if err != nil {
		t.Fatalf("failed to marshal comment: %v", err)
	}

	var unmarshaled Comment
	if err := json.Unmarshal(data, &unmarshaled); err != nil {
		t.Fatalf("failed to unmarshal comment: %v", err)
	}

	if unmarshaled.ID != cmt.ID {
		t.Errorf("expected ID '%s', got '%s'", cmt.ID, unmarshaled.ID)
	}
	if unmarshaled.Author != cmt.Author {
		t.Errorf("expected Author '%s', got '%s'", cmt.Author, unmarshaled.Author)
	}
	if unmarshaled.Body != cmt.Body {
		t.Errorf("expected Body '%s', got '%s'", cmt.Body, unmarshaled.Body)
	}
}

func TestCalculateHash_WithComments(t *testing.T) {
	issue := &Issue{
		ID:          "ding-hash-cmt",
		Title:       "Hash Comment Test",
		Description: "Desc",
		Type:        TypeTask,
		Priority:    PriorityP1,
		Status:      StatusOpen,
	}
	hashNoComment := issue.CalculateHash()

	issue.Comments = []Comment{
		{ID: "cmt-1", Author: "ai", Body: "first comment"},
	}
	hashWithComment := issue.CalculateHash()

	if hashNoComment == hashWithComment {
		t.Error("hash should change when comments are added")
	}

	issue.Comments = append(issue.Comments, Comment{ID: "cmt-2", Author: "user", Body: "second comment"})
	hashTwoComments := issue.CalculateHash()
	if hashWithComment == hashTwoComments {
		t.Error("hash should change when an additional comment is added")
	}
}

func TestCalculateHash(t *testing.T) {
	issue := &Issue{
		ID:          "ding-abc123",
		Title:       "Test",
		Description: "Desc",
		Type:        TypeTask,
		Priority:    PriorityP1,
		Status:      StatusOpen,
		Assignee:    "alice",
		Parent:      "parent-1",
		DependsOn:   []string{"dep-1"},
		Tags:        []string{"tag-1"},
	}
	hash1 := issue.CalculateHash()
	if hash1 == "" {
		t.Error("hash should not be empty")
	}

	issue.Title = "Different"
	hash2 := issue.CalculateHash()
	if hash1 == hash2 {
		t.Error("hash should change when title changes")
	}

	issue.Title = "Test"
	issue.Description = "Other"
	hash3 := issue.CalculateHash()
	if hash1 == hash3 {
		t.Error("hash should change when description changes")
	}

	issue.Description = "Desc"
	issue.Priority = PriorityP2
	hash4 := issue.CalculateHash()
	if hash1 == hash4 {
		t.Error("hash should change when priority changes")
	}

	issue.Priority = PriorityP1
	issue.Type = TypeBug
	hash5 := issue.CalculateHash()
	if hash1 == hash5 {
		t.Error("hash should change when type changes")
	}

	issue.Type = TypeTask
	issue.Parent = "other"
	hash6 := issue.CalculateHash()
	if hash1 == hash6 {
		t.Error("hash should change when parent changes")
	}

	issue.Parent = "parent-1"
	issue.DependsOn = []string{"dep-2"}
	hash7 := issue.CalculateHash()
	if hash1 == hash7 {
		t.Error("hash should change when depends_on changes")
	}

	issue.DependsOn = []string{"dep-1"}
	issue.Tags = []string{"tag-2"}
	hash8 := issue.CalculateHash()
	if hash1 == hash8 {
		t.Error("hash should change when tags changes")
	}

	issue.Tags = []string{"tag-1"}
	hash9 := issue.CalculateHash()
	if hash1 != hash9 {
		t.Error("hash should be stable when all fields restored")
	}
}

func TestStatus_IsValid(t *testing.T) {
	tests := []struct {
		status Status
		valid  bool
	}{
		{StatusOpen, true},
		{StatusInProgress, true},
		{StatusBlocked, true},
		{StatusClosed, true},
		{Status(""), false},
		{Status("completed"), false},
		{Status("done"), false},
		{Status("in_progress"), true},
	}
	for _, tt := range tests {
		got := tt.status.IsValid()
		if got != tt.valid {
			t.Errorf("Status(%q).IsValid() = %v, want %v", tt.status, got, tt.valid)
		}
	}
}

func TestIssue_Clone(t *testing.T) {
	original := &Issue{
		ID:        "test",
		Title:     "Test",
		DependsOn: []string{"dep1", "dep2"},
		Tags:      []string{"tag1", "tag2"},
		Comments: []Comment{
			{ID: "cmt-1", Author: "alice", Body: "first"},
		},
	}

	clone := original.Clone()

	if clone.ID != original.ID {
		t.Error("clone should have same ID")
	}

	clone.DependsOn[0] = "modified"
	if original.DependsOn[0] == "modified" {
		t.Error("clone's DependsOn slice should be a copy, not a reference")
	}

	clone.Tags[0] = "modified"
	if original.Tags[0] == "modified" {
		t.Error("clone's Tags slice should be a copy, not a reference")
	}

	clone.Comments[0].Body = "modified"
	if original.Comments[0].Body == "modified" {
		t.Error("clone's Comments slice should be a copy, not a reference")
	}
}
