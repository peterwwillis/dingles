package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"peterw.io/dingles/internal/types"
)

type BranchStore struct {
	basePath     string
	issuesPath   string
	configPath   string
	git          GitOps
	config       *types.Config
	issuesBranch string
}

func newBranchStore(basePath string, git GitOps) (*BranchStore, error) {
	absPath, err := filepath.Abs(basePath)
	if err != nil {
		return nil, fmt.Errorf("failed to get absolute path: %w", err)
	}

	issuesPath := filepath.Join(absPath, "issues")
	configPath := filepath.Join(absPath, "config.json")

	s := &BranchStore{
		basePath:     absPath,
		issuesPath:   issuesPath,
		configPath:   configPath,
		git:          git,
		issuesBranch: "issues",
	}

	if err := os.MkdirAll(issuesPath, 0755); err != nil {
		return nil, fmt.Errorf("failed to create directory: %w", err)
	}

	if err := s.loadConfig(); err != nil {
		return nil, err
	}

	return s, nil
}

func (s *BranchStore) BasePath() string {
	return s.basePath
}

func (s *BranchStore) EventsPath() string {
	return filepath.Join(s.issuesPath, "events")
}

func (s *BranchStore) Config() (*types.Config, error) {
	if s.config == nil {
		s.config = &types.Config{
			Mode:         types.ModeBranch,
			IssuesBranch: s.issuesBranch,
			AutoSync:     false,
		}
	}
	return s.config, nil
}

func (s *BranchStore) SetConfig(cfg *types.Config) error {
	s.config = cfg
	if cfg.IssuesBranch != "" {
		s.issuesBranch = cfg.IssuesBranch
	}
	return s.saveConfig()
}

func (s *BranchStore) loadConfig() error {
	data, err := os.ReadFile(s.configPath)
	if err != nil {
		if os.IsNotExist(err) {
			s.config = &types.Config{
				Mode:         types.ModeBranch,
				IssuesBranch: s.issuesBranch,
				AutoSync:     false,
			}
			return s.saveConfig()
		}
		return fmt.Errorf("failed to read config: %w", err)
	}

	var cfg types.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("failed to parse config: %w", err)
	}

	s.config = &cfg
	if cfg.IssuesBranch != "" {
		s.issuesBranch = cfg.IssuesBranch
	}
	return nil
}

func (s *BranchStore) saveConfig() error {
	if s.config == nil {
		return nil
	}

	data, err := json.MarshalIndent(s.config, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if err := os.WriteFile(s.configPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write config: %w", err)
	}

	return nil
}

func (s *BranchStore) Sync() error {
	if s.git == nil {
		return nil
	}

	debug("Syncing with issues branch: %s", s.issuesBranch)

	if err := s.git.Pull(s.issuesBranch); err != nil {
		return fmt.Errorf("failed to pull from issues branch (internal storage; do not check it out manually): %w", err)
	}

	return nil
}

// issueHash returns the hex hash portion of a dingles ID, stripping the "ding-" prefix
func issueHash(id string) string {
	if len(id) > 5 && id[:5] == "ding-" {
		return id[5:]
	}
	return id
}

// issuePath returns the file path for an issue ID
func (s *BranchStore) issuePath(id string) string {
	hash := issueHash(id)
	if len(hash) < 2 {
		// Fallback for very short hashes (shouldn't happen in practice)
		return filepath.Join(s.issuesPath, id+".json")
	}
	// Split hash into two parts for directory structure
	mid := len(hash) / 2
	dir1 := hash[:mid]
	dir2 := hash[mid:]
	return filepath.Join(s.issuesPath, dir1, dir2, id+".json")
}

// ensureDir ensures the directory for an issue ID exists
func (s *BranchStore) ensureDir(id string) error {
	hash := issueHash(id)
	if len(hash) < 2 {
		// Fallback for very short hashes
		return os.MkdirAll(s.issuesPath, 0755)
	}
	// Split hash into two parts for directory structure
	mid := len(hash) / 2
	dir1 := hash[:mid]
	dir2 := hash[mid:]
	return os.MkdirAll(filepath.Join(s.issuesPath, dir1, dir2), 0755)
}

func (s *BranchStore) CreateIssue(title, description string, issueType types.IssueType, priority types.Priority, assignee, parent string, dependsOn, tags []string, force bool) (*types.Issue, error) {
	if s.git != nil {
		if err := s.Sync(); err != nil {
			return nil, err
		}
	}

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
		Version:     1,
	}
	issue.Hash = issue.CalculateHash()

	if err := s.ensureDir(id); err != nil {
		return nil, err
	}

	if err := s.writeIssue(issue); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *BranchStore) GetIssue(id string) (*types.Issue, error) {
	path := s.issuePath(id)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrIssueNotFound
		}
		return nil, fmt.Errorf("failed to read issue file: %w", err)
	}

	var issue types.Issue
	if err := json.Unmarshal(data, &issue); err != nil {
		return nil, fmt.Errorf("failed to parse issue file: %w", err)
	}

	return &issue, nil
}

