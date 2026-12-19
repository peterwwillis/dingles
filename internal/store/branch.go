package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"peterw.io/dingles/internal/audit"
	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/types"
)

// BranchStore keeps one JSON file per issue and stores them on a dedicated
// git branch.
//
// The working tree keeps a copy under .dingles/issues (which is gitignored on
// the working branch) so reads and writes stay plain file operations. Before
// each command the copy is refreshed from the storage branch, and commits are
// written straight to that branch through git plumbing — the storage branch is
// never checked out, so the branch the user works on is never disturbed.
type BranchStore struct {
	basePath     string
	issuesPath   string
	configPath   string
	statePath    string
	git          *git.Git
	config       *types.Config
	issuesBranch string
	refreshed    bool

	// remoteChecked reports that the automatic fetch step has been considered
	// in this process (it ran, or the setting was off), so it is asked once.
	// remoteFetched reports that a fetch actually ran, so a sync or push later
	// in the same command does not repeat it.
	remoteChecked bool
	remoteFetched bool

	// tip is the resolved storage-branch commit, cached per process so one
	// command resolves it once. tipResolved distinguishes "not resolved yet"
	// from "the branch does not exist".
	tip         string
	tipResolved bool

	// trees memoises ls-tree listings by immutable commit SHA for this store's
	// storage directory. Nothing is keyed by a mutable ref name.
	trees map[string]git.Tree

	// view is the shared computed view for this process: the parsed ticket
	// index overlaid with the working copy. listIssuesNoRefresh and Health
	// read it; any write in this process clears it.
	view *storeView

	// freshWorkingCopy is true when the store was opened without an issues
	// directory, i.e. this working copy has never been synced. It lets the
	// first refresh tell "nothing here yet" apart from "the user deleted
	// every issue file locally".
	freshWorkingCopy bool

	// problems collects integrity findings from the most recent scan:
	// unreadable or unparseable issue files. They are reported through
	// Problems() and surfaced by status/doctor instead of being skipped
	// silently, which used to hide corruption from every read command.
	problems []string

	// removedThisRun records the issue files this process deleted on purpose
	// (delete, compact), as repo-relative slash paths. It is folded into
	// state.json so a delete and a later commit in another process agree about
	// what was intended.
	removedThisRun map[string]bool

	// syncNotes collects non-fatal messages about automatic remote work (fetch
	// before a command, push after it). The command itself must never fail
	// because sharing did: the issue change is already stored locally, so the
	// note explains what did not happen and how to retry.
	syncNotes []string

	// pendingFindings holds findings about events of the writes this process
	// performed (a commit that restored lost issue files). They are drained by
	// the CLI after the command's output so a repairing commit never looks
	// clean; they are not current-state conditions Health can observe later.
	pendingFindings []Finding
}

// TakePendingFindings returns and clears the findings produced by writes in
// this process.
func (s *BranchStore) TakePendingFindings() []Finding {
	pending := s.pendingFindings
	s.pendingFindings = nil
	return pending
}

// noteSync records a non-fatal message about automatic remote work.
func (s *BranchStore) noteSync(format string, args ...interface{}) {
	s.syncNotes = append(s.syncNotes, fmt.Sprintf(format, args...))
}

// SyncNotes returns the non-fatal messages automatic fetch/push produced.
// The caller prints them once, after the command's own output.
func (s *BranchStore) SyncNotes() []string {
	return s.syncNotes
}

// Problems returns the integrity findings from the most recent scan.
func (s *BranchStore) Problems() []string {
	return s.problems
}

func (s *BranchStore) recordProblem(format string, args ...interface{}) {
	s.problems = append(s.problems, fmt.Sprintf(format, args...))
}

// branchState records which storage-branch commit the working copy was last
// synced with. Comparing against it is what lets refresh tell "the branch
// changed" apart from "the user has uncommitted work" — including deletions,
// which no content comparison can recover on its own.
type branchState struct {
	SyncedTip string `json:"synced_tip"`

	// RemovedPaths lists issue files this working copy deleted on purpose and
	// has not committed yet, as repo-relative slash paths.
	//
	// Absence from disk is not evidence of intent: `git clean -xdf`, a failed
	// write, a crash between refresh and commit and an interrupted clone all
	// leave a file missing exactly the way a deliberate delete does. A command
	// that means to remove a ticket records it here, so Commit can restore
	// everything else the working copy is merely missing instead of deleting it
	// from the branch.
	RemovedPaths []string `json:"removed_paths,omitempty"`
}

func newBranchStore(basePath string, gitClient *git.Git) (*BranchStore, error) {
	absPath, err := filepath.Abs(basePath)
	if err != nil {
		return nil, fmt.Errorf("failed to get absolute path: %w", err)
	}

	s := &BranchStore{
		basePath:       absPath,
		issuesPath:     filepath.Join(absPath, "issues"),
		configPath:     filepath.Join(absPath, "config.json"),
		statePath:      filepath.Join(absPath, "state.json"),
		git:            gitClient,
		issuesBranch:   types.DefaultIssuesBranch,
		removedThisRun: map[string]bool{},
	}

	if _, err := os.Stat(s.issuesPath); os.IsNotExist(err) {
		s.freshWorkingCopy = true
	}
	if err := os.MkdirAll(s.issuesPath, 0755); err != nil {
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
		cfg := types.DefaultConfig()
		cfg.StorageMode = types.ModeBranch
		s.config = cfg
	}
	return s.config, nil
}

func (s *BranchStore) SetConfig(cfg *types.Config) error {
	if cfg == nil {
		return fmt.Errorf("config is nil")
	}
	if err := cfg.Normalize(); err != nil {
		return err
	}
	s.config = cfg
	s.issuesBranch = cfg.IssuesBranch
	return s.saveConfig()
}

