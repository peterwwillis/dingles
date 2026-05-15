package types

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

type Status string

const (
	StatusOpen       Status = "open"
	StatusInProgress Status = "in_progress"
	StatusClosed     Status = "closed"
)

func (s Status) IsValid() bool {
	switch s {
	case StatusOpen, StatusInProgress, StatusClosed:
		return true
	default:
		return false
	}
}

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
	ID             string     `json:"id"`
	Title          string     `json:"title"`
	Description    string     `json:"description,omitempty"`
	Type           IssueType  `json:"type"`
	Priority       Priority   `json:"priority"`
	Status         Status     `json:"status"`
	Assignee       string     `json:"assignee,omitempty"`
	Parent         string     `json:"parent,omitempty"`
	DependsOn      []string   `json:"depends_on,omitempty"`
	Tags           []string   `json:"tags,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	ClosedAt       *time.Time `json:"closed_at,omitempty"`
	ClosedReason   string     `json:"closed_reason,omitempty"`
	Version        int        `json:"version"`
	Hash           string     `json:"hash"`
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

func (i *Issue) CalculateHash() string {
	type hashIssue struct {
		ID          string   `json:"id"`
		Title       string   `json:"title"`
		Description string   `json:"description"`
		Type        string   `json:"type"`
		Priority    int      `json:"priority"`
		Status      string   `json:"status"`
		Assignee    string   `json:"assignee"`
		Parent      string   `json:"parent"`
		DependsOn   []string `json:"depends_on"`
		Tags        []string `json:"tags"`
		Version     int      `json:"version"`
	}

	deps := i.DependsOn
	if deps == nil {
		deps = []string{}
	}
	tags := i.Tags
	if tags == nil {
		tags = []string{}
	}

	sortedDeps := make([]string, len(deps))
	copy(sortedDeps, deps)
	sort.Strings(sortedDeps)

	sortedTags := make([]string, len(tags))
	copy(sortedTags, tags)
	sort.Strings(sortedTags)

	hi := hashIssue{
		ID:          i.ID,
		Title:       i.Title,
		Description: i.Description,
		Type:        string(i.Type),
		Priority:    int(i.Priority),
		Status:      string(i.Status),
		Assignee:    i.Assignee,
		Parent:      i.Parent,
		DependsOn:   sortedDeps,
		Tags:        sortedTags,
		Version:     i.Version,
	}

	data, _ := json.Marshal(hi)
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h)
}

type IssueEvent struct {
	Type      string          `json:"type"`
	Issue     *Issue          `json:"issue,omitempty"`
	IssueID   string          `json:"issue_id,omitempty"`
	Hash      string          `json:"hash,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
	Timestamp time.Time       `json:"timestamp"`
}

type ConflictError struct {
	IssueID  string
	Reason   string
	Current  *Issue
	Expected int
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("conflict: %s (issue=%s, expected version=%d, current=%d)",
		e.Reason, e.IssueID, e.Expected, e.Current.Version)
}

func IsConflict(err error) bool {
	_, ok := err.(*ConflictError)
	return ok
}

type Mode string

const (
	ModeBranch Mode = "branch"
	ModeJSONL  Mode = "jsonl"
)

type Config struct {
	Mode         Mode   `json:"mode"`
	IssuesBranch string `json:"issues_branch"`
	AutoSync     bool   `json:"auto_sync"`
}
