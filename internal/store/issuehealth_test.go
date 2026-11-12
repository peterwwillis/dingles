package store

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/types"
)

// TestIssueFindingsReportsEachDanglingEdge verifies every unresolvable
// reference is its own finding and carries a command that repairs it. A
// dependency on a missing issue can never become ready, so silence there is the
// bug: nothing else in dingles would ever mention it.
func TestIssueFindingsReportsEachDanglingEdge(t *testing.T) {
	issues := []*types.Issue{
		{ID: "a", Status: types.StatusOpen, DependsOn: []string{"ghost"}},
		{ID: "b", Status: types.StatusOpen, DependsOn: []string{"b"}},
		{ID: "c", Status: types.StatusOpen, Parent: "ghost"},
		{ID: "d", Status: types.StatusOpen, DependsOn: []string{"a"}, Parent: "a"},
	}

	findings := issueFindings(issues)

	byCode := make(map[FindingCode][]Finding)
	for _, finding := range findings {
		if finding.Severity != SeverityWarning {
			t.Errorf("%s finding severity = %q, want warning", finding.Code, finding.Severity)
		}
		byCode[finding.Code] = append(byCode[finding.Code], finding)
	}

	dangling := byCode[FindingDanglingDependency]
	if len(dangling) != 2 {
		t.Fatalf("got %d dangling-dependency findings, want 2: %+v", len(dangling), dangling)
	}
	if !strings.Contains(dangling[0].Repair, "dingles dep remove a ghost") {
		t.Errorf("dangling repair = %q, want a runnable dep remove", dangling[0].Repair)
	}
	if !strings.Contains(dangling[1].Repair, "dingles dep remove b b") {
		t.Errorf("self-dependency repair = %q, want a runnable dep remove", dangling[1].Repair)
	}

	parents := byCode[FindingUnknownParent]
	if len(parents) != 1 {
		t.Fatalf("got %d unknown-parent findings, want 1: %+v", len(parents), parents)
	}
	if !strings.Contains(parents[0].Message, "c has parent ghost") {
		t.Errorf("unknown-parent message = %q", parents[0].Message)
	}

	// d resolves completely: a exists as a dependency and as a parent.
	for _, finding := range findings {
		if strings.Contains(finding.Message, "d ") {
			t.Errorf("resolvable issue d reported: %+v", finding)
		}
	}
}

// TestIssueFindingsIsQuietWhenEverythingResolves pins the healthy case: any
// finding here would make `dingles status` warn on a correct store.
func TestIssueFindingsIsQuietWhenEverythingResolves(t *testing.T) {
	issues := []*types.Issue{
		{ID: "a", Status: types.StatusOpen},
		{ID: "b", Status: types.StatusOpen, DependsOn: []string{"a"}, Parent: "a"},
	}
	if findings := issueFindings(issues); len(findings) != 0 {
		t.Fatalf("resolvable set reported findings: %+v", findings)
	}
}

// TestBranchStoreHealthAndRepairClearUnresolvableReferences proves the finding
// and its repair agree: doctor is told there is a dangling dependency, and the
// pass it runs removes exactly that edge and the unknown parent, leaving the
// resolvable references untouched.
func TestBranchStoreHealthAndRepairClearUnresolvableReferences(t *testing.T) {
	repo := gitRepo(t)
	s, _ := newGitBackedStore(t, repo)
	ignoreIssueCache(t, repo)

	keep, err := s.CreateIssue("Keep", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, true)
	if err != nil {
		t.Fatalf("create keep: %v", err)
	}
	broken, err := s.CreateIssue("Broken", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, true)
	if err != nil {
		t.Fatalf("create broken: %v", err)
	}
	orphan, err := s.CreateIssue("Orphan", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, true)
	if err != nil {
		t.Fatalf("create orphan: %v", err)
	}
	if err := s.Commit("dingles: seed"); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Write the unresolvable state the way a hand-edited file or a deleted
	// issue would leave it.
	brokenIssue, err := s.GetIssue(broken.ID)
	if err != nil {
		t.Fatalf("get broken: %v", err)
	}
	brokenIssue.DependsOn = []string{keep.ID, "ding-ghost"}
	brokenIssue.Parent = "ding-ghost"
	brokenIssue.Hash = brokenIssue.CalculateHash()
	if err := s.writeIssue(brokenIssue); err != nil {
		t.Fatalf("write broken: %v", err)
	}
	orphanIssue, err := s.GetIssue(orphan.ID)
	if err != nil {
		t.Fatalf("get orphan: %v", err)
	}
	orphanIssue.DependsOn = []string{keep.ID}
	orphanIssue.Hash = orphanIssue.CalculateHash()
	if err := s.writeIssue(orphanIssue); err != nil {
		t.Fatalf("write orphan: %v", err)
	}

	health, err := s.Health()
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	var dangling, unknownParent int
	for _, finding := range health.Findings {
		switch finding.Code {
		case FindingDanglingDependency:
			dangling++
		case FindingUnknownParent:
			unknownParent++
		}
	}
	if dangling != 1 || unknownParent != 1 {
		t.Fatalf("health reported %d dangling and %d unknown-parent findings, want 1 and 1: %+v",
			dangling, unknownParent, health.Findings)
	}

	report, err := s.Repair(RepairOptions{})
	if err != nil {
		t.Fatalf("Repair: %v", err)
	}
	var action string
	for _, result := range report.Results {
		if result.Code == FindingDanglingDependency {
			if result.Err != nil {
				t.Fatalf("reference repair failed: %v", result.Err)
			}
			action = result.Action
		}
	}
	for _, want := range []string{"dropped dependency on ding-ghost", "cleared parent ding-ghost"} {
		if !strings.Contains(action, want) {
			t.Errorf("repair action %q does not mention %q", action, want)
		}
	}
	if strings.Contains(action, "dropped dependency on "+keep.ID) {
		t.Errorf("repair removed a resolvable dependency: %q", action)
	}

	repaired, err := s.GetIssue(broken.ID)
	if err != nil {
		t.Fatalf("get repaired: %v", err)
	}
	if len(repaired.DependsOn) != 1 || repaired.DependsOn[0] != keep.ID {
		t.Errorf("depends_on = %v, want [%s]", repaired.DependsOn, keep.ID)
	}
	if repaired.Parent != "" {
		t.Errorf("parent = %q, want empty", repaired.Parent)
	}

	// Everything resolvable survives, so a second pass finds nothing to do.
	after, err := s.Health()
	if err != nil {
		t.Fatalf("Health after repair: %v", err)
	}
	for _, finding := range after.Findings {
		if finding.Code == FindingDanglingDependency || finding.Code == FindingUnknownParent {
			t.Errorf("reference finding survived repair: %+v", finding)
		}
	}
}

