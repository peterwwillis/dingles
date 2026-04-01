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
