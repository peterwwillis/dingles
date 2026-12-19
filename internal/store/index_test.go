package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/types"
)

// populatedStore builds a branch-mode repository whose storage branch holds
// tickets with every field populated: descriptions, comments, tags, parent,
// dependencies, unicode and a closed ticket with a reason.
func populatedStore(t *testing.T) (*BranchStore, *git.Git, string) {
	t.Helper()
	repo := gitRepo(t)
	s, g := newGitBackedStore(t, repo)

	epic, err := s.CreateIssue("Epic ünïcode ✨", "Body with quotes \"x\" and ümlauts",
		types.TypeEpic, types.PriorityP0, "alice", "", nil, []string{"tag one", "ünïcode"}, false)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateIssue("Depends on epic", "Task body",
		types.TypeTask, types.PriorityP1, "bob", epic.ID, []string{epic.ID}, []string{"perf"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddComment(task.ID, "carol", "a comment with ünïcode", false); err != nil {
		t.Fatal(err)
	}
	closed, err := s.CreateIssue("Closed ticket", "Done already",
		types.TypeBug, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	closedStatus := types.StatusClosed
	if _, err := s.UpdateIssueWithComment(closed.ID, "", "", "", "", "", nil, nil, nil, &closedStatus,
		"fixed", "closing note", "dave", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("seed tickets"); err != nil {
		t.Fatal(err)
	}
	return s, g, repo
}

// captureOutputs marshals the list, ready, stats and health views so two runs
// can be compared byte for byte.
func captureOutputs(t *testing.T, s *BranchStore) map[string]string {
	t.Helper()
	out := map[string]string{}
	issues, err := s.ListIssues()
	if err != nil {
		t.Fatalf("ListIssues failed: %v", err)
	}
	out["list"] = mustJSON(t, issues)

	ready, err := s.GetReadyIssues(ReadyFilter{})
	if err != nil {
		t.Fatalf("GetReadyIssues failed: %v", err)
	}
	out["ready"] = mustJSON(t, ready)

	stats, err := s.GetStats()
	if err != nil {
		t.Fatalf("GetStats failed: %v", err)
	}
	out["stats"] = mustJSON(t, stats)

	report, err := s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	out["health"] = mustJSON(t, report)
	return out
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	return string(data)
}

func openBranchStore(t *testing.T, repo string, g *git.Git) *BranchStore {
	t.Helper()
	s, err := New(filepath.Join(repo, ".dingles"), types.ModeBranch, g)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	return s.(*BranchStore)
}

func indexCachePath(t *testing.T, g *git.Git) string {
	t.Helper()
	common, err := g.CommonDir()
	if err != nil {
		t.Fatal(err)
	}
	tip, err := g.ResolveCommit("refs/heads/issues")
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(common, "dingles", "index", tip+".json")
}

// TestIndexEquivalenceWithRebuildAndFullParse verifies the cached index, a
// forced rebuild from git, and a full parse of the working copy produce
// identical list, ready and stats output on tickets with every field
// populated, and that health findings match too.
func TestIndexEquivalenceWithRebuildAndFullParse(t *testing.T) {
	_, g, repo := populatedStore(t)

	// First read builds the cache.
	indexed := openBranchStore(t, repo, g)
	first := captureOutputs(t, indexed)
	cachePath := indexCachePath(t, g)
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("the index cache was not written: %v", err)
	}

	// A second process reads the cached index.
	cached := captureOutputs(t, openBranchStore(t, repo, g))
	if !reflect.DeepEqual(cached, first) {
		t.Errorf("cached output differs from the first run:\ncached=%v\nfirst=%v", cached, first)
	}

	// Force a miss: the rebuilt index must reproduce the same output and be
	// written back.
	if err := os.Remove(cachePath); err != nil {
		t.Fatal(err)
	}
	rebuilt := captureOutputs(t, openBranchStore(t, repo, g))
	if !reflect.DeepEqual(rebuilt, first) {
		t.Errorf("rebuilt output differs from the cached run:\nrebuilt=%v\nfirst=%v", rebuilt, first)
	}
	if _, err := os.Stat(cachePath); err != nil {
		t.Errorf("the rebuilt index was not written back: %v", err)
	}

	// A full parse of the working copy (no git client, no index) is the
	// reference for every ticket field.
	raw, err := New(filepath.Join(repo, ".dingles"), types.ModeBranch, nil)
	if err != nil {
		t.Fatal(err)
	}
	rawOutputs := map[string]string{}
	issues, err := raw.ListIssues()
	if err != nil {
		t.Fatal(err)
	}
	rawOutputs["list"] = mustJSON(t, issues)
	ready, err := raw.GetReadyIssues(ReadyFilter{})
	if err != nil {
		t.Fatal(err)
	}
	rawOutputs["ready"] = mustJSON(t, ready)
	stats, err := raw.GetStats()
	if err != nil {
		t.Fatal(err)
	}
	rawOutputs["stats"] = mustJSON(t, stats)
	for _, key := range []string{"list", "ready", "stats"} {
		if rawOutputs[key] != first[key] {
			t.Errorf("%s output differs from a full parse:\nindex=%s\nparse=%s", key, first[key], rawOutputs[key])
		}
	}
}

// TestIndexCorruptionMatrix verifies every way a cached index can be damaged
// is a miss that rebuilds from git and never fails the command, and that an
// unwritable cache directory is ignored the same way.
func TestIndexCorruptionMatrix(t *testing.T) {
	_, g, repo := populatedStore(t)
	expected := captureOutputs(t, openBranchStore(t, repo, g))
	cachePath := indexCachePath(t, g)
	valid, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}

	type corruptCase struct {
		name    string
		corrupt func(t *testing.T, path string, valid []byte)
	}
	cases := []corruptCase{
		{"missing file", func(t *testing.T, path string, _ []byte) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}},
		{"truncated file", func(t *testing.T, path string, valid []byte) {
			writeTestFile(t, path, valid[:len(valid)/2])
		}},
		{"invalid json", func(t *testing.T, path string, _ []byte) {
			writeTestFile(t, path, []byte("{ not json"))
		}},
		{"wrong schema version", func(t *testing.T, path string, valid []byte) {
			var doc map[string]any
			if err := json.Unmarshal(valid, &doc); err != nil {
				t.Fatal(err)
			}
			doc["schema_version"] = 999
			writeTestJSON(t, path, doc)
		}},
		{"wrong commit", func(t *testing.T, path string, valid []byte) {
			var doc map[string]any
			if err := json.Unmarshal(valid, &doc); err != nil {
				t.Fatal(err)
			}
			doc["commit"] = strings.Repeat("a", 40)
			writeTestJSON(t, path, doc)
		}},
		{"entry path set differs from ls-tree", func(t *testing.T, path string, valid []byte) {
			var doc map[string]any
			if err := json.Unmarshal(valid, &doc); err != nil {
				t.Fatal(err)
			}
			entries, _ := doc["entries"].([]any)
			if len(entries) == 0 {
				t.Fatal("fixture index has no entries")
			}
			doc["entries"] = entries[1:]
			writeTestJSON(t, path, doc)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.corrupt(t, cachePath, valid)
			got := captureOutputs(t, openBranchStore(t, repo, g))
			if !reflect.DeepEqual(got, expected) {
				t.Errorf("output after %s differs from the clean run", tc.name)
			}
			// The rebuild wrote a valid cache back.
			var doc indexFile
			data, err := os.ReadFile(cachePath)
			if err != nil {
				t.Fatalf("cache not written after rebuild: %v", err)
			}
			if err := json.Unmarshal(data, &doc); err != nil || doc.SchemaVersion != indexSchemaVersion {
				t.Errorf("cache after rebuild is not valid: %v (%s)", err, data)
			}
		})
	}

	t.Run("unwritable cache directory", func(t *testing.T) {
		repo2 := gitRepo(t)
		s2, g2 := newGitBackedStore(t, repo2)
		if _, err := s2.CreateIssue("Ticket", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false); err != nil {
			t.Fatal(err)
		}
		if err := s2.Commit("seed"); err != nil {
			t.Fatal(err)
		}
		common, err := g2.CommonDir()
		if err != nil {
			t.Fatal(err)
		}
		// A regular file where the cache directory would go makes MkdirAll fail.
		if err := os.WriteFile(filepath.Join(common, "dingles"), []byte("blocked"), 0o644); err != nil {
			t.Fatal(err)
		}
		issues, err := openBranchStore(t, repo2, g2).ListIssues()
		if err != nil {
			t.Fatalf("an unwritable cache must not fail a command: %v", err)
		}
		if len(issues) != 1 {
			t.Errorf("got %d issues, want 1", len(issues))
		}
	})
}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeTestJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, data)
}

