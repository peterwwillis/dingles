package store

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/types"
)

var (
	ErrIssueNotFound    = fmt.Errorf("issue not found")
	ErrIssueExists      = fmt.Errorf("issue already exists")
	ErrCircularDep      = fmt.Errorf("circular dependency detected")
	ErrInvalidOperation = fmt.Errorf("invalid operation")
)

// JSONLStore keeps issues in an append-only event log (.dingles/events.jsonl)
// that lives on the same branch as the code.
type JSONLStore struct {
	basePath   string
	eventsPath string
	configPath string
	git        *git.Git
	config     *types.Config

	// problems collects integrity findings from the most recent replay:
	// unparseable lines, unknown event types, and issues whose stored hash
	// does not match their content. They are reported through Problems() and
	// surfaced by status/doctor rather than silently dropped.
	problems []string
}

// Problems returns the integrity findings from the most recent replay.
func (s *JSONLStore) Problems() []string {
	return s.problems
}

func (s *JSONLStore) recordProblem(format string, args ...interface{}) {
	s.problems = append(s.problems, fmt.Sprintf(format, args...))
}

func newJSONLStore(basePath string, gitClient *git.Git) (*JSONLStore, error) {
	absPath, err := filepath.Abs(basePath)
	if err != nil {
		return nil, fmt.Errorf("failed to get absolute path: %w", err)
	}

	eventsPath := filepath.Join(absPath, "events.jsonl")
	configPath := filepath.Join(absPath, "config.json")

	s := &JSONLStore{
		basePath:   absPath,
		eventsPath: eventsPath,
		configPath: configPath,
		git:        gitClient,
	}

	if err := os.MkdirAll(absPath, 0755); err != nil {
		return nil, fmt.Errorf("failed to create directory: %w", err)
	}

	if err := s.loadConfig(); err != nil {
		return nil, err
	}

	return s, nil
}

func (s *JSONLStore) EventsPath() string {
	return s.eventsPath
}

func (s *JSONLStore) BasePath() string {
	return s.basePath
}

func (s *JSONLStore) Config() (*types.Config, error) {
	if s.config == nil {
		s.config = types.DefaultConfig()
	}
	return s.config, nil
}

func (s *JSONLStore) SetConfig(cfg *types.Config) error {
	if cfg == nil {
		return fmt.Errorf("config is nil")
	}
	if err := cfg.Normalize(); err != nil {
		return err
	}
	s.config = cfg
	return s.saveConfig()
}

func (s *JSONLStore) loadConfig() error {
	data, err := os.ReadFile(s.configPath)
	if err != nil {
		if os.IsNotExist(err) {
			s.config = types.DefaultConfig()
			return s.saveConfig()
		}
		return fmt.Errorf("failed to read config: %w", err)
	}

	var cfg types.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("failed to parse config: %w", err)
	}
	if err := cfg.Normalize(); err != nil {
		return err
	}

	s.config = &cfg
	return nil
}

func (s *JSONLStore) saveConfig() error {
	if s.config == nil {
		return nil
	}

	data, err := s.config.DocumentedJSON()
	if err != nil {
		return err
	}

	if err := os.WriteFile(s.configPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write config: %w", err)
	}

	return nil
}

// dinglesDir is the repo-relative path of the .dingles directory, which is
// what current-mode commits stage.
func (s *JSONLStore) dinglesDir() string {
	if s.git == nil {
		return ""
	}
	rel, err := filepath.Rel(s.git.RepoPath(), s.basePath)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(rel)
}

// Commit records the event log on the branch the user is working on.
func (s *JSONLStore) Commit(message string) error {
	if s.git == nil {
		return fmt.Errorf("git is not available")
	}
	dir := s.dinglesDir()
	if dir == "" {
		return fmt.Errorf("cannot determine the .dingles path")
	}
	return s.git.Commit(message, []string{dir})
}

// Push sends the current branch to the remote, if there is one.
//
// A failed push means "committed locally, not shared": the commit on the
// working branch is durable, so the error says exactly that.
func (s *JSONLStore) Push() error {
	if s.git == nil {
		return nil
	}
	branch, err := s.git.Branch()
	if err != nil {
		return err
	}
	if err := s.git.PushBranch(branch); err != nil {
		return fmt.Errorf("issue changes are on the local %q branch but not on the remote: %w", branch, err)
	}
	return nil
}