func (s *BranchStore) loadConfig() error {
	data, err := os.ReadFile(s.configPath)
	if err != nil {
		if os.IsNotExist(err) {
			// A config created here is written by DocumentedJSON, so it is
			// already the current schema: saying otherwise would make the
			// health checks report a file that does not exist yet.
			s.config = &types.Config{
				SchemaVersion: types.CurrentSchemaVersion,
				StorageMode:   types.ModeBranch,
				IssuesBranch:  s.issuesBranch,
			}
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
	s.issuesBranch = cfg.IssuesBranch
	return nil
}

func (s *BranchStore) saveConfig() error {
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

// loadState reads state.json, returning a zero value when it is missing or
// unreadable: it is sync bookkeeping, never the source of truth for issues.
func (s *BranchStore) loadState() branchState {
	data, err := os.ReadFile(s.statePath)
	if err != nil {
		return branchState{}
	}
	var st branchState
	if err := json.Unmarshal(data, &st); err != nil {
		return branchState{}
	}
	return st
}

func (s *BranchStore) writeState(st branchState) {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		debug("failed to encode sync state: %v", err)
		return
	}
	if err := os.WriteFile(s.statePath, append(data, '\n'), 0644); err != nil {
		debug("failed to write sync state: %v", err)
	}
}

// loadSyncedTip returns the storage-branch commit recorded by the last
// refresh, or "" when the working copy has never been synced.
func (s *BranchStore) loadSyncedTip() string {
	return s.loadState().SyncedTip
}

// saveSyncedTip records the storage-branch commit the working copy matches.
// It is a cache, so failures must never fail a command.
func (s *BranchStore) saveSyncedTip(tip string) {
	st := s.loadState()
	st.SyncedTip = tip
	s.writeState(st)
}

// noteRemoved records that this working copy deleted an issue file on purpose,
// so the next commit may remove it from the storage branch.
func (s *BranchStore) noteRemoved(relPath string) {
	if relPath == "" {
		return
	}
	st := s.loadState()
	for _, recorded := range st.RemovedPaths {
		if recorded == relPath {
			return
		}
	}
	st.RemovedPaths = append(st.RemovedPaths, relPath)
	sort.Strings(st.RemovedPaths)
	s.writeState(st)
}

// pendingRemovals is the set of files whose absence is intended.
func (s *BranchStore) pendingRemovals() map[string]bool {
	set := map[string]bool{}
	for _, recorded := range s.loadState().RemovedPaths {
		set[recorded] = true
	}
	return set
}

// clearRemovals retires the removal ledger once a commit has recorded it.
func (s *BranchStore) clearRemovals() {
	st := s.loadState()
	if len(st.RemovedPaths) == 0 {
		return
	}
	st.RemovedPaths = nil
	s.writeState(st)
}

// storageDir is the repo-relative directory holding the issue files, e.g.
// ".dingles/issues". It is empty when git is unavailable.
func (s *BranchStore) storageDir() string {
	if s.git == nil {
		return ""
	}
	rel, err := filepath.Rel(s.git.RepoPath(), s.issuesPath)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(rel)
}

// storageTip resolves the storage-branch commit once per process. An empty
// string with a nil error means the branch does not exist yet.
func (s *BranchStore) storageTip() (string, error) {
	if s.tipResolved {
		return s.tip, nil
	}
	if s.git == nil {
		return "", nil
	}
	tip, err := s.git.ResolveCommit("refs/heads/" + s.issuesBranch)
	if errors.Is(err, git.ErrRefNotFound) {
		s.tip, s.tipResolved = "", true
		return "", nil
	}
	if err != nil {
		return "", err
	}
	s.tip, s.tipResolved = tip, true
	return tip, nil
}

// invalidateTip forgets the cached branch tip after anything that can move it
// (commit, fetch, fast-forward, repair).
func (s *BranchStore) invalidateTip() {
	s.tip = ""
	s.tipResolved = false
}

// treeOf returns the blob addresses under the storage directory at commit.
// The listing is memoised by immutable commit SHA, so one command that looks
// at the same commit several times runs ls-tree once.
func (s *BranchStore) treeOf(commit string) (git.Tree, error) {
	if commit == "" {
		return git.Tree{}, nil
	}
	if s.trees == nil {
		s.trees = map[string]git.Tree{}
	}
	if tree, ok := s.trees[commit]; ok {
		return tree, nil
	}
	tree, err := s.git.TreeOf(commit, s.storageDir())
	if err != nil {
		return nil, err
	}
	s.trees[commit] = tree
	return tree, nil
}

// localIssuePaths lists the repo-relative paths of the issue files in the
// working copy: the .json files a scan of the store reads. It never reads file
// content, so callers compare by content address instead.
func (s *BranchStore) localIssuePaths() ([]string, error) {
	var paths []string
	err := filepath.Walk(s.issuesPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".json") {
			return nil
		}
		rel, err := filepath.Rel(s.git.RepoPath(), path)
		if err != nil {
			return err
		}
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to read issue files: %w", err)
	}
	sort.Strings(paths)
	return paths, nil
}

// refresh brings the working copy of the issue files up to date with the
// storage branch before a command runs. It is a no-op for stores without git
// and runs at most once per store.
//
// The storage branch is the source of truth for files that were not touched
// locally. A file whose content differs from both the branch and its previous
// state holds uncommitted local work, so it is always kept: a command never
// silently discards an issue edit.
//
// Reads call it without the fetch: they use what this clone already holds and
// never touch the network. A ticket-changing command passes withFetch, which
// runs the auto_fetch refresh first when it is enabled (see ensureRemote).
func (s *BranchStore) refresh(withFetch bool) error {
	if withFetch {
		if err := s.ensureRemote(false); err != nil {
			return err
		}
	}
	if s.refreshed {
		return nil
	}
	if s.git == nil {
		s.refreshed = true
		return nil
	}
	dir := s.storageDir()
	if dir == "" {
		s.refreshed = true
		return nil
	}

	tip, err := s.storageTip()
	if err != nil {
		return err
	}

	// The branch is still at the tip the working copy was last synced with.
	// Refresh only applies new branch content, so the same tip has nothing to
	// do and no tree or blob needs to be read.
	if tip != "" && !s.freshWorkingCopy && tip == s.loadSyncedTip() {
		s.refreshed = true
		return nil
	}

	// The baseline for spotting uncommitted local edits: the branch content
	// the working copy was last synced with. A working copy that has never
	// been synced has no baseline, so everything the branch holds is new.
	var baseline git.Tree
	if !s.freshWorkingCopy {
		if synced := s.loadSyncedTip(); synced != "" {
			files, err := s.treeOf(synced)
			if err != nil && !errors.Is(err, git.ErrRefNotFound) {
				return err
			}
			if err == nil {
				baseline = files
			}
		} else if files, err := s.treeOf(tip); err != nil {
			// No recorded tip yet (first run after an upgrade): fall back to
			// the branch so existing local files are not mistaken for new.
			return err
		} else if tip != "" {
			baseline = files
		}
	}
	previousExists := baseline != nil

	current := git.Tree{}
	currentExists := tip != ""
	if currentExists {
		current, err = s.treeOf(tip)
		if err != nil {
			return err
		}
	}
	if !currentExists {
		// A fresh clone has no local storage branch yet; the already-fetched
		// remote-tracking ref is enough to populate the working copy without
		// any network access.
		remoteRef, refErr := s.git.RemoteTrackingRef(s.issuesBranch)
		if refErr != nil {
			return refErr
		}
		if remoteRef == "" {
			s.refreshed = true
			return nil
		}
		remoteTip, tipErr := s.git.ResolveCommit(remoteRef)
		if errors.Is(tipErr, git.ErrRefNotFound) {
			s.refreshed = true
			return nil
		}
		if tipErr != nil {
			return tipErr
		}
		current, err = s.treeOf(remoteTip)
		if err != nil {
			return err
		}
		currentExists = true
		if !previousExists {
			// Materialise the local branch at the fetched tip, so a later
			// commit continues that history instead of starting an orphan
			// branch that could never be pushed.
			if _, err := s.git.FastForwardBranch(s.issuesBranch); err != nil {
				return err
			}
			s.invalidateTip()
			tip, err = s.storageTip()
			if err != nil {
				return err
			}
		}
	}
	if !currentExists {
		s.refreshed = true
		return nil
	}

	changed, err := s.applySnapshot(baseline, current)
	if err != nil {
		return err
	}
	if changed > 0 {
		// A refresh that wrote files is how a thin working copy gets
		// repopulated (or how a fresh clone appears). Worth a log line: the
		// incident's root cause was a cache that lost files while nothing
		// recorded the moment it happened.
		s.recordAudit("refresh", fmt.Sprintf("updated %s from the %q branch",
			pluralCount(changed, "issue file"), s.issuesBranch))
	}

	if tip != "" {
		s.saveSyncedTip(tip)
	}

	s.invalidateView()
	s.freshWorkingCopy = false
	s.refreshed = true
	return nil
}

// ensureRemote runs the network fetch step at most once per process.
//
// With force false it runs only when auto_fetch is enabled, which is what a
// ticket-changing command asks for. force is what an explicit fetch or a sync
// asks for, whatever the setting. A failed fetch is recorded as a sync note
// and never returned as an error: the local copy is intact and the command
// must still work offline. An error return means only that the store could
// not read its own configuration or move its own ref.
//
// A fetch that moves the branch makes an already-applied refresh stale, so the
// next refresh (this call's caller or a later one) reapplies the branch
// content to the working copy.
func (s *BranchStore) ensureRemote(force bool) error {
	if s.remoteFetched {
		return nil
	}
	if !force && s.remoteChecked {
		return nil
	}
	if s.git == nil || s.storageDir() == "" {
		s.remoteChecked = true
		return nil
	}
	if !force {
		cfg, err := s.Config()
		if err != nil {
			return err
		}
		if !cfg.AutoFetch {
			s.remoteChecked = true
			return nil
		}
	}
	s.remoteChecked = true
	s.remoteFetched = true

	result, err := s.git.FetchBranch(s.issuesBranch)
	if err != nil {
		// A remote that cannot be read must not fail a local command: the
		// local copy is intact and the issue change is unaffected. Say it
		// once (the fetch runs at most once per process) and carry on. This
		// is the difference between "no remote" (silent, fine) and "remote
		// misconfigured or unreachable" (actionable).
		s.noteSync("could not refresh the %q branch from its remote: %v", s.issuesBranch, err)
		s.noteSync("continuing with the local copy; issue changes on this machine are unaffected")
		return nil
	}
	if result.Fetched {
		moved, err := s.git.FastForwardBranch(s.issuesBranch)
		if err != nil {
			return err
		}
		if moved {
			s.invalidateTip()
			s.refreshed = false
		}
	}
	return nil
}

// PrepareWrite puts the store in the state a ticket-changing command needs
// before it reads a ticket: the auto_fetch refresh when enabled, or an
// explicit fetch when fetchNow says the command will push (--sync). Reads
// never call it.
func (s *BranchStore) PrepareWrite(fetchNow bool) error {
	if fetchNow {
		if err := s.ensureRemote(true); err != nil {
			return err
		}
		return s.refresh(false)
	}
	return s.refresh(true)
}

// PrepareSync fetches and fast-forwards the storage branch before the commit
// a sync will push, so the commit lands on the current tip. A fetch failure
// stays a sync note and the local commit still happens.
func (s *BranchStore) PrepareSync() error {
	if err := s.ensureRemote(true); err != nil {
		return err
	}
	return s.refresh(false)
}

// Fetch brings the working copy up to date with the remote storage branch on
// demand, whatever auto_fetch says. Unlike the automatic fetch, a failure is
// returned as an error: the caller asked for exactly this network work.
func (s *BranchStore) Fetch() (FetchOutcome, error) {
	if s.git == nil {
		return FetchOutcome{}, fmt.Errorf("git is not available")
	}
	if s.storageDir() == "" {
		return FetchOutcome{}, fmt.Errorf("cannot determine the .dingles path")
	}
	if _, err := s.Config(); err != nil {
		return FetchOutcome{}, err
	}

	result, err := s.git.FetchBranch(s.issuesBranch)
	if err != nil {
		return FetchOutcome{}, fmt.Errorf("failed to fetch the %q branch from its remote: %w", s.issuesBranch, err)
	}
	s.remoteChecked = true
	s.remoteFetched = true

	outcome := FetchOutcome{
		Remote:       result.Remote,
		Branch:       s.issuesBranch,
		Fetched:      result.Fetched,
		BranchAbsent: result.BranchAbsent,
	}
	if result.Fetched {
		moved, err := s.git.FastForwardBranch(s.issuesBranch)
		if err != nil {
			return outcome, err
		}
		outcome.Moved = moved
		if moved {
			s.invalidateTip()
			s.refreshed = false
		}
	}
	if err := s.refresh(false); err != nil {
		return outcome, err
	}
	return outcome, nil
}

// applySnapshot writes the branch contents into the working copy. baseline is
// the tree the working copy was last synced with (nil when unknown);
// branchFiles is the tree of the branch tip being applied.
//
// The comparison is by content address: local files are hashed once, and only
// the blobs actually being written are fetched from git, in one call.
//
// Only files that match the baseline are updated, and only files the branch
// never had are created: anything else is uncommitted local work (an edit or a
// deletion) and is preserved.
//
// It returns how many files it wrote or removed, which is zero on the common
// path where the working copy already matches the branch.
func (s *BranchStore) applySnapshot(baseline, branchFiles git.Tree) (int, error) {
	// Hash every local file the trees mention, so unchanged files cost one hash
	// and no read of their content.
	candidateSet := make(map[string]bool, len(branchFiles)+len(baseline))
	for relPath := range branchFiles {
		candidateSet[relPath] = true
	}
	for relPath := range baseline {
		candidateSet[relPath] = true
	}
	candidates := make([]string, 0, len(candidateSet))
	for relPath := range candidateSet {
		candidates = append(candidates, relPath)
	}
	sort.Strings(candidates)
	local, err := s.git.HashFiles(candidates)
	if err != nil {
		return 0, err
	}

	type pendingWrite struct {
		relPath string
		sha     string
	}
	var pending []pendingWrite
	var removals []string

	for relPath, want := range branchFiles {
		have, exists := local[relPath]
		if !exists {
			// A file the branch already had and the working copy lost holds a
			// local deletion that has not been committed yet: keep it deleted.
			if _, knownToBranch := baseline[relPath]; knownToBranch {
				continue
			}
			pending = append(pending, pendingWrite{relPath: relPath, sha: want})
			continue
		}
		if have == want {
			continue
		}
		// Local edits that the branch does not have stay untouched: the file
		// differs from the baseline, not just from the new tip.
		if baseSha, known := baseline[relPath]; !known || have != baseSha {
			continue
		}
		pending = append(pending, pendingWrite{relPath: relPath, sha: want})
	}

	for relPath, was := range baseline {
		if _, stillThere := branchFiles[relPath]; stillThere {
			continue
		}
		have, exists := local[relPath]
		if !exists || have != was {
			continue
		}
		removals = append(removals, relPath)
	}

	if len(pending) == 0 && len(removals) == 0 {
		return 0, nil
	}

	// Fetch only the content being written, in one cat-file call.
	shas := make([]string, 0, len(pending))
	seen := make(map[string]bool, len(pending))
	for _, w := range pending {
		if seen[w.sha] {
			continue
		}
		seen[w.sha] = true
		shas = append(shas, w.sha)
	}
	blobs, err := s.git.Blobs(shas)
	if err != nil {
		return 0, err
	}

	changed := 0
	for _, w := range pending {
		data, ok := blobs[w.sha]
		if !ok {
			continue
		}
		localPath := filepath.Join(s.git.RepoPath(), filepath.FromSlash(w.relPath))
		if err := writeFileAll(localPath, data); err != nil {
			return changed, err
		}
		changed++
	}
	for _, relPath := range removals {
		localPath := filepath.Join(s.git.RepoPath(), filepath.FromSlash(relPath))
		if err := os.Remove(localPath); err != nil && !os.IsNotExist(err) {
			return changed, fmt.Errorf("failed to remove %s: %w", localPath, err)
		}
		changed++
	}

	return changed, nil
}

func writeFileAll(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("failed to create directory for %s: %w", path, err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return nil
}

// Commit records the working copy of the issue files on the storage branch.
//
// The working copy is repaired from the branch first: a file the branch has and
// the working copy lost is written back, unless this run removed it. Committing
// a working copy that is merely incomplete would otherwise delete the missing
// tickets from the branch — the branch is the only complete copy, so it wins.
//
// Two further guards make the dangerous direction visible and reversible, since
// the incident's commit said only `create issue ...` while deleting 92 tickets:
// the message carries how many issue files the commit adds and removes, and a
// commit that removes any keeps the tip it shrinks as refs/dingles/backup/...
// so the tickets survive even after the branch was pushed.
func (s *BranchStore) Commit(message string) error {
	if s.git == nil {
		return fmt.Errorf("git is not available")
	}
	dir := s.storageDir()
	if dir == "" {
		return fmt.Errorf("cannot determine the issue storage path")
	}

	// The branch as it is now: the base for the delta and for the backup ref.
	// Nothing is stored yet on a fresh repository, where there is no delta to
	// report and no history to keep. The before-state is a tree: only paths
	// and blob addresses, never file content.
	tip, err := s.storageTip()
	if err != nil {
		return err
	}
	before := git.Tree{}
	if tip != "" {
		before, err = s.treeOf(tip)
		if err != nil && !errors.Is(err, git.ErrRefNotFound) {
			return err
		}
		if err != nil {
			before = git.Tree{}
		}
	}

	restored, err := s.restoreMissingFromBranch()
	if err != nil {
		return err
	}
	if len(restored) > 0 {
		s.pendingFindings = append(s.pendingFindings, Finding{
			Code:     FindingIncompleteWorkingCopy,
			Severity: SeverityWarning,
			Message: fmt.Sprintf("restored %s the working copy had lost from the %q branch; committing the working copy as it was would have deleted them",
				pluralCount(len(restored), "issue file"), s.issuesBranch),
			Repair: "confirm the working copy matches the branch with `dingles status`",
		})
	}
	if _, err := os.Stat(s.issuesPath); os.IsNotExist(err) {
		return nil
	}

	localPaths, err := s.localIssuePaths()
	if err != nil {
		return err
	}
	added, removed := countIssueDelta(before, localPaths)

	backupRef, err := s.preserveShrinkingTip(removed)
	if err != nil {
		return err
	}
	message = describeCommit(message, added, removed, len(restored), backupRef)

	if err := s.git.CommitToBranch(s.issuesBranch, message, []string{dir}); err != nil {
		return err
	}
	s.clearRemovals()
	s.invalidateTip()
	s.invalidateView()
	if tip, err := s.storageTip(); err == nil && tip != "" {
		s.saveSyncedTip(tip)
	}
	s.recordAudit("commit", commitAuditDetail(added, removed, len(restored), backupRef))
	return nil
}

// preserveShrinkingTip keeps the storage-branch tip this commit is about to
// shrink, so removing tickets stays undoable after the branch was pushed.
//
// removed is how many issue files the commit takes off the branch; zero means
// the commit only adds, which needs no way back. A commit that removes tickets
// but cannot record where they were is refused outright: the storage branch is
// the only complete copy, so a removal must never be the last word.
func (s *BranchStore) preserveShrinkingTip(removed int) (string, error) {
	if removed == 0 {
		return "", nil
	}
	tip, err := s.git.ResolveCommit("refs/heads/" + s.issuesBranch)
	if err != nil {
		// Nothing has ever been stored there: there is no tip to keep.
		return "", nil
	}
	ref, err := s.git.BackupRef(s.issuesBranch, tip)
	if err != nil {
		return "", fmt.Errorf("refusing to remove issue files from %q without a way back: %w",
			s.issuesBranch, err)
	}
	return ref, nil
}

// countIssueDelta counts the issue files a commit adds to and removes from the
// storage branch. A file whose content changed counts as neither: the point of
// the numbers is to make additions and deletions visible, which is the shape of
// the data-loss incident. before is the branch tree; local is the working-copy
// file paths.
func countIssueDelta(before git.Tree, local []string) (added, removed int) {
	inLocal := make(map[string]bool, len(local))
	for _, relPath := range local {
		inLocal[relPath] = true
		if _, ok := before[relPath]; !ok {
			added++
		}
	}
	for relPath := range before {
		if !inLocal[relPath] {
			removed++
		}
	}
	return added, removed
}

// describeCommit appends what the commit actually does to the storage branch.
//
// The message a command passes in names the command that asked for the commit,
// which is how `create issue ding-da756679` once deleted 92 tickets without
// saying so. The delta is not decoration: it is the only part of the history
// that describes a deletion.
func describeCommit(message string, added, removed, restored int, backupRef string) string {
	var b strings.Builder
	b.WriteString(message)
	fmt.Fprintf(&b, "\n\nissue files: added %d, removed %d", added, removed)
	if restored > 0 {
		fmt.Fprintf(&b, "\nrestored %s the working copy had lost", pluralCount(restored, "issue file"))
	}
	if backupRef != "" {
		fmt.Fprintf(&b, "\nprevious tip kept as %s", backupRef)
	}
	return b.String()
}

// commitAuditDetail is the one-line detail the audit log records for a commit.
func commitAuditDetail(added, removed, restored int, backupRef string) string {
	detail := fmt.Sprintf("added %d, removed %d", added, removed)
	if restored > 0 {
		detail += fmt.Sprintf(", restored %d lost from the working copy", restored)
	}
	if backupRef != "" {
		detail += ", previous tip kept as " + backupRef
	}
	return detail
}

// recordAudit appends one line to the repository's dingles audit log.
//
// Branch mode keeps no event log, so nothing used to record that a command ran
// at all: after the incident the branch showed the damage and the working copy
// could not even say when it had thinned. The log lives in the git directory
// (see internal/audit), and a failure to write it never fails the command — it
// explains the store, it is not the store.
func (s *BranchStore) recordAudit(event, detail string) {
	if s.git == nil {
		return
	}
	if cfg, err := s.Config(); err == nil && cfg.DisableAuditLog {
		return
	}
	gitDir, err := s.git.GitDir()
	if err != nil {
		debug("audit log unavailable: %v", err)
		return
	}
	entry := audit.Entry{
		Dir:    s.basePath,
		Event:  event,
		Detail: detail,
	}
	if err := audit.Append(gitDir, entry); err != nil {
		debug("failed to append to the audit log: %v", err)
	}
}

// restoreMissingFromBranch puts back issue files that the storage branch holds
// and the working copy does not, skipping the files this working copy removed on
// purpose. It returns the repo-relative paths it restored, sorted.
//
// It is what makes a commit safe when the working copy is incomplete: the
// commit's tree is built from the working copy alone, so every ticket the copy
// is missing is deleted from the branch. Only the removal ledger can say a
// deletion was intended, so everything else is restored — the branch is the
// only complete copy.
func (s *BranchStore) restoreMissingFromBranch() ([]string, error) {
	if s.git == nil {
		return nil, nil
	}
	if s.storageDir() == "" {
		return nil, nil
	}
	tip, err := s.storageTip()
	if err != nil {
		return nil, err
	}
	if tip == "" {
		return nil, nil
	}
	files, err := s.treeOf(tip)
	if err != nil {
		if errors.Is(err, git.ErrRefNotFound) {
			return nil, nil
		}
		return nil, err
	}

	removed := s.pendingRemovals()
	var missing []string
	shas := make([]string, 0)
	seen := make(map[string]bool)
	for relPath, sha := range files {
		if removed[relPath] {
			continue
		}
		local := filepath.Join(s.git.RepoPath(), filepath.FromSlash(relPath))
		if _, statErr := os.Stat(local); statErr == nil || !os.IsNotExist(statErr) {
			continue
		}
		missing = append(missing, relPath)
		if !seen[sha] {
			seen[sha] = true
			shas = append(shas, sha)
		}
	}
	if len(missing) == 0 {
		return nil, nil
	}

	// Fetch only the blobs being restored, in one cat-file call.
	blobs, err := s.git.Blobs(shas)
	if err != nil {
		return nil, err
	}
	var restored []string
	for _, relPath := range missing {
		data, ok := blobs[files[relPath]]
		if !ok {
			continue
		}
		local := filepath.Join(s.git.RepoPath(), filepath.FromSlash(relPath))
		if err := writeFileAll(local, data); err != nil {
			return restored, fmt.Errorf("failed to restore %s from %q: %w", relPath, s.issuesBranch, err)
		}
		restored = append(restored, relPath)
	}
	sort.Strings(restored)
	if len(restored) > 0 {
		s.invalidateView()
	}
	return restored, nil
}

// missingFromWorkingCopy lists issue files the storage branch holds and the
// working copy lacks, excluding the files this working copy removed on purpose.
// A non-empty result means the next commit would delete those tickets from the
// branch if they were not restored first.
//
// The removal ledger is what tells a lost file from a deleted one: without it,
// `dingles delete` followed by `status` would report the ticket it just deleted
// as the dangerous direction. A pending delete is reported by
// FindingPendingChanges instead — it is uncommitted work, not data loss.
func (s *BranchStore) missingFromWorkingCopy() ([]string, error) {
	if s.git == nil {
		return nil, nil
	}
	if s.storageDir() == "" {
		return nil, nil
	}
	tip, err := s.storageTip()
	if err != nil {
		return nil, err
	}
	if tip == "" {
		return nil, nil
	}
	// Only the names are needed: whether a file is missing is a stat per path,
	// never a blob read.
	files, err := s.treeOf(tip)
	if err != nil {
		if errors.Is(err, git.ErrRefNotFound) {
			return nil, nil
		}
		return nil, err
	}
	removed := s.pendingRemovals()
	missing := make([]string, 0, len(files))
	for relPath := range files {
		if removed[relPath] {
			continue
		}
		local := filepath.Join(s.git.RepoPath(), filepath.FromSlash(relPath))
		if _, statErr := os.Stat(local); os.IsNotExist(statErr) {
			missing = append(missing, relPath)
		}
	}
	sort.Strings(missing)
	return missing, nil
}

// Push sends the storage branch to the remote, if there is one.
//
// A failed push is reported as "stored locally, not shared" because that is
// what happened: the commit on the storage branch is durable, and only the
// sharing step failed.
func (s *BranchStore) Push() error {
	if s.git == nil {
		return nil
	}
	// A push from a clone that is behind the remote is rejected, so bring the
	// branch up to date first; the fetch is skipped when this process already
	// fetched (a write's auto_fetch, or an explicit fetch). A fetch that fails
	// stays a sync note, and the push below reports its own failure with the
	// local commit safe.
	if err := s.ensureRemote(true); err != nil {
		return err
	}
	if err := s.git.PushBranch(s.issuesBranch); err != nil {
		return fmt.Errorf("issue changes are on the local %q branch but not on the remote: %w", s.issuesBranch, err)
	}
	return nil
}

// HasPendingChanges reports issue files that are not on the storage branch
// yet. It compares content addresses: the tree's blob SHAs against the hashes
// of the working-copy files, so no file content is read.
func (s *BranchStore) HasPendingChanges() (bool, error) {
	if s.git == nil {
		return false, nil
	}
	if s.storageDir() == "" {
		return false, nil
	}

	tip, err := s.storageTip()
	if err != nil {
		return false, err
	}
	branchFiles := git.Tree{}
	if tip != "" {
		branchFiles, err = s.treeOf(tip)
		if err != nil {
			if !errors.Is(err, git.ErrRefNotFound) {
				return false, err
			}
			branchFiles = git.Tree{}
		}
	}

	localPaths, err := s.localIssuePaths()
	if err != nil {
		return false, err
	}
	local, err := s.git.HashFiles(localPaths)
	if err != nil {
		return false, err
	}
	if len(local) != len(branchFiles) {
		return true, nil
	}
	for relPath, sha := range local {
		if branchFiles[relPath] != sha {
			return true, nil
		}
	}
	return false, nil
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
	if err := s.refresh(true); err != nil {
		return nil, err
	}

	id := generateID(title)

	// A reference given at create time is validated like any other write
	// (decision 17), against the tickets this clone can see.
	exists := func(ref string) bool {
		_, err := s.getIssueNoRefresh(ref)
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

	if err := s.ensureDir(id); err != nil {
		return nil, err
	}

	if err := s.writeIssue(issue); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *BranchStore) GetIssue(id string) (*types.Issue, error) {
	if err := types.ValidateID(id); err != nil {
		return nil, err
	}
	if err := s.refresh(false); err != nil {
		return nil, err
	}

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
	issue.NormalizeTimes()

	return &issue, nil
}

func (s *BranchStore) ListIssues() ([]*types.Issue, error) {
	if err := s.refresh(false); err != nil {
		return nil, err
	}
	return s.listIssuesNoRefresh()
}

// listIssuesNoRefresh scans the store through the shared per-process view
// without syncing the working copy first. Health and the command read the same
// view, so one process parses the store once.
func (s *BranchStore) listIssuesNoRefresh() ([]*types.Issue, error) {
	view, err := s.viewForRead()
	if err != nil {
		return nil, err
	}
	s.problems = view.problems
	return view.issues, nil
}

func (s *BranchStore) UpdateIssue(id, title, description, assignee, parent string, issueType types.IssueType, priority *types.Priority, dependsOn, tags []string, status *types.Status, force bool) (*types.Issue, error) {
	return s.UpdateIssueWithComment(id, title, description, assignee, parent, issueType, priority, dependsOn, tags, status, "", "", "", force)
}

// UpdateIssueWithComment applies field changes and appends a comment as a
// single atomic write: either both land or neither does. clears names the
// fields the caller asked to empty (see ClearField).
func (s *BranchStore) UpdateIssueWithComment(id, title, description, assignee, parent string, issueType types.IssueType, priority *types.Priority, dependsOn, tags []string, status *types.Status, reason, comment, author string, force bool, clears ...ClearField) (*types.Issue, error) {
	if err := s.refresh(true); err != nil {
		return nil, err
	}

	issue, err := s.getIssueNoRefresh(id)
	if err != nil {
		return nil, err
	}

	// Closed is a state, not a lock (decision 21): an edit or a comment on a
	// closed ticket is allowed and leaves the status alone. Reopening is still
	// an explicit --status; nothing here changes the status on its own.
	// References this write changes must resolve (decision 17).
	exists := func(ref string) bool {
		_, err := s.getIssueNoRefresh(ref)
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

	if err := s.writeIssue(issue); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *BranchStore) DeleteIssue(id string, force bool) error {
	_, err := s.RemoveIssues([]string{id}, ReferenceOptions{})
	return err
}

// RemoveIssues removes tickets after checking what points at them (decision 22).
// A ticket other tickets depend on, or a parent with children, is refused until
// the caller says what happens to those references.
func (s *BranchStore) RemoveIssues(ids []string, opts ReferenceOptions) (RemovalOutcome, error) {
	if err := s.refresh(true); err != nil {
		return RemovalOutcome{}, err
	}
	issues, err := s.listIssuesNoRefresh()
	if err != nil {
		return RemovalOutcome{}, err
	}
	return removeIssues(s, issues, ids, RemovalOptions{ReferenceOptions: opts})
}

// rewriteIssue and dropIssue are the write path removeIssues and CompactIssues
// use; keeping them here means the branch layout is written the same way a
// normal mutation writes it.
func (s *BranchStore) rewriteIssue(issue *types.Issue) error {
	return s.writeIssue(issue)
}

// gitRepoRel converts an absolute path to the slash form the storage branch
// uses as its key. It reports an error when there is no git repo to be relative
// to, which keeps the removal bookkeeping working for stores used without git.
func (s *BranchStore) gitRepoRel(abs string) (string, error) {
	if s.git == nil {
		return "", fmt.Errorf("git is not available")
	}
	rel, err := filepath.Rel(s.git.RepoPath(), abs)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(rel), nil
}

func (s *BranchStore) dropIssue(id string) error {
	// Record the removal before it happens: Commit restores branch files the
	// working copy is missing, and only a recorded removal may stay missing.
	if rel, relErr := s.gitRepoRel(s.issuePath(id)); relErr == nil {
		s.noteRemoved(rel)
	}
	if err := os.Remove(s.issuePath(id)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to delete issue file: %w", err)
	}
	s.invalidateView()
	s.recordAudit("remove", "removed "+id+" from the issue working copy")
	return nil
}

// AssignIssue sets the holder, or clears it when assignee is empty.
//
// Ownership is the only thing it touches: a closed ticket keeps its status
// (decision 21), and reopening stays an explicit `--status`. force is part of
// the shared mutation signature and is unused here: whether the caller is
// allowed to reassign somebody else's ticket is decided by the ownership guard
// before the write, like every other mutation.
func (s *BranchStore) AssignIssue(id, assignee string, force bool) (*types.Issue, error) {
	if err := s.refresh(true); err != nil {
		return nil, err
	}

	issue, err := s.getIssueNoRefresh(id)
	if err != nil {
		return nil, err
	}

	issue.Assignee = assignee
	issue.UpdatedAt = time.Now().UTC()
	issue.Version++
	issue.Hash = issue.CalculateHash()

	if err := s.writeIssue(issue); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *BranchStore) ClaimIssue(id, assignee string, force bool) (*types.Issue, error) {
	return s.ClaimIssueWithComment(id, assignee, "", "", force)
}

// ClaimIssueWithComment claims the issue and appends a comment as a single
// atomic write: either both land or neither does.
func (s *BranchStore) ClaimIssueWithComment(id, assignee, comment, author string, force bool) (*types.Issue, error) {
	if err := s.refresh(true); err != nil {
		return nil, err
	}

	issue, err := s.getIssueNoRefresh(id)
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

	if err := s.writeIssue(issue); err != nil {
		return nil, err
	}

	return issue, nil
}

func (s *BranchStore) GetReadyIssues(filter ReadyFilter) (ReadyReport, error) {
	issues, err := s.ListIssues()
	if err != nil {
		return ReadyReport{}, err
	}

	return buildReadyReport(issues, filter), nil
}

func (s *BranchStore) GetStats() (IssueStats, error) {
	issues, err := s.ListIssues()
	if err != nil {
		return IssueStats{}, err
	}

	return countIssues(issues), nil
}

func (s *BranchStore) AddDependency(childID, parentID string, force bool) error {
	if err := s.refresh(true); err != nil {
		return err
	}

	child, err := s.getIssueNoRefresh(childID)
	if err != nil {
		return err
	}

	exists := func(id string) bool {
		_, err := s.getIssueNoRefresh(id)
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

	if err := s.writeIssue(child); err != nil {
		return err
	}

	return nil
}

func (s *BranchStore) RemoveDependency(childID, parentID string, force bool) error {
	if err := s.refresh(true); err != nil {
		return err
	}

	child, err := s.getIssueNoRefresh(childID)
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

	if err := s.writeIssue(child); err != nil {
		return err
	}

	return nil
}

func (s *BranchStore) AddComment(id, author, body string, force bool) (*types.Issue, error) {
	if err := s.refresh(true); err != nil {
		return nil, err
	}

	issue, err := s.getIssueNoRefresh(id)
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
	_, err := s.CompactIssues(RemovalOptions{})
	return err
}

// CompactIssues removes closed tickets with the reference discipline delete has
// (decision 23), and reports what it would do instead of doing it on a dry run.
// A dry run changes nothing, so it reads locally and never fetches.
func (s *BranchStore) CompactIssues(opts RemovalOptions) (RemovalOutcome, error) {
	if err := s.refresh(!opts.DryRun); err != nil {
		return RemovalOutcome{}, err
	}
	issues, err := s.listIssuesNoRefresh()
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

	for _, id := range outcome.Removed {
		if err := s.dropIssue(id); err != nil {
			return outcome, err
		}
	}

	return outcome, s.cleanupEmptyDirs()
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

// MergeIssues consolidates issues into this store from wherever the other
// storage layout keeps them: the working tree when ref is empty, the .dingles
// tree of ref otherwise (decision 24). A dry run changes nothing, so it reads
// locally and never fetches.
func (s *BranchStore) MergeIssues(ref string, dryRun bool) (MergeOutcome, error) {
	if err := s.refresh(!dryRun); err != nil {
		return MergeOutcome{}, err
	}
	files, where, err := mergeFiles(s.git, s.basePath, ref)
	if err != nil {
		return MergeOutcome{}, err
	}
	outcome, err := mergeIssuesInto(s, files, where, dryRun)
	if err != nil {
		return outcome, err
	}
	if !dryRun {
		s.recordAudit("merge", fmt.Sprintf("merged %s from %s (%s skipped as already present)",
			pluralCount(len(outcome.Added), "issue"), outcome.Where,
			pluralCount(len(outcome.Present), "issue")))
	}
	return outcome, nil
}

// importIssue writes an issue exactly as the source holds it, which a merge
// needs because CreateIssue would re-derive every field from scratch.
func (s *BranchStore) importIssue(issue *types.Issue) error {
	if err := types.ValidateID(issue.ID); err != nil {
		return err
	}
	if err := s.ensureDir(issue.ID); err != nil {
		return err
	}
	issue.Hash = issue.CalculateHash()
	return s.writeIssue(issue)
}

// getIssueNoRefresh reads an issue without consulting git; callers refresh
// once up front so a mutation does not pay for several snapshots.
func (s *BranchStore) getIssueNoRefresh(id string) (*types.Issue, error) {
	if err := types.ValidateID(id); err != nil {
		return nil, err
	}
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
	issue.NormalizeTimes()
	return &issue, nil
}

func (s *BranchStore) writeIssue(issue *types.Issue) error {
	if err := types.ValidateID(issue.ID); err != nil {
		return err
	}
	issue.NormalizeTimes()
	path := s.issuePath(issue.ID)
	data, err := json.MarshalIndent(issue, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal issue: %w", err)
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("failed to write issue file: %w", err)
	}
	s.invalidateView()

	s.recordAudit("write", fmt.Sprintf("%s v%d %s", issue.ID, issue.Version, issue.Status))
	return nil
}

func debug(format string, args ...interface{}) {
}
