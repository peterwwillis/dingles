package store

import (
	"path/filepath"

	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/types"
)

// Store persists issues and keeps their git home up to date.
//
// Two implementations exist, selected by the configured storage mode:
//   - BranchStore: one JSON file per issue, stored on a dedicated branch.
//   - JSONLStore: an append-only event log on the working branch.
type Store interface {
	BasePath() string
	EventsPath() string

	CreateIssue(title, description string, issueType types.IssueType, priority types.Priority, assignee, parent string, dependsOn, tags []string, force bool) (*types.Issue, error)
	GetIssue(id string) (*types.Issue, error)
	ListIssues() ([]*types.Issue, error)
	UpdateIssue(id, title, description, assignee, parent string, issueType types.IssueType, priority *types.Priority, dependsOn, tags []string, status *types.Status, force bool) (*types.Issue, error)
	// UpdateIssueWithComment takes the close reason alongside the status: a
	// ticket that becomes closed in the same write records why, and one that
	// leaves closed drops the reason it no longer has (applyStatusFields).
	// clears names fields to empty, which is otherwise indistinguishable from
	// "unchanged" — see ClearField.
	UpdateIssueWithComment(id, title, description, assignee, parent string, issueType types.IssueType, priority *types.Priority, dependsOn, tags []string, status *types.Status, reason, comment, author string, force bool, clears ...ClearField) (*types.Issue, error)
	// DeleteIssue removes one ticket without declaring any intent about the
	// references pointing at it, so a ticket that others depend on is refused.
	DeleteIssue(id string, force bool) error
	// RemoveIssues removes tickets after checking what points at them: opts is
	// the caller's answer about dependents and children, and the outcome
	// reports what was rewritten or left broken (decision 22).
	RemoveIssues(ids []string, opts ReferenceOptions) (RemovalOutcome, error)
	// AssignIssue sets who holds the issue. An empty assignee unassigns it:
	// unlike UpdateIssueWithComment, where an empty field means "unchanged",
	// this call has one job and therefore no ambiguity to resolve (decision 14).
	AssignIssue(id, assignee string, force bool) (*types.Issue, error)
	ClaimIssue(id, assignee string, force bool) (*types.Issue, error)
	ClaimIssueWithComment(id, assignee, comment, author string, force bool) (*types.Issue, error)

	GetReadyIssues(filter ReadyFilter) (ReadyReport, error)
	GetStats() (IssueStats, error)

	AddDependency(childID, parentID string, force bool) error
	RemoveDependency(childID, parentID string, force bool) error

	AddComment(id, author, body string, force bool) (*types.Issue, error)

	// CompactIssues removes closed tickets with the same reference discipline
	// delete has, and supports a dry run (decision 23).
	CompactIssues(opts RemovalOptions) (RemovalOutcome, error)
	// Compact is CompactIssues with no intent declared: a closed ticket that
	// something still points at is refused.
	Compact() error

	// MergeIssues consolidates issues into this store from the other storage
	// layout: the working tree when ref is empty, that branch's .dingles tree
	// otherwise. It adds what is missing and reports what the two sides
	// disagree about rather than overwriting (decision 24).
	MergeIssues(ref string, dryRun bool) (MergeOutcome, error)

	// Commit records pending issue changes in their git home: the storage
	// branch in branch mode, the working branch in current mode.
	Commit(message string) error
	// Push sends committed issue changes to the remote. It is a no-op when
	// the repository has no remote or nothing has been committed yet.
	Push() error
	// PrepareWrite refreshes the store before a ticket-changing command reads
	// anything from it. Reads never call it: in branch mode this is where the
	// auto_fetch network refresh is allowed, so ownership, version and
	// reference checks run against fresh tickets and the commit lands on the
	// current tip. fetchNow asks for the fetch even when auto_fetch is off
	// (--sync); a failed fetch is a sync note, never an error, because the
	// local write must still succeed.
	PrepareWrite(fetchNow bool) error
	// PrepareSync brings the store up to date with its remote before the
	// commit a sync will push, so the commit lands on the current tip. A
	// failed fetch is a sync note, never an error: the local commit still
	// happens.
	PrepareSync() error
	// Fetch brings the store up to date with its remote on demand, whatever
	// auto_fetch says: the explicit `dingles fetch`.
	Fetch() (FetchOutcome, error)
	// HasPendingChanges reports issue changes that are not committed to
	// their git home yet.
	HasPendingChanges() (bool, error)
	// SyncNotes returns non-fatal messages about automatic fetch/push work,
	// for the caller to print once after the command's own output. Remote
	// failures never fail a command: the local issue change is already
	// stored, and only sharing it did not happen.
	SyncNotes() []string
	// TakePendingFindings returns findings about events of the most recent
	// writes (a commit that restored lost issue files) and clears them. They
	// describe what the command just did rather than a condition Health can see
	// later, so the caller renders them through the usual finding warning after
	// the command's own output.
	TakePendingFindings() []Finding

	Config() (*types.Config, error)
	SetConfig(*types.Config) error

	// Health checks the store's invariants and reports every problem it
	// finds. It is read-only: it never refreshes, commits or rewrites
	// anything, so it is safe to run before a mutating command. An error
	// means the check could not run, not that the store is unhealthy.
	Health() (HealthReport, error)

	// Repair applies the repairs for the findings it can fix and reports what
	// it did. Errors are recorded per result so a caller can render every
	// outcome; the returned error means the repair pass itself could not run.
	// It never pushes.
	Repair(opts RepairOptions) (RepairReport, error)
}

