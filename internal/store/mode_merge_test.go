package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"peterw.io/dingles/internal/types"
)

// mergeIssue builds an issue as the tools would have stored it.
func mergeIssue(id, title string, version int) *types.Issue {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	issue := &types.Issue{
		ID:        id,
		Title:     title,
		Type:      types.TypeTask,
		Priority:  types.PriorityP2,
		Status:    types.StatusOpen,
		CreatedAt: created,
		UpdatedAt: created,
		Version:   version,
	}
	issue.Hash = issue.CalculateHash()
	return issue
}

// issueDocument renders an issue the way branch mode stores it.
func issueDocument(t *testing.T, issue *types.Issue) []byte {
	t.Helper()
	data, err := json.MarshalIndent(issue, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// issueEventLog renders issues the way current mode stores them.
func issueEventLog(t *testing.T, issues ...*types.Issue) []byte {
	t.Helper()
	var log strings.Builder
	for i, issue := range issues {
		event := types.IssueEvent{
			Type:      "create",
			Issue:     issue,
			Hash:      issue.Hash,
			Timestamp: issue.CreatedAt.Add(time.Duration(i) * time.Second),
		}
		data, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		log.Write(data)
		log.WriteString("\n")
	}
	return []byte(log.String())
}

func TestCollectMergeIssuesReadsBothLayouts(t *testing.T) {
	current := mergeIssue("ding-00000001", "From the event log", 1)
	branch := mergeIssue("ding-00000002", "From an issue document", 1)

	files := map[string][]byte{
		"events.jsonl":                        issueEventLog(t, current),
		"issues/0000/0002/ding-00000002.json": issueDocument(t, branch),
		"config.json":                         []byte(`{"storage_mode": "branch"}`),
		"state.json":                          []byte(`{"synced_tip": "abc"}`),
	}

	sources, layouts, problems := collectMergeIssues(files)

	if len(problems) != 0 {
		t.Errorf("problems = %v, want none: the config and state files are not issues", problems)
	}
	if len(sources) != 2 {
		t.Fatalf("collected %d issue(s), want 2: %v", len(sources), sources)
	}
	if sources[current.ID].issue.Title != "From the event log" {
		t.Errorf("title = %q, want the replayed event", sources[current.ID].issue.Title)
	}
	if sources[branch.ID].issue.Title != "From an issue document" {
		t.Errorf("title = %q, want the document", sources[branch.ID].issue.Title)
	}
	if got := strings.Join(layouts, ","); got != "current,branch" {
		t.Errorf("layouts = %q, want current,branch", got)
	}
}

func TestCollectMergeIssuesReportsSourceDisagreement(t *testing.T) {
	inLog := mergeIssue("ding-00000001", "Title in the log", 1)
	inDocument := mergeIssue("ding-00000001", "Title in the document", 1)

	files := map[string][]byte{
		"events.jsonl":                        issueEventLog(t, inLog),
		"issues/0000/0001/ding-00000001.json": issueDocument(t, inDocument),
	}

	sources, _, problems := collectMergeIssues(files)

	disputed := sources[inLog.ID]
	if !disputed.disputed {
		t.Errorf("the issue is not marked disputed, so a merge would pick a side")
	}
	if disputed.layout != "current" || disputed.other != "branch" {
		t.Errorf("disagreement recorded as %q vs %q, want the two layouts that disagree",
			disputed.layout, disputed.other)
	}
	if len(problems) != 0 {
		t.Errorf("problems = %v, want none: the disagreement is reported by the merge, "+
			"which knows whether the store has its own copy", problems)
	}
}

func TestCollectMergeIssuesReportsBrokenSourceFiles(t *testing.T) {
	files := map[string][]byte{
		"events.jsonl":                        []byte("not json\n"),
		"issues/0000/0001/ding-00000001.json": []byte("not json"),
	}

	sources, _, problems := collectMergeIssues(files)

	if len(sources) != 0 {
		t.Errorf("collected %d issue(s) from unparseable files, want none", len(sources))
	}
	if len(problems) != 2 {
		t.Errorf("problems = %v, want both files reported", problems)
	}
}

// newMergeTarget opens a current-mode store in a temporary directory.
func newMergeTarget(t *testing.T) Store {
	t.Helper()
	target, err := New(t.TempDir(), types.ModeCurrent, nil)
	if err != nil {
		t.Fatal(err)
	}
	return target
}

func TestMergeIssuesIntoAddsOnlyWhatIsMissing(t *testing.T) {
	target := newMergeTarget(t)

	// The store already holds one issue, created through its own write path.
	existing, err := target.CreateIssue("Already here", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}

	missed := mergeIssue("ding-00000002", "Only in the source", 1)
	files := map[string][]byte{
		"events.jsonl": issueEventLog(t, existing, missed),
	}

	outcome, err := mergeIssuesInto(target, files, "the working tree", false)
	if err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(outcome.Added, ","); got != missed.ID {
		t.Errorf("added = %q, want %q", got, missed.ID)
	}
	if got := strings.Join(outcome.Present, ","); got != existing.ID {
		t.Errorf("present = %q, want %q", got, existing.ID)
	}

	stored, err := target.GetIssue(missed.ID)
	if err != nil {
		t.Fatalf("the merged issue is not in the store: %v", err)
	}
	if stored.Title != missed.Title || stored.Version != missed.Version {
		t.Errorf("stored %q v%d, want %q v%d: a merge imports the issue as it was",
			stored.Title, stored.Version, missed.Title, missed.Version)
	}
}

func TestMergeIssuesIntoLeavesConflictsAlone(t *testing.T) {
	target := newMergeTarget(t)

	here, err := target.CreateIssue("Title here", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}

	elsewhere := mergeIssue(here.ID, "Title there", 7)
	files := map[string][]byte{
		"events.jsonl": issueEventLog(t, elsewhere),
	}

	outcome, err := mergeIssuesInto(target, files, "the working tree", false)
	if err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(outcome.Conflicting, ","); got != here.ID {
		t.Errorf("conflicting = %q, want %q", got, here.ID)
	}
	if len(outcome.Added) != 0 {
		t.Errorf("added = %v, want nothing: a merge does not overwrite", outcome.Added)
	}

	stored, err := target.GetIssue(here.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Title != "Title here" || stored.Version != 1 {
		t.Errorf("stored %q v%d, want the local copy untouched", stored.Title, stored.Version)
	}
}

func TestMergeIssuesIntoDryRunWritesNothing(t *testing.T) {
	target := newMergeTarget(t)
	files := map[string][]byte{
		"events.jsonl": issueEventLog(t, mergeIssue("ding-00000003", "Would be added", 1)),
	}

	outcome, err := mergeIssuesInto(target, files, "the working tree", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(outcome.Added) != 1 {
		t.Errorf("added = %v, want the issue a real run would write", outcome.Added)
	}

	issues, err := target.ListIssues()
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 {
		t.Errorf("dry run wrote %d issue(s)", len(issues))
	}
}
