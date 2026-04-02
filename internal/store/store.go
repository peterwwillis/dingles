package store

import (
	"path/filepath"

	"peterw.io/dingles/internal/types"
)

type Store interface {
	BasePath() string
	EventsPath() string

	CreateIssue(title, description string, issueType types.IssueType, priority types.Priority, assignee, parent string, dependsOn, tags []string, force bool) (*types.Issue, error)
	GetIssue(id string) (*types.Issue, error)
	ListIssues() ([]*types.Issue, error)
	UpdateIssue(id, title, description, assignee string, status *types.Status, dependsOn []string, force bool) (*types.Issue, error)
	CloseIssue(id, reason string, force bool) (*types.Issue, error)
	DeleteIssue(id string, force bool) error
	ClaimIssue(id, assignee string, force bool) (*types.Issue, error)

	GetReadyIssues() ([]*types.Issue, error)
	GetStats() (total, open, closed int, err error)

	AddDependency(childID, parentID string, force bool) error
	RemoveDependency(childID, parentID string, force bool) error

	Compact() error
	Sync() error

	Config() (*types.Config, error)
	SetConfig(*types.Config) error
}

func New(basePath string, mode types.Mode, git GitOps) (Store, error) {
	absPath, err := filepath.Abs(basePath)
	if err != nil {
		return nil, err
	}

	switch mode {
	case types.ModeBranch:
		return newBranchStore(absPath, git)
	case types.ModeJSONL:
		return newJSONLStore(absPath, git)
	default:
		return newJSONLStore(absPath, git)
	}
}

type GitOps interface {
	Pull(branch string) error
	Push(branch string) error
	HasLocalChanges(branch string) (bool, error)
	Branch() (string, error)
	Fetch(branch string) error
	MergeFrom(branch string) error
}

type GitOpsFunc struct {
	PullFunc            func(branch string) error
	PushFunc            func(branch string) error
	HasLocalChangesFunc func(branch string) (bool, error)
	BranchFunc          func() (string, error)
	FetchFunc           func(branch string) error
	MergeFromFunc       func(branch string) error
}

func (g *GitOpsFunc) Pull(branch string) error {
	if g.PullFunc != nil {
		return g.PullFunc(branch)
	}
	return nil
}

func (g *GitOpsFunc) Push(branch string) error {
	if g.PushFunc != nil {
		return g.PushFunc(branch)
	}
	return nil
}

func (g *GitOpsFunc) HasLocalChanges(branch string) (bool, error) {
	if g.HasLocalChangesFunc != nil {
		return g.HasLocalChangesFunc(branch)
	}
	return false, nil
}

func (g *GitOpsFunc) Branch() (string, error) {
	if g.BranchFunc != nil {
		return g.BranchFunc()
	}
	return "", nil
}

func (g *GitOpsFunc) Fetch(branch string) error {
	if g.FetchFunc != nil {
		return g.FetchFunc(branch)
	}
	return nil
}

func (g *GitOpsFunc) MergeFrom(branch string) error {
	if g.MergeFromFunc != nil {
		return g.MergeFromFunc(branch)
	}
	return nil
}
