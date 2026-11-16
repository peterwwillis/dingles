package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/types"
)

// MergeOutcome is what a merge found and what it did about it.
type MergeOutcome struct {
	// Where names the source: "the working tree" or "branch <name>".
	Where string
	// Layouts lists the storage layouts the source held issues in, in the
	// order they were read ("current", then "branch").
	Layouts []string
	// Added names the issues written into the store, or the ones a dry run
	// would write.
	Added []string
	// Present names the issues the store already had with the same content.
	Present []string
	// Conflicting names the issues this store holds with content the source
	// disagrees with. A merge reports them and leaves both alone: adding is
	// safe, overwriting is not. A disagreement inside the source itself is
	// reported through Problems instead; neither copy is imported.
	Conflicting []string
	// Problems carries integrity findings from reading the source: an
	// unparseable event line or issue file is reported, not silently skipped.
	Problems []string
}

// issueImporter writes an issue exactly as a source holds it. Both stores have
// one because both can only be written through their own append/commit path.
type issueImporter interface {
	importIssue(issue *types.Issue) error
}

// importIssue writes an issue exactly as the source holds it.
func (s *JSONLStore) importIssue(issue *types.Issue) error {
	issue.Hash = issue.CalculateHash()
	return s.appendEvent("create", issue, nil)
}

// mergeFiles reads the .dingles directory as a set of files keyed by path
// relative to it, so both storage layouts can be read from one place.
//
// An empty ref means the working tree; otherwise the tree is read out of that
// git ref, which is how issues filed in another storage mode on another branch
// are found. A merge never checks the ref out.
func mergeFiles(g *git.Git, dinglesPath, ref string) (map[string][]byte, string, error) {
	if ref == "" {
		files, err := mergeFilesFromTree(dinglesPath)
		return files, "the working tree", err
	}
	if g == nil {
		return nil, "", fmt.Errorf("git operations not available")
	}

	rel, err := filepath.Rel(g.RepoPath(), dinglesPath)
	if err != nil {
		return nil, "", fmt.Errorf("cannot determine the issue storage path: %w", err)
	}
	rel = filepath.ToSlash(rel)

	files, err := g.SnapshotBranch(ref, rel)
	if err != nil {
		return nil, "", fmt.Errorf("cannot read %s from %s: %w", rel, ref, err)
	}

	prefix := strings.TrimSuffix(rel, "/") + "/"
	stripped := make(map[string][]byte, len(files))
	for path, data := range files {
		if within, ok := strings.CutPrefix(path, prefix); ok {
			stripped[within] = data
		}
	}
	return stripped, "branch " + ref, nil
}

// mergeFilesFromTree reads the working tree's .dingles directory.
func mergeFilesFromTree(dinglesPath string) (map[string][]byte, error) {
	files := map[string][]byte{}

	eventsPath := filepath.Join(dinglesPath, "events.jsonl")
	if data, err := os.ReadFile(eventsPath); err == nil {
		files["events.jsonl"] = data
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("failed to read events file: %w", err)
	}

	issuesPath := filepath.Join(dinglesPath, "issues")
	err := filepath.Walk(issuesPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".json") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dinglesPath, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = data
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to read issue files: %w", err)
	}
	return files, nil
}

// collected is one issue the source holds, plus whether a second layout
// disagreed about it.
type collected struct {
	issue  *types.Issue
	layout string
	// other names the second layout, when it disagreed about this issue.
	other    string
	disputed bool
}

