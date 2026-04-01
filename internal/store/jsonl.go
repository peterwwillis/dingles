package store

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"peterw.io/dingles/internal/types"
)

var (
	ErrIssueNotFound    = errors.New("issue not found")
	ErrIssueExists      = errors.New("issue already exists")
	ErrCircularDep      = errors.New("circular dependency detected")
	ErrInvalidOperation = errors.New("invalid operation")
)

type Store struct {
	basePath   string
	eventsPath string
}

func New(basePath string) (*Store, error) {
	absPath, err := filepath.Abs(basePath)
	if err != nil {
		return nil, fmt.Errorf("failed to get absolute path: %w", err)
	}

	eventsPath := filepath.Join(absPath, "events.jsonl")

	s := &Store{
		basePath:   absPath,
		eventsPath: eventsPath,
	}

	if err := os.MkdirAll(absPath, 0755); err != nil {
		return nil, fmt.Errorf("failed to create directory: %w", err)
	}

	return s, nil
}

func (s *Store) EventsPath() string {
	return s.eventsPath
}

func (s *Store) BasePath() string {
	return s.basePath
}

func generateID(title string) string {
	h := sha256.New()
	h.Write([]byte(fmt.Sprintf("%s-%d", title, time.Now().UnixNano())))
	return "ding-" + hex.EncodeToString(h.Sum(nil))[:8]
}

func (s *Store) CreateIssue(title, description string, issueType types.IssueType, priority types.Priority, assignee, parent string, dependsOn, tags []string) (*types.Issue, error) {
	id := generateID(title)

	now := time.Now().UTC()
	issue := &types.Issue{
		ID:          id,
		Title:       title,
		Description: description,
		Type:        issueType,
		Priority:    priority,
		Status:      types.StatusOpen,
		Assignee:    assignee,
		Parent:      parent,
		DependsOn:   dependsOn,
		Tags:        tags,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := s.appendEvent("create", issue, nil); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *Store) GetIssue(id string) (*types.Issue, error) {
	issues, err := s.ListIssues()
	if err != nil {
		return nil, err
	}

	for _, issue := range issues {
		if issue.ID == id {
			return issue, nil
		}
	}

	return nil, ErrIssueNotFound
}

func (s *Store) ListIssues() ([]*types.Issue, error) {
	file, err := os.Open(s.eventsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []*types.Issue{}, nil
		}
		return nil, fmt.Errorf("failed to open events file: %w", err)
	}
	defer file.Close()

	issueMap := make(map[string]*types.Issue)
	var events []eventLine

	scanner := bufio.NewScanner(file)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}

		var ev struct {
			Type      string          `json:"type"`
			IssueID   string          `json:"issue_id,omitempty"`
			Issue     *types.Issue    `json:"issue,omitempty"`
			Data      json.RawMessage `json:"data,omitempty"`
			Timestamp time.Time       `json:"timestamp"`
		}

		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, fmt.Errorf("failed to parse event at line %d: %w", lineNum, err)
		}

		events = append(events, eventLine{Type: ev.Type, IssueID: ev.IssueID, Issue: ev.Issue, Data: ev.Data})
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to scan events file: %w", err)
	}

	for _, ev := range events {
		switch ev.Type {
		case "create":
			if ev.Issue != nil {
				issueMap[ev.Issue.ID] = ev.Issue
			}
		case "update":
			if ev.Issue != nil {
				issueMap[ev.Issue.ID] = ev.Issue
			}
		case "delete":
			if ev.IssueID != "" {
				delete(issueMap, ev.IssueID)
			}
		}
	}

	result := make([]*types.Issue, 0, len(issueMap))
	for _, issue := range issueMap {
		result = append(result, issue)
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].ID < result[j].ID
		}
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})

	return result, nil
}

type eventLine struct {
	Type    string
	IssueID string
	Issue   *types.Issue
	Data    json.RawMessage
}

func (s *Store) UpdateIssue(id, title, description, assignee string, status *types.Status, dependsOn []string) (*types.Issue, error) {
	issue, err := s.GetIssue(id)
	if err != nil {
		return nil, err
	}

	if title != "" {
		issue.Title = title
	}
	if description != "" {
		issue.Description = description
	}
	if assignee != "" {
		issue.Assignee = assignee
	}
	if status != nil {
		issue.Status = *status
	}
	if dependsOn != nil {
		if err := s.checkCircularDeps(id, dependsOn); err != nil {
			return nil, err
		}
		issue.DependsOn = dependsOn
	}
	issue.UpdatedAt = time.Now().UTC()

	if err := s.appendEvent("update", issue, nil); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *Store) CloseIssue(id, reason string) (*types.Issue, error) {
	issue, err := s.GetIssue(id)
	if err != nil {
		return nil, err
	}

	if issue.Status == types.StatusClosed {
		return nil, fmt.Errorf("%w: issue is already closed", ErrInvalidOperation)
	}

	now := time.Now().UTC()
	issue.Status = types.StatusClosed
	issue.ClosedAt = &now
	issue.ClosedReason = reason
	issue.UpdatedAt = now

	if err := s.appendEvent("update", issue, nil); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *Store) DeleteIssue(id string) error {
	_, err := s.GetIssue(id)
	if err != nil {
		return err
	}

	if err := s.appendEvent("delete", nil, &id); err != nil {
		return err
	}

	return nil
}