func (s *BranchStore) ListIssues() ([]*types.Issue, error) {
	var issues []*types.Issue

	err := filepath.Walk(s.issuesPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".json") {
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}

		var issue types.Issue
		if err := json.Unmarshal(data, &issue); err != nil {
			return nil
		}

		issues = append(issues, &issue)
		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to list issues: %w", err)
	}

	sort.Slice(issues, func(i, j int) bool {
		if issues[i].CreatedAt.Equal(issues[j].CreatedAt) {
			return issues[i].ID < issues[j].ID
		}
		return issues[i].CreatedAt.After(issues[j].CreatedAt)
	})

	return issues, nil
}

func (s *BranchStore) UpdateIssue(id, title, description, assignee, parent string, issueType types.IssueType, priority *types.Priority, dependsOn []string, force bool) (*types.Issue, error) {
	if s.git != nil {
		if err := s.Sync(); err != nil {
			return nil, err
		}
	}

	issue, err := s.GetIssue(id)
	if err != nil {
		return nil, err
	}

	if !force && issue.Status == types.StatusClosed {
		return nil, &types.ConflictError{
			IssueID:  id,
			Reason:   "cannot modify closed issue",
			Current:  issue,
			Expected: issue.Version,
		}
	}

	applyIssueFields(issue, title, description, assignee, parent, issueType, priority)
	if dependsOn != nil {
		if err := checkCircularDeps(s.ListIssues, id, dependsOn); err != nil {
			return nil, err
		}
		issue.DependsOn = dependsOn
	}
	issue.UpdatedAt = time.Now().UTC()
	issue.Version++
	issue.Hash = issue.CalculateHash()

	if err := s.writeIssue(issue); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *BranchStore) CloseIssue(id, reason string, force bool) (*types.Issue, error) {
	if s.git != nil {
		if err := s.Sync(); err != nil {
			return nil, err
		}
	}

	issue, err := s.GetIssue(id)
	if err != nil {
		return nil, err
	}

	if !force && issue.Status == types.StatusClosed {
		return nil, &types.ConflictError{
			IssueID:  id,
			Reason:   "issue is already closed",
			Current:  issue,
			Expected: issue.Version,
		}
	}

	now := time.Now().UTC()
	issue.Status = types.StatusClosed
	issue.ClosedAt = &now
	issue.ClosedReason = reason
	issue.UpdatedAt = now
	issue.Version++
	issue.Hash = issue.CalculateHash()

	if err := s.writeIssue(issue); err != nil {
		return nil, err
	}

	return issue, nil
}

// ReopenIssue transitions a closed issue back to open, clearing the close
// metadata. It is the lifecycle counterpart of CloseIssue: close is the only
// door into the closed state, reopen is the only door back out.
func (s *BranchStore) ReopenIssue(id string, force bool) (*types.Issue, error) {
	if s.git != nil {
		if err := s.Sync(); err != nil {
			return nil, err
		}
	}

	issue, err := s.GetIssue(id)
	if err != nil {
		return nil, err
	}

	if !force && issue.Status != types.StatusClosed {
		return nil, &types.ConflictError{
			IssueID:  id,
			Reason:   "issue is not closed",
			Current:  issue,
			Expected: issue.Version,
		}
	}

	issue.Status = types.StatusOpen
	issue.ClosedReason = ""
	issue.ClosedAt = nil
	issue.UpdatedAt = time.Now().UTC()
	issue.Version++
	issue.Hash = issue.CalculateHash()

	if err := s.writeIssue(issue); err != nil {
		return nil, err
	}

	return issue, nil
}