// TestJSONLStoreRepairClearsUnresolvableReferences proves the current-mode
// repair goes through the event log: the cleared dependency is an ordinary
// update event, so the history still shows it was there.
func TestJSONLStoreRepairClearsUnresolvableReferences(t *testing.T) {
	dir := t.TempDir()
	raw, err := New(filepath.Join(dir, ".dingles"), types.ModeJSONL, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	s := raw.(*JSONLStore)

	keep, err := s.CreateIssue("Keep", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatalf("create keep: %v", err)
	}
	broken, err := s.CreateIssue("Broken", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, false)
	if err != nil {
		t.Fatalf("create broken: %v", err)
	}
	broken.DependsOn = []string{keep.ID, "ding-ghost"}
	broken.Hash = broken.CalculateHash()
	if err := s.appendEvent("update", broken, nil); err != nil {
		t.Fatalf("append update: %v", err)
	}

	health, err := s.Health()
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	found := false
	for _, finding := range health.Findings {
		if finding.Code == FindingDanglingDependency {
			found = true
		}
	}
	if !found {
		t.Fatalf("health did not report the dangling dependency: %+v", health.Findings)
	}

	report, err := s.Repair(RepairOptions{})
	if err != nil {
		t.Fatalf("Repair: %v", err)
	}
	repaired := false
	for _, result := range report.Results {
		if result.Code == FindingDanglingDependency {
			if result.Err != nil {
				t.Fatalf("reference repair failed: %v", result.Err)
			}
			repaired = true
		}
	}
	if !repaired {
		t.Fatalf("repair skipped the dangling dependency: %+v", report.Results)
	}

	issue, err := s.GetIssue(broken.ID)
	if err != nil {
		t.Fatalf("GetIssue: %v", err)
	}
	if len(issue.DependsOn) != 1 || issue.DependsOn[0] != keep.ID {
		t.Errorf("depends_on = %v, want [%s]", issue.DependsOn, keep.ID)
	}
}

// TestIdentityFindingsPredictsAnUncommittableRepo verifies doctor warns before
// a write fails: an empty git identity means the commit dingles makes next will
// be rejected, after the issue change was already made.
func TestIdentityFindingsPredictsAnUncommittableRepo(t *testing.T) {
	if findings := identityFindings(nil); len(findings) != 0 {
		t.Fatalf("nil git client reported findings: %+v", findings)
	}

	repo := gitRepo(t)
	gitClient, err := git.New(repo)
	if err != nil {
		t.Fatalf("git.New: %v", err)
	}
	if findings := identityFindings(gitClient); len(findings) != 0 {
		t.Fatalf("configured repo reported findings: %+v", findings)
	}

	for _, key := range []string{"user.name", "user.email"} {
		cmd := exec.Command("git", "-C", repo, "config", "--unset", key)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("unset %s: %v\n%s", key, err, out)
		}
	}
	// A local config is required for git to still be usable as a repo; an
	// empty HOME keeps a global identity from answering for it.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	findings := identityFindings(gitClient)
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1: %+v", len(findings), findings)
	}
	if findings[0].Code != FindingMissingGitIdentity {
		t.Errorf("code = %q, want %q", findings[0].Code, FindingMissingGitIdentity)
	}
	if !strings.Contains(findings[0].Message, "user.name") || !strings.Contains(findings[0].Message, "user.email") {
		t.Errorf("message must name both missing keys: %q", findings[0].Message)
	}
	if !strings.Contains(findings[0].Repair, "git config") {
		t.Errorf("repair = %q, want a git config command", findings[0].Repair)
	}
}