func (s *Store) ClaimIssue(id, assignee string) (*types.Issue, error) {
	issue, err := s.GetIssue(id)
	if err != nil {
		return nil, err
	}

	if issue.Status == types.StatusClosed {
		return nil, fmt.Errorf("%w: cannot claim closed issue", ErrInvalidOperation)
	}

	issue.Assignee = assignee
	issue.Status = types.StatusInProgress
	issue.UpdatedAt = time.Now().UTC()

	if err := s.appendEvent("update", issue, nil); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *Store) GetReadyIssues() ([]*types.Issue, error) {
	issues, err := s.ListIssues()
	if err != nil {
		return nil, err
	}

	var ready []*types.Issue
	for _, issue := range issues {
		if issue.Status == types.StatusOpen && !issue.HasOpenDeps(issues) {
			ready = append(ready, issue)
		}
	}

	sort.Slice(ready, func(i, j int) bool {
		if ready[i].Priority != ready[j].Priority {
			return ready[i].Priority < ready[j].Priority
		}
		return ready[i].CreatedAt.Before(ready[j].CreatedAt)
	})

	return ready, nil
}

func (s *Store) GetStats() (total, open, closed int, err error) {
	issues, err := s.ListIssues()
	if err != nil {
		return 0, 0, 0, err
	}

	total = len(issues)
	for _, issue := range issues {
		switch issue.Status {
		case types.StatusClosed:
			closed++
		case types.StatusOpen, types.StatusInProgress:
			open++
		}
	}

	return total, open, closed, nil
}

func (s *Store) appendEvent(eventType string, issue *types.Issue, issueID *string) error {
	var ev types.IssueEvent
	ev.Type = eventType
	ev.Timestamp = time.Now().UTC()

	if issue != nil {
		ev.Issue = issue
	}
	if issueID != nil {
		ev.IssueID = *issueID
	}

	data, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("failed to marshal event: %w", err)
	}

	f, err := os.OpenFile(s.eventsPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("failed to open events file: %w", err)
	}
	defer f.Close()

	if _, err := f.WriteString(string(data) + "\n"); err != nil {
		return fmt.Errorf("failed to write event: %w", err)
	}

	return nil
}

func (s *Store) checkCircularDeps(id string, dependsOn []string) error {
	deps := make(map[string][]string)
	issues, _ := s.ListIssues()
	for _, issue := range issues {
		deps[issue.ID] = issue.DependsOn
	}
	deps[id] = dependsOn

	var visit func(node string, path map[string]bool) bool
	visit = func(node string, path map[string]bool) bool {
		if path[node] {
			return true
		}
		path[node] = true
		for _, dep := range deps[node] {
			if visit(dep, path) {
				return true
			}
		}
		delete(path, node)
		return false
	}

	path := make(map[string]bool)
	if visit(id, path) {
		return ErrCircularDep
	}
	return nil
}

func (s *Store) AddDependency(childID, parentID string) error {
	child, err := s.GetIssue(childID)
	if err != nil {
		return err
	}

	for _, dep := range child.DependsOn {
		if dep == parentID {
			return nil
		}
	}

	newDeps := append(child.DependsOn, parentID)
	if err := s.checkCircularDeps(childID, newDeps); err != nil {
		return err
	}

	child.DependsOn = newDeps
	child.UpdatedAt = time.Now().UTC()

	return s.appendEvent("update", child, nil)
}

func (s *Store) RemoveDependency(childID, parentID string) error {
	child, err := s.GetIssue(childID)
	if err != nil {
		return err
	}

	newDeps := make([]string, 0, len(child.DependsOn))
	for _, dep := range child.DependsOn {
		if dep != parentID {
			newDeps = append(newDeps, dep)
		}
	}

	child.DependsOn = newDeps
	child.UpdatedAt = time.Now().UTC()

	return s.appendEvent("update", child, nil)
}

func (s *Store) Compact() error {
	issues, err := s.ListIssues()
	if err != nil {
		return err
	}

	activeIssues := make(map[string]*types.Issue)
	for _, issue := range issues {
		if issue.Status != types.StatusClosed {
			activeIssues[issue.ID] = issue
		}
	}

	tmpPath := s.eventsPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	defer f.Close()

	for _, issue := range activeIssues {
		ev := types.IssueEvent{
			Type:      "create",
			Issue:     issue,
			Timestamp: issue.CreatedAt,
		}
		data, _ := json.Marshal(ev)
		f.WriteString(string(data) + "\n")
	}

	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to close temp file: %w", err)
	}

	if err := os.Rename(tmpPath, s.eventsPath); err != nil {
		return fmt.Errorf("failed to replace events file: %w", err)
	}

	return nil
}