// TestIndexConcurrentBuilders verifies concurrent builders of one commit all
// succeed and leave a valid cache behind: the rename is atomic and the bytes
// are a pure function of the commit, so no lock is needed.
func TestIndexConcurrentBuilders(t *testing.T) {
	_, g, repo := populatedStore(t)
	expected := captureOutputs(t, openBranchStore(t, repo, g))
	cachePath := indexCachePath(t, g)
	if err := os.Remove(cachePath); err != nil {
		t.Fatal(err)
	}

	const builders = 8
	var wg sync.WaitGroup
	errs := make([]error, builders)
	outs := make([]string, builders)
	for i := 0; i < builders; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s, err := New(filepath.Join(repo, ".dingles"), types.ModeBranch, g)
			if err != nil {
				errs[i] = err
				return
			}
			issues, err := s.ListIssues()
			if err != nil {
				errs[i] = err
				return
			}
			data, _ := json.Marshal(issues)
			outs[i] = string(data)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("builder %d failed: %v", i, err)
		}
		if outs[i] != expected["list"] {
			t.Errorf("builder %d returned a different list", i)
		}
	}
	var doc indexFile
	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("no cache written by concurrent builders: %v", err)
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("cache written by concurrent builders is invalid: %v", err)
	}
}

// TestIndexCleanupRemovesOldEntries verifies a cache write removes entries
// older than the fixed age and keeps recent ones.
func TestIndexCleanupRemovesOldEntries(t *testing.T) {
	_, g, repo := populatedStore(t)
	indexed := openBranchStore(t, repo, g)
	if _, err := indexed.ListIssues(); err != nil {
		t.Fatal(err)
	}
	cachePath := indexCachePath(t, g)
	dir := filepath.Dir(cachePath)

	oldPath := filepath.Join(dir, strings.Repeat("a", 40)+".json")
	freshPath := filepath.Join(dir, strings.Repeat("b", 40)+".json")
	writeTestFile(t, oldPath, []byte("{}"))
	writeTestFile(t, freshPath, []byte("{}"))
	oldTime := time.Now().Add(-indexMaxAge - 24*time.Hour)
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	// Force a miss so a write happens and runs the cleanup.
	if err := os.Remove(cachePath); err != nil {
		t.Fatal(err)
	}
	if _, err := openBranchStore(t, repo, g).ListIssues(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Errorf("old index entry was not cleaned up: %v", err)
	}
	if _, err := os.Stat(freshPath); err != nil {
		t.Errorf("recent index entry was removed: %v", err)
	}
}

// TestWritePathsDoNotReadTheIndex verifies a damaged cache never blocks or
// changes a ticket write: Commit builds its tree from the working copy.
func TestWritePathsDoNotReadTheIndex(t *testing.T) {
	_, g, repo := populatedStore(t)
	indexed := openBranchStore(t, repo, g)
	if _, err := indexed.ListIssues(); err != nil {
		t.Fatal(err)
	}
	cachePath := indexCachePath(t, g)
	writeTestFile(t, cachePath, []byte("corrupt"))

	s := openBranchStore(t, repo, g)
	created, err := s.CreateIssue("Written with a broken cache", "", types.TypeTask, types.PriorityP1, "", "", nil, nil, false)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if err := s.Commit("create " + created.ID); err != nil {
		t.Fatalf("commit failed: %v", err)
	}
	issues, err := openBranchStore(t, repo, g).ListIssues()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, issue := range issues {
		if issue.ID == created.ID {
			found = true
		}
	}
	if !found {
		t.Error("the created ticket is missing after the commit")
	}
}