// UpdateIssueWithComment applies field changes and appends a comment as a
// single atomic write: either both land or neither does.
func (s *BranchStore) UpdateIssueWithComment(id, title, description, assignee, parent string, issueType types.IssueType, priority *types.Priority, dependsOn []string, comment, author string, force bool) (*types.Issue, error) {
	if s.git != nil {
		if err := s.Sync(); err != nil {
			return nil, err
		}
	}

	issue, err := s.GetIssue(id)
	if err != nil {
		return nil, err
	}

	if !force && issue.Status == types.StatusClosed {
		return nil, &types.ConflictError{
			IssueID:  id,
			Reason:   "cannot modify closed issue",
			Current:  issue,
			Expected: issue.Version,
		}
	}

	if dependsOn != nil {
		if err := checkCircularDeps(s.ListIssues, id, dependsOn); err != nil {
			return nil, err
		}
	}

	applyIssueFields(issue, title, description, assignee, parent, issueType, priority)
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

	if err := s.writeIssue(issue); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *BranchStore) DeleteIssue(id string, force bool) error {
	if s.git != nil {
		if err := s.Sync(); err != nil {
			return err
		}
	}

	_, err := s.GetIssue(id)
	if err != nil {
		return err
	}

	path := s.issuePath(id)
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("failed to delete issue file: %w", err)
	}

	return nil
}

func (s *BranchStore) ClaimIssue(id, assignee string, force bool) (*types.Issue, error) {
	return s.ClaimIssueWithComment(id, assignee, "", "", force)
}