// SyncNotes returns the non-fatal messages automatic fetch/push produced.
// Current storage mode has no automatic fetch, so it never has any.
func (s *JSONLStore) SyncNotes() []string { return nil }

// PrepareWrite is a no-op in current mode: the event log lives in the working
// tree, so there is no storage branch to fetch and nothing is read ahead.
func (s *JSONLStore) PrepareWrite(fetchNow bool) error { return nil }

// PrepareSync is a no-op in current mode: issues live on the working branch,
// whose fetch and merge belong to the user's git workflow. Pushing is still
// explicit (sync/--sync/auto_push).
func (s *JSONLStore) PrepareSync() error { return nil }

// Fetch updates the remote-tracking ref of the working branch in current
// mode. It cannot move the working branch or its tree, so the caller merges
// the fetched changes with git; the outcome says so through WorkingBranch.
func (s *JSONLStore) Fetch() (FetchOutcome, error) {
	if s.git == nil {
		return FetchOutcome{}, fmt.Errorf("git is not available")
	}
	branch, err := s.git.Branch()
	if err != nil {
		return FetchOutcome{}, err
	}
	result, err := s.git.FetchBranch(branch)
	if err != nil {
		return FetchOutcome{}, fmt.Errorf("failed to fetch the %q branch from its remote: %w", branch, err)
	}
	return FetchOutcome{
		Remote:        result.Remote,
		Branch:        branch,
		Fetched:       result.Fetched,
		BranchAbsent:  result.BranchAbsent,
		WorkingBranch: true,
	}, nil
}

// TakePendingFindings returns findings from the most recent writes.
// Current-mode writes append to the event log and report no event findings.
func (s *JSONLStore) TakePendingFindings() []Finding { return nil }

// HasPendingChanges reports issue files on the working branch that are not
// committed yet.
func (s *JSONLStore) HasPendingChanges() (bool, error) {
	if s.git == nil {
		return false, nil
	}
	dir := s.dinglesDir()
	if dir == "" {
		return false, nil
	}
	pending, err := s.git.PendingPaths(dir)
	if err != nil {
		return false, err
	}
	return len(pending) > 0, nil
}

func generateID(title string) string {
	h := sha256.New()
	h.Write([]byte(fmt.Sprintf("%s-%d", title, time.Now().UnixNano())))
	return "ding-" + hex.EncodeToString(h.Sum(nil))[:8]
}

func (s *JSONLStore) CreateIssue(title, description string, issueType types.IssueType, priority types.Priority, assignee, parent string, dependsOn, tags []string, force bool) (*types.Issue, error) {
	id := generateID(title)

	// A reference given at create time is validated like any other write
	// (decision 17), against the tickets this clone can see.
	exists := func(ref string) bool {
		_, err := s.GetIssue(ref)
		return err == nil
	}
	if err := validateReferenceTargets(id, parent, dependsOn, exists, force, allowsDanglingRefs(s.config)); err != nil {
		return nil, err
	}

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
		Version:     1,
	}
	issue.Hash = issue.CalculateHash()

	if err := s.appendEvent("create", issue, nil); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *JSONLStore) GetIssue(id string) (*types.Issue, error) {
	if err := types.ValidateID(id); err != nil {
		return nil, err
	}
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

func (s *JSONLStore) ListIssues() ([]*types.Issue, error) {
	file, err := os.Open(s.eventsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []*types.Issue{}, nil
		}
		return nil, fmt.Errorf("failed to open events file: %w", err)
	}
	defer file.Close()

	return s.replay(file)
}