// FetchOutcome reports what an explicit fetch did, so the command can say
// which remote and branch it asked and what changed.
type FetchOutcome struct {
	// Remote is the remote that was used. Empty means the repository has no
	// remote and issue storage stays local.
	Remote string
	// Branch is the branch that was fetched.
	Branch string
	// Fetched reports that the fetch ran and updated the remote-tracking ref.
	Fetched bool
	// BranchAbsent reports that the remote has no such branch yet.
	BranchAbsent bool
	// Moved reports that the local branch was fast-forwarded to the fetched
	// tip. A branch that diverged is left alone, so false is also the answer
	// when there is local work the remote does not have.
	Moved bool
	// WorkingBranch reports current mode: issues live on the working branch,
	// so fetching only updated its remote-tracking ref and the user brings
	// the changes in with git.
	WorkingBranch bool
}

// IssueStats counts issues by lifecycle state. Total is every issue the store
// holds, so the state counts add up to it. The JSON tags are the contract
// `dingles stats --format json` publishes (decisions 28 and 39).
type IssueStats struct {
	Total      int `json:"total"`
	Open       int `json:"open"`
	InProgress int `json:"in_progress"`
	Blocked    int `json:"blocked"`
	Closed     int `json:"closed"`
}

// countIssues tallies the lifecycle states of issues. Both stores share it so
// the two storage modes can never count differently.
func countIssues(issues []*types.Issue) IssueStats {
	stats := IssueStats{Total: len(issues)}
	for _, issue := range issues {
		switch issue.Status {
		case types.StatusClosed:
			stats.Closed++
		case types.StatusBlocked:
			stats.Blocked++
		case types.StatusInProgress:
			stats.InProgress++
		case types.StatusOpen:
			stats.Open++
		}
	}
	return stats
}

// New opens the store for a repository's .dingles directory.
//
// The git client may be nil (as in unit tests), in which case the store works
// purely on the local filesystem and every git-backed operation is a no-op.
func New(basePath string, mode types.Mode, gitClient *git.Git) (Store, error) {
	absPath, err := filepath.Abs(basePath)
	if err != nil {
		return nil, err
	}

	switch mode {
	case types.ModeBranch:
		return newBranchStore(absPath, gitClient)
	default:
		return newJSONLStore(absPath, gitClient)
	}
}
