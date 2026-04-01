package types

import (
	"encoding/json"
	"time"
)

type Status string

const (
	StatusOpen       Status = "open"
	StatusInProgress Status = "in_progress"
	StatusClosed     Status = "closed"
)

type Priority int

const (
	PriorityP0 Priority = 0
	PriorityP1 Priority = 1
	PriorityP2 Priority = 2
	PriorityP3 Priority = 3
	PriorityP4 Priority = 4
)

type IssueType string

const (
	TypeTask IssueType = "task"
	TypeBug  IssueType = "bug"
	TypeEpic IssueType = "epic"
)

type Issue struct {
	ID           string     `json:"id"`
	Title        string     `json:"title"`
	Description  string     `json:"description,omitempty"`
	Type         IssueType  `json:"type"`
	Priority     Priority   `json:"priority"`
	Status       Status     `json:"status"`
	Assignee     string     `json:"assignee,omitempty"`
	Parent       string     `json:"parent,omitempty"`
	DependsOn    []string   `json:"depends_on,omitempty"`
	Tags         []string   `json:"tags,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	ClosedAt     *time.Time `json:"closed_at,omitempty"`
	ClosedReason string     `json:"closed_reason,omitempty"`
}

type IssueEvent struct {
	Type      string          `json:"type"`
	Issue     *Issue          `json:"issue,omitempty"`
	IssueID   string          `json:"issue_id,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
	Timestamp time.Time       `json:"timestamp"`
}

func (i *Issue) Clone() *Issue {
	clone := *i
	if i.DependsOn != nil {
		clone.DependsOn = make([]string, len(i.DependsOn))
		copy(clone.DependsOn, i.DependsOn)
	}
	if i.Tags != nil {
		clone.Tags = make([]string, len(i.Tags))
		copy(clone.Tags, i.Tags)
	}
	return &clone
}

func (i *Issue) HasOpenDeps(issues []*Issue) bool {
	for _, depID := range i.DependsOn {
		for _, issue := range issues {
			if issue.ID == depID && issue.Status != StatusClosed {
				return true
			}
		}
	}
	return false
}
