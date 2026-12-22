package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/types"
)

// driftedBranchStore returns a branch-mode store whose repository looks like one
// written by a pre-2.1 dingles: the issue cache is tracked on the code branch,
// nothing ignores it, the config is on the old schema, and a current-mode event
// log was left behind. That is the state every routine repair targets
// (ding-c191b8a7).
func driftedBranchStore(t *testing.T) (*BranchStore, string) {
	t.Helper()
	repo := gitRepo(t)
	s, _ := newGitBackedStore(t, repo)

	if _, err := s.CreateIssue("Stored issue", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, true); err != nil {
		t.Fatalf("failed to create issue: %v", err)
	}
	if err := s.Commit("dingles: create issue"); err != nil {
		t.Fatalf("failed to commit: %v", err)
	}

	runGit(t, repo, "add", "-f", ".dingles/issues")
	runGit(t, repo, "commit", "-m", "sweep the issue cache into the code branch")
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".dingles", "events.jsonl"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	legacy := `{"mode":"branch","issues_branch":"issues","auto_sync":false}`
	if err := os.WriteFile(s.configPath, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	gitClient, err := git.New(repo)
	if err != nil {
		t.Fatalf("failed to open git repo: %v", err)
	}
	reopened, err := New(s.basePath, types.ModeBranch, gitClient)
	if err != nil {
		t.Fatalf("failed to reopen store: %v", err)
	}
	return reopened.(*BranchStore), repo
}

// TestBranchStoreRepairRoutine verifies the routine repairs fix the storage drift
// without touching issue data, moving refs, or rewriting the config file. The
// config finding is reported and declined: regenerating config.json would drop
// every key this build does not know (ding-c191b8a7, ding-ed914abe).
func TestBranchStoreRepairRoutine(t *testing.T) {
	s, repo := driftedBranchStore(t)

	before := s.branchTip(t, "issues")
	legacy := `{"mode":"branch","issues_branch":"issues","auto_sync":false}`

	report, err := s.Repair(RepairOptions{})
	if err != nil {
		t.Fatalf("Repair failed: %v", err)
	}
	if err := report.Failed(); err != nil {
		t.Fatalf("a routine repair failed: %v", err)
	}

	applied, declined := 0, 0
	for _, result := range report.Results {
		if result.Action == "" {
			t.Errorf("%s reported no action", result.Code)
		}
		if result.Skipped {
			if result.Code != FindingLegacyConfig {
				t.Errorf("%s was skipped but needs no flag: %+v", result.Code, result)
			}
			declined++
			continue
		}
		applied++
	}
	if applied != 3 {
		t.Errorf("expected 3 applied repairs, got %d: %+v", applied, report.Results)
	}
	if declined != 1 {
		t.Errorf("expected the config repair to be declined exactly once, got %d: %+v", declined, report.Results)
	}

	// The issue data is still on disk: the cache was untracked, not deleted.
	var issueFiles int
	filepath.Walk(filepath.Join(s.basePath, "issues"), func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(path, ".json") {
			issueFiles++
		}
		return nil
	})
	if issueFiles == 0 {
		t.Error("repair deleted the issue working copy instead of untracking it")
	}

	// Untracking is an index operation: no ref moved.
	if after := s.branchTip(t, "issues"); after != before {
		t.Errorf("routine repair moved the storage branch: %s -> %s", before, after)
	}

	// The config file is byte-identical: a repair never regenerates it.
	if data, err := os.ReadFile(s.configPath); err != nil || string(data) != legacy {
		t.Fatalf("repair rewrote the config file: %v\n%s", err, data)
	}

	health, err := s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	findings := findingsByCode(health)
	if len(findings) != 1 {
		t.Errorf("only the config finding should survive the repair: %+v", health.Findings)
	}
	if finding, ok := findings[FindingLegacyConfig]; !ok {
		t.Errorf("the config finding disappeared after a repair that must not touch it: %+v", health.Findings)
	} else if finding.Severity != SeverityWarning {
		t.Errorf("legacy config should stay a warning, got %q", finding.Severity)
	}

	// The .gitignore entries are in place.
	ignore, err := os.ReadFile(filepath.Join(repo, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{".dingles/issues", ".dingles/state.json"} {
		if !strings.Contains(string(ignore), want) {
			t.Errorf(".gitignore is missing %q:\n%s", want, ignore)
		}
	}

	// A second pass changes nothing at all.
	second, err := s.Repair(RepairOptions{})
	if err != nil {
		t.Fatalf("second Repair failed: %v", err)
	}
	for _, result := range second.Results {
		if !result.Skipped {
			t.Errorf("repair is not idempotent, second pass did: %+v", result)
		}
	}
	if data, err := os.ReadFile(s.configPath); err != nil || string(data) != legacy {
		t.Fatalf("second repair rewrote the config file: %v\n%s", err, data)
	}
}

// branchTip reads a branch tip through the store's git client.
func (s *BranchStore) branchTip(t *testing.T, branch string) string {
	t.Helper()
	tip, err := s.git.ResolveCommit("refs/heads/" + branch)
	if err != nil {
		return ""
	}
	return tip
}

// TestBranchStoreRepairMissingBranch verifies the storage branch is only created
// when ref surgery is allowed, and that creating it stores the issues.
func TestBranchStoreRepairMissingBranch(t *testing.T) {
	repo := gitRepo(t)
	s, _ := newGitBackedStore(t, repo)
	ignoreIssueCache(t, repo)
	if _, err := s.CreateIssue("Only in the cache", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, true); err != nil {
		t.Fatalf("failed to create issue: %v", err)
	}
	runGit(t, repo, "update-ref", "-d", "refs/heads/issues")

	// Without --fix-branches nothing is moved, and the result says why.
	report, err := s.Repair(RepairOptions{})
	if err != nil {
		t.Fatalf("Repair failed: %v", err)
	}
	if len(report.Results) != 1 || !report.Results[0].Skipped {
		t.Fatalf("expected one skipped branch repair, got %+v", report.Results)
	}
	if !strings.Contains(report.Results[0].Action, "--fix-branches") {
		t.Errorf("skipped result should name the flag: %+v", report.Results[0])
	}
	if s.branchTip(t, "issues") != "" {
		t.Fatal("routine repair created a branch without --fix-branches")
	}

	// With it, the branch is created from the working copy and holds the issue.
	report, err = s.Repair(RepairOptions{Branches: true})
	if err != nil {
		t.Fatalf("Repair failed: %v", err)
	}
	if err := report.Failed(); err != nil {
		t.Fatalf("branch repair failed: %v", err)
	}
	tip := s.branchTip(t, "issues")
	if tip == "" {
		t.Fatal("storage branch was not created")
	}
	paths, err := s.git.TreePaths("refs/heads/issues")
	if err != nil {
		t.Fatalf("failed to read the new branch: %v", err)
	}
	if len(paths) != 1 || !strings.HasPrefix(paths[0], ".dingles/issues/") {
		t.Errorf("new storage branch should hold the issues only: %v", paths)
	}

	health, err := s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	if !health.Healthy() {
		t.Errorf("drift survived the branch repair: %+v", health.Findings)
	}
}

// TestBranchStoreRepairMissingBranchEmptyWorkingCopy verifies the storage
// branch is created even when the working copy holds no tickets: a new
// branch-mode repository has an empty branch, not a missing one.
func TestBranchStoreRepairMissingBranchEmptyWorkingCopy(t *testing.T) {
	repo := gitRepo(t)
	s, _ := newGitBackedStore(t, repo)
	ignoreIssueCache(t, repo)
	runGit(t, repo, "update-ref", "-d", "refs/heads/issues")

	health, err := s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	if _, ok := findingsByCode(health)[FindingMissingStorageBranch]; !ok {
		t.Fatalf("missing storage branch not reported: %+v", health.Findings)
	}

	report, err := s.Repair(RepairOptions{Branches: true})
	if err != nil {
		t.Fatalf("Repair failed: %v", err)
	}
	if err := report.Failed(); err != nil {
		t.Fatalf("branch repair failed: %v", err)
	}
	if len(report.Results) != 1 || report.Results[0].Skipped || report.Results[0].Action == "" {
		t.Fatalf("expected one applied branch repair, got %+v", report.Results)
	}
	if s.branchTip(t, "issues") == "" {
		t.Fatal("storage branch was not created from an empty working copy")
	}

	health, err = s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	if !health.Healthy() {
		t.Errorf("missing storage branch survived the repair: %+v", health.Findings)
	}
}

// TestBranchStoreRepairTrimsBranchWithCode verifies a storage branch left on a
// code commit is made issues-only, with the old tip preserved as a backup ref
// and the history kept (the new commit's parent is the old tip).
func TestBranchStoreRepairTrimsBranchWithCode(t *testing.T) {
	repo := gitRepo(t)
	s, _ := newGitBackedStore(t, repo)
	ignoreIssueCache(t, repo)
	if _, err := s.CreateIssue("Stored issue", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, true); err != nil {
		t.Fatalf("failed to create issue: %v", err)
	}
	if err := s.Commit("dingles: create issue"); err != nil {
		t.Fatalf("failed to commit: %v", err)
	}

	// What a pre-2.1 version left: the storage branch points at a code commit.
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "main.go")
	runGit(t, repo, "commit", "-m", "code")
	runGit(t, repo, "update-ref", "refs/heads/issues", "HEAD")
	oldTip, err := s.git.ResolveCommit("refs/heads/issues")
	if err != nil {
		t.Fatal(err)
	}

	report, err := s.Repair(RepairOptions{Branches: true})
	if err != nil {
		t.Fatalf("Repair failed: %v", err)
	}
	if err := report.Failed(); err != nil {
		t.Fatalf("branch repair failed: %v", err)
	}

	newTip, err := s.git.ResolveCommit("refs/heads/issues")
	if err != nil {
		t.Fatal(err)
	}
	if newTip == oldTip {
		t.Fatal("storage branch was not trimmed")
	}

	paths, err := s.git.TreePaths("refs/heads/issues")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if !strings.HasPrefix(path, ".dingles/issues/") {
			t.Errorf("storage branch still carries %q", path)
		}
	}

	// History is not rewritten: the old tip is the new commit's parent.
	out, err := s.git.ResolveCommit(newTip + "^")
	if err != nil {
		t.Fatalf("new storage commit has no parent: %v", err)
	}
	if out != oldTip {
		t.Errorf("trimming rewrote history: parent = %s, want %s", out, oldTip)
	}

	// The old tip is preserved under refs/dingles/backup/.
	backups := runGitOutput(t, repo, "for-each-ref", "--format=%(refname) %(objectname)", "refs/dingles/backup")
	if !strings.Contains(backups, oldTip) {
		t.Errorf("no backup ref points at the old tip %s:\n%s", oldTip, backups)
	}

	// The working tree still has its code: only the branch was trimmed.
	if _, err := os.Stat(filepath.Join(repo, "main.go")); err != nil {
		t.Errorf("trimming the storage branch touched the working tree: %v", err)
	}
}