// ClaimIssueWithComment claims the issue and appends a comment as a single
// atomic write: either both land or neither does.
func (s *BranchStore) ClaimIssueWithComment(id, assignee, comment, author string, force bool) (*types.Issue, error) {
	if s.git != nil {
		if err := s.Sync(); err != nil {
			return nil, err
		}
	}

	issue, err := s.GetIssue(id)
	if err != nil {
		return nil, err
	}

	if !force && issue.Status == types.StatusClosed {
		return nil, &types.ConflictError{
			IssueID:  id,
			Reason:   "cannot claim closed issue",
			Current:  issue,
			Expected: issue.Version,
		}
	}

	issue.Assignee = assignee
	issue.Status = types.StatusInProgress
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

	if err := s.writeIssue(issue); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *BranchStore) GetReadyIssues() ([]*types.Issue, error) {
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

func (s *BranchStore) GetStats() (total, open, closed int, err error) {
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

func (s *BranchStore) AddDependency(childID, parentID string, force bool) error {
	if s.git != nil {
		if err := s.Sync(); err != nil {
			return err
		}
	}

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
	if err := checkCircularDeps(s.ListIssues, childID, newDeps); err != nil {
		return err
	}
	child.DependsOn = newDeps
	child.UpdatedAt = time.Now().UTC()
	child.Version++
	child.Hash = child.CalculateHash()

	if err := s.writeIssue(child); err != nil {
		return err
	}

	return nil
}

func (s *BranchStore) RemoveDependency(childID, parentID string, force bool) error {
	if s.git != nil {
		if err := s.Sync(); err != nil {
			return err
		}
	}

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
	child.Version++
	child.Hash = child.CalculateHash()

	if err := s.writeIssue(child); err != nil {
		return err
	}

	return nil
}

func (s *BranchStore) AddComment(id, author, body string, force bool) (*types.Issue, error) {
	if s.git != nil {
		if err := s.Sync(); err != nil {
			return nil, err
		}
	}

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

	if err := s.writeIssue(issue); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *BranchStore) Compact() error {
	issues, err := s.ListIssues()
	if err != nil {
		return err
	}

	for _, issue := range issues {
		if issue.Status == types.StatusClosed {
			path := s.issuePath(issue.ID)
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("failed to remove closed issue %s: %w", issue.ID, err)
			}
		}
	}

	return s.cleanupEmptyDirs()
}

func (s *BranchStore) cleanupEmptyDirs() error {
	for {
		removed := false
		err := filepath.WalkDir(s.issuesPath, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() || path == s.issuesPath {
				return nil
			}
			entries, err := os.ReadDir(path)
			if err != nil {
				return nil
			}
			if len(entries) == 0 {
				if err := os.Remove(path); err == nil {
					removed = true
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		if !removed {
			break
		}
	}
	return nil
}

func (s *BranchStore) MergeFromBranch(sourceBranch string, dryRun bool) (int, int, error) {
	if s.git == nil {
		return 0, 0, fmt.Errorf("git operations not available")
	}

	debug("Starting merge from branch: %s", sourceBranch)

	if err := s.git.Fetch(sourceBranch); err != nil {
		debug("Fetch failed or branch already local: %v", err)
	}

	tmpDir, err := os.MkdirTemp("", "dingles-merge-*")
	if err != nil {
		return 0, 0, fmt.Errorf("failed to create temp directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	tmpIssuesPath := filepath.Join(tmpDir, "issues")
	if err := os.MkdirAll(tmpIssuesPath, 0755); err != nil {
		return 0, 0, fmt.Errorf("failed to create temp issues directory: %w", err)
	}

	args := []string{"-C", s.git.RepoPath(), "checkout", sourceBranch, "--", ".dingles/issues/", ".dingles/config.json"}
	cmd := exec.Command("git", args...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Run(); err != nil {
		return 0, 0, fmt.Errorf("failed to read issue files from source branch: %w", err)
	}

	srcIssuesPath := filepath.Join(s.git.RepoPath(), ".dingles", "issues")
	if _, err := os.Stat(srcIssuesPath); os.IsNotExist(err) {
		return 0, 0, fmt.Errorf("source branch has no issues directory")
	}

	currentIssues, err := s.ListIssues()
	if err != nil {
		return 0, 0, fmt.Errorf("failed to list current issues: %w", err)
	}

	existingHashes := make(map[string]*types.Issue)
	for _, issue := range currentIssues {
		existingHashes[issue.Hash] = issue
	}

	merged := 0
	skipped := 0

	err = filepath.Walk(srcIssuesPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".json") {
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}

		var issue types.Issue
		if err := json.Unmarshal(data, &issue); err != nil {
			return nil
		}

		if existing, ok := existingHashes[issue.Hash]; ok {
			skipped++
			debug("Skipping issue %s (hash already exists, local version: %d, source version: %d)",
				issue.ID, existing.Version, issue.Version)
			return nil
		}

		if dryRun {
			debug("Would merge issue: %s (v%d)", issue.ID, issue.Version)
		} else {
			if err := s.ensureDir(issue.ID); err != nil {
				return err
			}
			if err := s.writeIssue(&issue); err != nil {
				return err
			}
			debug("Merged issue: %s (v%d)", issue.ID, issue.Version)
		}
		merged++
		return nil
	})

	if err != nil {
		return merged, skipped, fmt.Errorf("error walking source issues: %w", err)
	}

	debug("Merge complete: merged=%d, skipped=%d", merged, skipped)
	return merged, skipped, nil
}

func (s *BranchStore) writeIssue(issue *types.Issue) error {
	path := s.issuePath(issue.ID)
	data, err := json.MarshalIndent(issue, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal issue: %w", err)
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("failed to write issue file: %w", err)
	}

	return nil
}

func debug(format string, args ...interface{}) {
}

func generateBranchID(title string) string {
	h := sha256.New()
	h.Write([]byte(fmt.Sprintf("%s-%d", title, time.Now().UnixNano())))
	return "ding-" + hex.EncodeToString(h.Sum(nil))[:8]
}