// replay turns a stream of event lines into the issues they describe. It is
// separate from ListIssues because a merge has to replay an event log it read
// out of a git object, not only the one on disk (see mergeIssuesInto).
func (s *JSONLStore) replay(r io.Reader) ([]*types.Issue, error) {
	issueMap := make(map[string]*types.Issue)
	var events []eventLine
	s.problems = nil

	scanner := bufio.NewScanner(r)
	// Event snapshots can be large (long descriptions and comment threads),
	// so the default 64K line limit is raised.
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}

		var ev types.IssueEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			s.recordProblem("events.jsonl line %d is not valid JSON; the event was ignored", lineNum)
			continue
		}
		if ev.Issue != nil {
			ev.Issue.NormalizeTimes()
		}

		events = append(events, eventLine{
			Type:      ev.Type,
			IssueID:   ev.IssueID,
			Issue:     ev.Issue,
			Data:      ev.Data,
			Timestamp: ev.Timestamp,
			Line:      lineNum,
		})
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to scan events file: %w", err)
	}

	// Replay in timestamp order rather than file order: once a log has been
	// merged, concatenated, or compacted, the physical order of lines is no
	// longer the causal order. SliceStable keeps file order for equal
	// timestamps (a single writer appends with a monotonic clock).
	sort.SliceStable(events, func(i, j int) bool {
		return events[i].Timestamp.Before(events[j].Timestamp)
	})

	for _, ev := range events {
		switch ev.Type {
		case "create", "update":
			if ev.Issue == nil {
				s.recordProblem("events.jsonl line %d: %q event without an issue payload", ev.Line, ev.Type)
				continue
			}
			if ev.Issue.Hash != "" {
				if got := ev.Issue.CalculateHash(); got != ev.Issue.Hash {
					s.recordProblem("events.jsonl line %d: stored hash for %s does not match its content", ev.Line, ev.Issue.ID)
				}
			}
			// The hash is recomputed on load so that a repaired or normalised
			// issue still carries a correct one.
			ev.Issue.Hash = ev.Issue.CalculateHash()
			issueMap[ev.Issue.ID] = ev.Issue
		case "delete":
			if ev.IssueID != "" {
				delete(issueMap, ev.IssueID)
			}
		default:
			s.recordProblem("events.jsonl line %d: unknown event type %q", ev.Line, ev.Type)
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
	Type      string
	IssueID   string
	Issue     *types.Issue
	Data      json.RawMessage
	Timestamp time.Time
	Line      int
}

func (s *JSONLStore) UpdateIssue(id, title, description, assignee, parent string, issueType types.IssueType, priority *types.Priority, dependsOn, tags []string, status *types.Status, force bool) (*types.Issue, error) {
	return s.UpdateIssueWithComment(id, title, description, assignee, parent, issueType, priority, dependsOn, tags, status, "", "", "", force)
}

// UpdateIssueWithComment applies field changes and appends a comment as a
// single atomic write: either both land or neither does.
func (s *JSONLStore) UpdateIssueWithComment(id, title, description, assignee, parent string, issueType types.IssueType, priority *types.Priority, dependsOn, tags []string, status *types.Status, reason, comment, author string, force bool, clears ...ClearField) (*types.Issue, error) {
	issue, err := s.GetIssue(id)
	if err != nil {
		return nil, err
	}

	// Closed is a state, not a lock (decision 21): an edit or a comment on a
	// closed ticket is allowed and leaves the status alone. Reopening is still
	// an explicit --status; nothing here changes the status on its own.
	// References this write changes must resolve (decision 17).
	exists := func(ref string) bool {
		_, err := s.GetIssue(ref)
		return err == nil
	}
	if err := validateUpdatedReferences(issue, parent, dependsOn, exists, force, allowsDanglingRefs(s.config)); err != nil {
		return nil, err
	}
	if dependsOn != nil {
		if err := checkCircularDeps(s.ListIssues, id, dependsOn); err != nil {
			return nil, err
		}
	}

	applyIssueFields(issue, title, description, assignee, parent, issueType, priority, tags, clears)
	applyStatusFields(issue, status, reason)
	if dependsOn != nil {
		issue.DependsOn = dependsOn
	}
	if comment != "" {
		issue.Comments = append(issue.Comments, types.Comment{
			ID:        types.GenerateCommentID(id, comment),
			Author:    author,
			Body:      comment,
			CreatedAt: time.Now().UTC(),
		})
	}
	issue.UpdatedAt = time.Now().UTC()
	issue.Version++
	issue.Hash = issue.CalculateHash()

	if err := s.appendEvent("update", issue, nil); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *JSONLStore) DeleteIssue(id string, force bool) error {
	_, err := s.RemoveIssues([]string{id}, ReferenceOptions{})
	return err
}

// RemoveIssues removes tickets after checking what points at them (decision 22).
// A ticket other tickets depend on, or a parent with children, is refused until
// the caller says what happens to those references.
func (s *JSONLStore) RemoveIssues(ids []string, opts ReferenceOptions) (RemovalOutcome, error) {
	issues, err := s.ListIssues()
	if err != nil {
		return RemovalOutcome{}, err
	}
	return removeIssues(s, issues, ids, RemovalOptions{ReferenceOptions: opts})
}

// rewriteIssue and dropIssue are the write path removeIssues and CompactIssues
// use: current mode records every change as an event, so a rewrite is an update
// event and a removal is a delete event.
func (s *JSONLStore) rewriteIssue(issue *types.Issue) error {
	return s.appendEvent("update", issue, nil)
}

func (s *JSONLStore) dropIssue(id string) error {
	return s.appendEvent("delete", nil, &id)
}

func (s *JSONLStore) ClaimIssue(id, assignee string, force bool) (*types.Issue, error) {
	return s.ClaimIssueWithComment(id, assignee, "", "", force)
}

// ClaimIssueWithComment claims the issue and appends a comment as a single
// atomic write: either both land or neither does.
// AssignIssue sets the holder, or clears it when assignee is empty.
//
// Ownership is the only thing it touches: a closed ticket keeps its status
// (decision 21), and reopening stays an explicit `--status`. force is part of
// the shared mutation signature and is unused here: whether the caller is
// allowed to reassign somebody else's ticket is decided by the ownership guard
// before the write, like every other mutation.
func (s *JSONLStore) AssignIssue(id, assignee string, force bool) (*types.Issue, error) {
	issue, err := s.GetIssue(id)
	if err != nil {
		return nil, err
	}

	issue.Assignee = assignee
	issue.UpdatedAt = time.Now().UTC()
	issue.Version++
	issue.Hash = issue.CalculateHash()

	if err := s.appendEvent("update", issue, nil); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *JSONLStore) ClaimIssueWithComment(id, assignee, comment, author string, force bool) (*types.Issue, error) {
	issue, err := s.GetIssue(id)
	if err != nil {
		return nil, err
	}

	// Closed is a state, not a lock (decision 21): claim is assign-to-self plus
	// update --status in_progress (decision 14), so it moves a closed ticket
	// back to in_progress like any other status transition and clears the close
	// metadata on the way.
	issue.Assignee = assignee
	inProgress := types.StatusInProgress
	applyStatusFields(issue, &inProgress, "")
	if comment != "" {
		issue.Comments = append(issue.Comments, types.Comment{
			ID:        types.GenerateCommentID(id, comment),
			Author:    author,
			Body:      comment,
			CreatedAt: time.Now().UTC(),
		})
	}
	issue.UpdatedAt = time.Now().UTC()
	issue.Version++
	issue.Hash = issue.CalculateHash()

	if err := s.appendEvent("update", issue, nil); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *JSONLStore) GetReadyIssues(filter ReadyFilter) (ReadyReport, error) {
	issues, err := s.ListIssues()
	if err != nil {
		return ReadyReport{}, err
	}

	return buildReadyReport(issues, filter), nil
}

func (s *JSONLStore) GetStats() (IssueStats, error) {
	issues, err := s.ListIssues()
	if err != nil {
		return IssueStats{}, err
	}

	return countIssues(issues), nil
}

func (s *JSONLStore) appendEvent(eventType string, issue *types.Issue, issueID *string) error {
	var ev types.IssueEvent
	ev.Type = eventType
	ev.Timestamp = time.Now().UTC()

	if issue != nil {
		ev.Issue = issue
		ev.Hash = issue.Hash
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

func (s *JSONLStore) AddDependency(childID, parentID string, force bool) error {
	child, err := s.GetIssue(childID)
	if err != nil {
		return err
	}

	exists := func(id string) bool {
		_, err := s.GetIssue(id)
		return err == nil
	}
	if err := validateDependencyTarget(childID, parentID, exists, force, allowsDanglingRefs(s.config)); err != nil {
		return err
	}

	// Adding a dependency the ticket already has is an idempotent no-op.
	if containsID(child.DependsOn, parentID) {
		return nil
	}

	newDeps := append(append([]string{}, child.DependsOn...), parentID)
	if err := checkCircularDeps(s.ListIssues, childID, newDeps); err != nil {
		return err
	}

	child.DependsOn = newDeps
	child.UpdatedAt = time.Now().UTC()
	child.Version++
	child.Hash = child.CalculateHash()

	return s.appendEvent("update", child, nil)
}

func (s *JSONLStore) RemoveDependency(childID, parentID string, force bool) error {
	child, err := s.GetIssue(childID)
	if err != nil {
		return err
	}

	// Removing a dependency that is not there is not an error and not an
	// edit: decision 21's idempotency, so `dep remove` can be re-run safely.
	if !containsID(child.DependsOn, parentID) {
		return nil
	}

	newDeps := make([]string, 0, len(child.DependsOn))
	for _, dep := range child.DependsOn {
		if dep != parentID {
			newDeps = append(newDeps, dep)
		}
	}

	child.DependsOn = newDeps
	child.UpdatedAt = time.Now().UTC()
	child.Version++
	child.Hash = child.CalculateHash()

	return s.appendEvent("update", child, nil)
}

func (s *JSONLStore) AddComment(id, author, body string, force bool) (*types.Issue, error) {
	issue, err := s.GetIssue(id)
	if err != nil {
		return nil, err
	}

	// Comments are append-only context and are allowed on closed issues so
	// post-close lessons can be recorded without reopening the issue.

	cmt := types.Comment{
		ID:        types.GenerateCommentID(id, body),
		Author:    author,
		Body:      body,
		CreatedAt: time.Now().UTC(),
	}
	issue.Comments = append(issue.Comments, cmt)
	issue.UpdatedAt = time.Now().UTC()
	issue.Version++
	issue.Hash = issue.CalculateHash()

	if err := s.appendEvent("update", issue, nil); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *JSONLStore) Compact() error {
	_, err := s.CompactIssues(RemovalOptions{})
	return err
}

// CompactIssues removes closed tickets with the reference discipline delete has
// (decision 23), and reports what it would do instead of doing it on a dry run.
func (s *JSONLStore) CompactIssues(opts RemovalOptions) (RemovalOutcome, error) {
	issues, err := s.ListIssues()
	if err != nil {
		return RemovalOutcome{}, err
	}

	closed := make(map[string]bool)
	for _, issue := range issues {
		if issue.Status == types.StatusClosed {
			closed[issue.ID] = true
		}
	}
	if len(closed) == 0 {
		return RemovalOutcome{}, nil
	}

	plan := planRemoval(issues, closed)
	if err := plan.Check(opts.ReferenceOptions); err != nil {
		return RemovalOutcome{}, err
	}

	outcome, err := plan.apply(opts.ReferenceOptions, opts.DryRun, s.rewriteIssue)
	if err != nil {
		return outcome, err
	}
	outcome.Removed = sortedIDs(closed)
	if opts.DryRun {
		return outcome, nil
	}

	return outcome, s.compactLog(closed)
}

// compactLog rewrites the event log without the events of the closed tickets. It
// runs after the rewrites CompactIssues made for the survivors, so those updates
// survive the rewrite.
func (s *JSONLStore) compactLog(closedIssueIDs map[string]bool) error {
	file, err := os.Open(s.eventsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("failed to open events file: %w", err)
	}
	defer file.Close()

	tmpPath := s.eventsPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	lineNum := 0
	writeLine := func(line string) error {
		if _, err := f.WriteString(line + "\n"); err != nil {
			return fmt.Errorf("failed to write compacted events: %w", err)
		}
		return nil
	}
	for scanner.Scan() {
		lineNum++
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}

		var ev struct {
			Type    string       `json:"type"`
			IssueID string       `json:"issue_id,omitempty"`
			Issue   *types.Issue `json:"issue,omitempty"`
		}

		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			// A line compact cannot parse is kept verbatim rather than
			// discarded: compact must never be the step that destroys evidence
			// of a torn or hand-edited log.
			s.recordProblem("events.jsonl line %d is not valid JSON; compact kept it unchanged", lineNum)
			if err := writeLine(line); err != nil {
				return err
			}
			continue
		}

		if ev.Type == "delete" && ev.IssueID != "" {
			if !closedIssueIDs[ev.IssueID] {
				if err := writeLine(line); err != nil {
					return err
				}
			}
			continue
		}

		if ev.Issue != nil && ev.Issue.ID != "" {
			if !closedIssueIDs[ev.Issue.ID] {
				if err := writeLine(line); err != nil {
					return err
				}
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("failed to scan events file: %w", err)
	}

	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to close temp file: %w", err)
	}

	if err := os.Rename(tmpPath, s.eventsPath); err != nil {
		return fmt.Errorf("failed to replace events file: %w", err)
	}

	return nil
}

// MergeIssues consolidates issues into this store from wherever the other
// storage layout keeps them: the working tree when ref is empty, the .dingles
// tree of ref otherwise (decision 24).
func (s *JSONLStore) MergeIssues(ref string, dryRun bool) (MergeOutcome, error) {
	files, where, err := mergeFiles(s.git, s.basePath, ref)
	if err != nil {
		return MergeOutcome{}, err
	}
	return mergeIssuesInto(s, files, where, dryRun)
}
