package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"time"
)

// issueIDPattern is the only shape an issue ID may take. IDs are used to
// build file paths and git ref names, so anything else must be rejected
// before it reaches the filesystem: without this check a value such as
// "../../.git/hooks/pre-commit" would escape the issues directory.
var issueIDPattern = regexp.MustCompile(`^[a-z]+-[0-9a-f]{8}$`)

// ValidateID reports whether id is a well-formed dingles issue ID.
func ValidateID(id string) error {
	if issueIDPattern.MatchString(id) {
		return nil
	}
	return fmt.Errorf("invalid issue ID %q: expected a value like ding-1a2b3c4d", id)
}

type Status string

const (
	StatusOpen       Status = "open"
	StatusInProgress Status = "in_progress"
	StatusBlocked    Status = "blocked"
	StatusClosed     Status = "closed"
)

func (s Status) IsValid() bool {
	switch s {
	case StatusOpen, StatusInProgress, StatusBlocked, StatusClosed:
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

func (t IssueType) IsValid() bool {
	switch t {
	case TypeTask, TypeBug, TypeEpic:
		return true
	default:
		return false
	}
}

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
	Comments     []Comment  `json:"comments,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	ClosedAt     *time.Time `json:"closed_at,omitempty"`
	ClosedReason string     `json:"closed_reason,omitempty"`
	Version      int        `json:"version"`
	Hash         string     `json:"hash"`
}

// NormalizeTimes coerces every timestamp to UTC. JSON (and therefore every
// stored issue) keeps whatever offset it was written with, so two copies of
// the same instant can compare equal while serialising differently. Doing
// this once at the load boundary keeps rendering, hashing, and event ordering
// independent of the writer's timezone.
func (i *Issue) NormalizeTimes() {
	if i == nil {
		return
	}
	i.CreatedAt = i.CreatedAt.UTC()
	i.UpdatedAt = i.UpdatedAt.UTC()
	if i.ClosedAt != nil {
		closed := i.ClosedAt.UTC()
		i.ClosedAt = &closed
	}
	for idx := range i.Comments {
		i.Comments[idx].CreatedAt = i.Comments[idx].CreatedAt.UTC()
	}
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
	if i.Comments != nil {
		clone.Comments = make([]Comment, len(i.Comments))
		copy(clone.Comments, i.Comments)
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
		ID          string    `json:"id"`
		Title       string    `json:"title"`
		Description string    `json:"description"`
		Type        string    `json:"type"`
		Priority    int       `json:"priority"`
		Status      string    `json:"status"`
		Assignee    string    `json:"assignee"`
		Parent      string    `json:"parent"`
		DependsOn   []string  `json:"depends_on"`
		Tags        []string  `json:"tags"`
		Comments    []Comment `json:"comments"`
		Version     int       `json:"version"`
	}

	deps := i.DependsOn
	if deps == nil {
		deps = []string{}
	}
	tags := i.Tags
	if tags == nil {
		tags = []string{}
	}
	comments := i.Comments
	if comments == nil {
		comments = []Comment{}
	}

	sortedDeps := make([]string, len(deps))
	copy(sortedDeps, deps)
	sort.Strings(sortedDeps)

	sortedTags := make([]string, len(tags))
	copy(sortedTags, tags)
	sort.Strings(sortedTags)

	sortedComments := make([]Comment, len(comments))
	copy(sortedComments, comments)
	sort.Slice(sortedComments, func(a, b int) bool {
		return sortedComments[a].ID < sortedComments[b].ID
	})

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
		Comments:    sortedComments,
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

type Comment struct {
	ID        string    `json:"id"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

func GenerateCommentID(issueID, body string) string {
	h := sha256.New()
	h.Write([]byte(fmt.Sprintf("%s-%s-%d", issueID, body, time.Now().UnixNano())))
	return "cmt-" + hex.EncodeToString(h.Sum(nil))[:8]
}