// collectMergeIssues interprets both storage layouts out of the files a merge
// read. Files that are neither an event log nor an issue document (the config,
// the sync state) are not issues and are ignored.
func collectMergeIssues(files map[string][]byte) (map[string]*collected, []string, []string) {
	sources := map[string]*collected{}
	var layouts []string
	var problems []string

	add := func(issue *types.Issue, layout string) {
		current, ok := sources[issue.ID]
		if !ok {
			sources[issue.ID] = &collected{issue: issue, layout: layout}
			return
		}
		if current.issue.Hash != issue.Hash {
			// The two layouts have drifted apart. Nothing here can tell which
			// one the user means, so the merge says so instead of picking; the
			// caller words it once it knows whether the store has its own copy.
			current.disputed = true
			current.other = layout
		}
	}

	// Current mode first: its replay resolves a ticket's final state from the
	// events, which is the more complete record when both exist.
	if data, ok := files["events.jsonl"]; ok {
		layouts = append(layouts, "current")
		issues, eventProblems := replayEventLog(data)
		problems = append(problems, eventProblems...)
		for _, issue := range issues {
			add(issue, "current")
		}
	}

	var paths []string
	for path := range files {
		if strings.HasPrefix(path, "issues/") && strings.HasSuffix(path, ".json") {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)

	found := false
	for _, path := range paths {
		var issue types.Issue
		if err := json.Unmarshal(files[path], &issue); err != nil || issue.ID == "" {
			problems = append(problems, fmt.Sprintf("%s is not a valid issue document; it was ignored", path))
			continue
		}
		if err := types.ValidateID(issue.ID); err != nil {
			problems = append(problems, fmt.Sprintf("%s has an invalid issue ID; it was ignored", path))
			continue
		}
		issue.NormalizeTimes()
		issue.Hash = issue.CalculateHash()
		found = true
		add(&issue, "branch")
	}
	if found {
		layouts = append(layouts, "branch")
	}

	return sources, layouts, problems
}

// replayEventLog replays an event log held in memory and returns the issues it
// describes along with its integrity findings.
func replayEventLog(data []byte) ([]*types.Issue, []string) {
	// The replay lives on the store because it is the store's format; an empty
	// store is enough to read a log that is not the one on disk.
	reader := &JSONLStore{}
	issues, err := reader.replay(bytes.NewReader(data))
	problems := reader.problems
	if err != nil {
		problems = append(problems, fmt.Sprintf("the event log could not be read: %v", err))
	}
	return issues, problems
}

// mergeIssuesInto writes every issue the source holds and the store does not.
//
// A merge adds; it never overwrites. Content both sides already agree on is
// present, content they disagree about is reported as a conflict, and nothing
// is lost either way (decision 24).
func mergeIssuesInto(target Store, files map[string][]byte, where string, dryRun bool) (MergeOutcome, error) {
	sources, layouts, problems := collectMergeIssues(files)
	outcome := MergeOutcome{Where: where, Layouts: layouts, Problems: problems}

	existing, err := target.ListIssues()
	if err != nil {
		return outcome, fmt.Errorf("failed to list the issues this store holds: %w", err)
	}
	have := make(map[string]*types.Issue, len(existing))
	for _, issue := range existing {
		have[issue.ID] = issue
	}

	importer, ok := target.(issueImporter)
	if !ok {
		return outcome, fmt.Errorf("%T cannot import issues", target)
	}

	ids := make([]string, 0, len(sources))
	for id := range sources {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	for _, id := range ids {
		source := sources[id]
		if source.disputed {
			// Nothing here can choose between the two source layouts, so the
			// merge says so and picks neither.
			if _, ok := have[id]; ok {
				outcome.Conflicting = append(outcome.Conflicting, id)
				continue
			}
			outcome.Problems = append(outcome.Problems, fmt.Sprintf(
				"%s: the %s layout and the %s layout hold different content for it, so the merge left it alone",
				id, source.layout, source.other))
			continue
		}
		if current, ok := have[id]; ok {
			if current.Hash == source.issue.Hash {
				outcome.Present = append(outcome.Present, id)
			} else {
				outcome.Conflicting = append(outcome.Conflicting, id)
			}
			continue
		}
		if !dryRun {
			if err := importer.importIssue(source.issue); err != nil {
				return outcome, fmt.Errorf("failed to import %s: %w", id, err)
			}
		}
		outcome.Added = append(outcome.Added, id)
	}

	return outcome, nil
}
