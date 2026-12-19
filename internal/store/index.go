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

	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/types"
)

const (
	// indexSchemaVersion is the only index format this build reads. A different
	// version is a miss, never an error.
	indexSchemaVersion = 1

	// indexMaxAge bounds how long an unused commit's index is kept. Deleting
	// one is always safe: it is derived from a commit and can be rebuilt.
	indexMaxAge = 30 * 24 * time.Hour
)

// indexEntry is one ticket in the parsed index: where it lives in the storage
// tree and the ticket itself.
//
// The entry carries the whole issue, not only the fields a listing needs:
// ListIssues is the published `list --format json` view, and merge compares
// ticket hashes and reference repairs rewrite tickets through it, so dropping
// description, comments, tags or hash would change output and lose data. The
// index is written compact (no indentation), and the win comes from reading
// and parsing one file per command instead of one file per ticket, twice.
type indexEntry struct {
	Path  string      `json:"path"`
	Issue types.Issue `json:"issue"`
}

// indexProblem is a ticket file that could not be turned into an issue. The
// text is the suffix of the finding message ("is not a valid issue file; …"),
// so the same message is produced whichever path built the view.
type indexProblem struct {
	Path    string `json:"path"`
	Problem string `json:"problem"`
}

// indexFile is the cached parsed summary of the tickets at one commit. It is a
// pure function of that commit, so it cannot go stale: a new tip is a new key.
type indexFile struct {
	SchemaVersion int            `json:"schema_version"`
	Commit        string         `json:"commit"`
	Entries       []indexEntry   `json:"entries"`
	Problems      []indexProblem `json:"problems"`
}

// indexPath returns the cache file for commit in the shared git directory.
// The commit string is validated as a full hex object name before it becomes
// a filename.
func (s *BranchStore) indexPath(commit string) (string, error) {
	if !isHexCommit(commit) {
		return "", fmt.Errorf("not a commit object name: %q", commit)
	}
	commonDir, err := s.git.CommonDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(commonDir, "dingles", "index", commit+".json"), nil
}

// isHexCommit reports whether s can be a full object name: 40 hex digits for a
// sha1 repository, 64 for a sha256 one.
func isHexCommit(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

// loadIndex reads and validates the cached index for commit. Every failure is
// a miss (ok false), never an error to the user: a damaged cache must only
// cost the rebuild.
func (s *BranchStore) loadIndex(commit string, tree git.Tree) (*indexFile, bool) {
	path, err := s.indexPath(commit)
	if err != nil {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var idx indexFile
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, false
	}
	if idx.SchemaVersion != indexSchemaVersion || idx.Commit != commit {
		return nil, false
	}
	// The entry path set must be exactly the tree's path set for the same
	// commit: anything else means the file does not describe this tree.
	seen := make(map[string]bool, len(tree))
	for _, e := range idx.Entries {
		if _, inTree := tree[e.Path]; !inTree || seen[e.Path] {
			return nil, false
		}
		seen[e.Path] = true
	}
	for _, p := range idx.Problems {
		if _, inTree := tree[p.Path]; !inTree || seen[p.Path] {
			return nil, false
		}
		seen[p.Path] = true
	}
	if len(seen) != len(tree) {
		return nil, false
	}
	return &idx, true
}

// buildIndex parses every ticket blob of one commit into an index. This is the
// miss path: one cat-file --batch call for the whole commit.
func (s *BranchStore) buildIndex(commit string, tree git.Tree) (*indexFile, error) {
	idx := &indexFile{SchemaVersion: indexSchemaVersion, Commit: commit}

	paths := make([]string, 0, len(tree))
	shas := make([]string, 0, len(tree))
	seenSHA := make(map[string]bool, len(tree))
	for relPath, sha := range tree {
		paths = append(paths, relPath)
		if !seenSHA[sha] {
			seenSHA[sha] = true
			shas = append(shas, sha)
		}
	}
	sort.Strings(paths)

	blobs, err := s.git.Blobs(shas)
	if err != nil {
		return nil, err
	}
	for _, relPath := range paths {
		data, ok := blobs[tree[relPath]]
		if !ok {
			continue
		}
		var issue types.Issue
		if err := json.Unmarshal(data, &issue); err != nil {
			idx.Problems = append(idx.Problems, indexProblem{Path: relPath, Problem: "is not a valid issue file; the issue was skipped"})
			continue
		}
		if err := types.ValidateID(issue.ID); err != nil {
			idx.Problems = append(idx.Problems, indexProblem{Path: relPath, Problem: "has an invalid issue ID; the issue was skipped"})
			continue
		}
		issue.NormalizeTimes()
		idx.Entries = append(idx.Entries, indexEntry{Path: relPath, Issue: issue})
	}
	return idx, nil
}

// indexFor returns the parsed index of the tickets at commit: the validated
// cache when there is one, otherwise a fresh build that is written back
// best-effort.
func (s *BranchStore) indexFor(commit string, tree git.Tree) (*indexFile, error) {
	if idx, ok := s.loadIndex(commit, tree); ok {
		return idx, nil
	}
	idx, err := s.buildIndex(commit, tree)
	if err != nil {
		return nil, err
	}
	s.storeIndex(idx)
	return idx, nil
}

// storeIndex writes the index atomically (temp file in the same directory,
// then rename) and cleans up old entries. Concurrent builders of one commit
// produce the same bytes, so no lock is needed, and every failure is ignored:
// the caller already has the rebuilt index in memory.
func (s *BranchStore) storeIndex(idx *indexFile) {
	path, err := s.indexPath(idx.Commit)
	if err != nil {
		return
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		debug("issue index not cached: %v", err)
		return
	}
	data, err := json.Marshal(idx)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".index-*.tmp")
	if err != nil {
		debug("issue index not cached: %v", err)
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		debug("issue index not cached: %v", err)
		return
	}
	s.cleanupIndexDir(dir)
}