// TestBranchStoreRepairNeverPushes verifies doctor's promise: a repair pass
// leaves a configured remote byte-identical.
func TestBranchStoreRepairNeverPushes(t *testing.T) {
	// gitRepo is what skips git-backed tests when git is not installed, so it
	// must come before any other git work in the test.
	repo := gitRepo(t)

	originDir := t.TempDir()
	runGitIn(t, originDir, "init", "--bare", "-b", "main")

	s, _ := newGitBackedStore(t, repo)
	if _, err := s.CreateIssue("Stored issue", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, true); err != nil {
		t.Fatalf("failed to create issue: %v", err)
	}
	if err := s.Commit("dingles: create issue"); err != nil {
		t.Fatalf("failed to commit: %v", err)
	}
	runGit(t, repo, "remote", "add", "origin", originDir)
	runGit(t, repo, "push", originDir, "main", "issues")

	before := runGitOutput(t, originDir, "for-each-ref", "--format=%(refname) %(objectname)")

	// Arm every repair, including the branch ones, then repair.
	runGit(t, repo, "add", "-f", ".dingles/issues")
	runGit(t, repo, "commit", "-m", "sweep the cache")
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "main.go")
	runGit(t, repo, "commit", "-m", "code")
	runGit(t, repo, "update-ref", "refs/heads/issues", "HEAD")

	if _, err := s.Repair(RepairOptions{Branches: true}); err != nil {
		t.Fatalf("Repair failed: %v", err)
	}

	after := runGitOutput(t, originDir, "for-each-ref", "--format=%(refname) %(objectname)")
	if before != after {
		t.Errorf("doctor pushed to the remote:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// runGitIn runs git in an arbitrary directory (for bare origins).
func runGitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
}

// runGitOutput runs a read-only git command and returns its output.
func runGitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return string(out)
}