// cleanupIndexDir removes index entries older than indexMaxAge. Best effort:
// deleting an entry is always safe.
func (s *BranchStore) cleanupIndexDir(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-indexMaxAge)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

// storeView is the shared per-process view of the store: the tickets a scan
// returns and the integrity problems found while computing it. Health and the
// command read the same value, so one process parses the store once.
type storeView struct {
	issues   []*types.Issue
	problems []string
}

// localIssueFile is one issue file in the working copy.
type localIssueFile struct {
	abs string
	rel string // repo-relative slash path; "" when there is no git client
}

// viewForRead returns the cached view, computing it on first use.
func (s *BranchStore) viewForRead() (*storeView, error) {
	if s.view != nil {
		return s.view, nil
	}
	view, err := s.computeView()
	if err != nil {
		return nil, err
	}
	s.view = view
	return view, nil
}

// invalidateView drops the cached view after this process writes anything.
func (s *BranchStore) invalidateView() {
	s.view = nil
}

// computeView builds the shared view: the parsed ticket index for the current
// storage-branch tip, overlaid with the working copy.
//
// The overlay is computed fresh on every command and never cached:
//   - a working-copy file whose content hash equals the tree blob SHA uses the
//     index entry and is not parsed;
//   - a file that differs from the tree, or exists only on disk, is parsed;
//   - a tree file missing from disk is omitted (health reports it).
func (s *BranchStore) computeView() (*storeView, error) {
	if s.git == nil {
		return s.scanWorkingCopy(nil, nil)
	}
	tip, err := s.storageTip()
	if err != nil {
		return nil, err
	}
	if tip == "" {
		return s.scanWorkingCopy(nil, nil)
	}
	tree, err := s.treeOf(tip)
	if err != nil {
		if errors.Is(err, git.ErrRefNotFound) {
			return s.scanWorkingCopy(nil, nil)
		}
		return nil, err
	}
	idx, err := s.indexFor(tip, tree)
	if err != nil {
		return nil, err
	}
	return s.scanWorkingCopy(tree, idx)
}

// scanWorkingCopy builds the view from the local files, using the index entry
// for every file whose content still matches the tree it was built from. A nil
// tree means there is nothing to compare against, so every file is parsed.
func (s *BranchStore) scanWorkingCopy(tree git.Tree, idx *indexFile) (*storeView, error) {
	view := &storeView{}
	files, err := s.walkIssueFiles()
	if err != nil {
		return nil, err
	}

	var hashes map[string]string
	if tree != nil && s.git != nil {
		rels := make([]string, 0, len(files))
		for _, f := range files {
			if f.rel != "" {
				rels = append(rels, f.rel)
			}
		}
		hashes, err = s.git.HashFiles(rels)
		if err != nil {
			return nil, err
		}
	}

	entries := map[string]types.Issue{}
	problems := map[string]string{}
	if idx != nil {
		for _, e := range idx.Entries {
			entries[e.Path] = e.Issue
		}
		for _, p := range idx.Problems {
			problems[p.Path] = p.Problem
		}
	}

	for _, f := range files {
		if tree != nil && f.rel != "" {
			if sha, inTree := tree[f.rel]; inTree && hashes[f.rel] == sha {
				if issue, ok := entries[f.rel]; ok {
					issueCopy := issue
					view.issues = append(view.issues, &issueCopy)
					continue
				}
				if problem, ok := problems[f.rel]; ok {
					view.problems = append(view.problems, fmt.Sprintf("%s %s", f.abs, problem))
					continue
				}
			}
		}
		issue, problem := parseIssueFile(f.abs)
		if problem != "" {
			view.problems = append(view.problems, problem)
			continue
		}
		view.issues = append(view.issues, issue)
	}

	sort.Slice(view.issues, func(i, j int) bool {
		if view.issues[i].CreatedAt.Equal(view.issues[j].CreatedAt) {
			return view.issues[i].ID < view.issues[j].ID
		}
		return view.issues[i].CreatedAt.After(view.issues[j].CreatedAt)
	})

	return view, nil
}

// walkIssueFiles lists the working-copy issue files the way a scan sees them:
// every .json file under the issues directory, in lexical order.
func (s *BranchStore) walkIssueFiles() ([]localIssueFile, error) {
	var files []localIssueFile
	err := filepath.Walk(s.issuesPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".json") {
			return nil
		}
		f := localIssueFile{abs: path}
		if s.git != nil {
			if rel, relErr := filepath.Rel(s.git.RepoPath(), path); relErr == nil {
				f.rel = filepath.ToSlash(rel)
			}
		}
		files = append(files, f)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list issues: %w", err)
	}
	return files, nil
}

// parseIssueFile reads and validates one issue file, returning the finding
// message when it cannot be used.
func parseIssueFile(path string) (*types.Issue, string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Sprintf("%s could not be read; the issue was skipped", path)
	}
	var issue types.Issue
	if err := json.Unmarshal(data, &issue); err != nil {
		return nil, fmt.Sprintf("%s is not a valid issue file; the issue was skipped", path)
	}
	if err := types.ValidateID(issue.ID); err != nil {
		return nil, fmt.Sprintf("%s has an invalid issue ID; the issue was skipped", path)
	}
	issue.NormalizeTimes()
	return &issue, ""
}
