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

// findingsByCode indexes a report by finding code, which is what the checks
// below assert on: a message is prose, a code is the contract.
func findingsByCode(report HealthReport) map[FindingCode]Finding {
	byCode := make(map[FindingCode]Finding, len(report.Findings))
	for _, finding := range report.Findings {
		byCode[finding.Code] = finding
	}
	return byCode
}

// ignoreIssueCache writes the .gitignore entries that keep the issue working
// copy out of the code branch, as `dingles init --mode branch` does.
func ignoreIssueCache(t *testing.T, repo string) {
	t.Helper()
	content := ".dingles/issues\n.dingles/state.json\n"
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runGit runs git in repo and fails the test on error.
func runGit(t *testing.T, repo string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
}

// healthyBranchStore returns a branch store whose working copy is ignored and
// committed, i.e. a repository with nothing to report.
func healthyBranchStore(t *testing.T) (*BranchStore, string) {
	t.Helper()
	repo := gitRepo(t)
	s, _ := newGitBackedStore(t, repo)
	ignoreIssueCache(t, repo)
	if _, err := s.CreateIssue("Stored issue", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, true); err != nil {
		t.Fatalf("failed to create issue: %v", err)
	}
	if err := s.Commit("dingles: create issue"); err != nil {
		t.Fatalf("failed to commit: %v", err)
	}
	return s, repo
}

// TestBranchStoreHealthHealthy verifies a correct branch-mode repository
// reports nothing at all (ding-04413c9f).
func TestBranchStoreHealthHealthy(t *testing.T) {
	s, _ := healthyBranchStore(t)

	report, err := s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	if !report.Healthy() {
		t.Fatalf("healthy repository reported findings: %+v", report.Findings)
	}
	if report.Mode != types.ModeBranch || report.StorageBranch != "issues" {
		t.Errorf("report should name the mode and branch: %+v", report)
	}
}

// TestBranchStoreHealthTrackedCache verifies the exact condition found in the
// Reinvestment repository: the issue working copy tracked on a code branch.
func TestBranchStoreHealthTrackedCache(t *testing.T) {
	s, repo := healthyBranchStore(t)

	runGit(t, repo, "add", "-f", ".dingles/issues")
	runGit(t, repo, "commit", "-m", "sweep the issue cache into the code branch")

	report, err := s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	finding, ok := findingsByCode(report)[FindingTrackedIssueCache]
	if !ok {
		t.Fatalf("tracked issue cache not reported: %+v", report.Findings)
	}
	if finding.Severity != SeverityWarning {
		t.Errorf("tracked cache should be a warning, got %q", finding.Severity)
	}
	if !strings.Contains(finding.Repair, "dingles doctor --fix") {
		t.Errorf("repair should name the command that fixes it: %q", finding.Repair)
	}
}

// TestBranchStoreHealthMissingIgnoreEntries verifies an un-ignored working copy
// is reported, because that is what makes `git add -A` stage issue files.
func TestBranchStoreHealthMissingIgnoreEntries(t *testing.T) {
	repo := gitRepo(t)
	s, _ := newGitBackedStore(t, repo)

	report, err := s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	finding, ok := findingsByCode(report)[FindingMissingIgnoreEntries]
	if !ok {
		t.Fatalf("missing ignore entries not reported: %+v", report.Findings)
	}
	if finding.Severity != SeverityWarning {
		t.Errorf("missing ignore entries should be a warning, got %q", finding.Severity)
	}

	// With the entries in place the finding disappears.
	ignoreIssueCache(t, repo)
	report, err = s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	if _, ok := findingsByCode(report)[FindingMissingIgnoreEntries]; ok {
		t.Errorf("ignore entries were added but still reported: %+v", report.Findings)
	}
}

// TestBranchStoreHealthStorageBranchProblems verifies a missing storage branch
// and a storage branch that still carries code are both reported.
func TestBranchStoreHealthStorageBranchProblems(t *testing.T) {
	t.Run("MissingStorageBranch", func(t *testing.T) {
		repo := gitRepo(t)
		s, _ := newGitBackedStore(t, repo)
		ignoreIssueCache(t, repo)
		runGit(t, repo, "update-ref", "-d", "refs/heads/issues")

		report, err := s.Health()
		if err != nil {
			t.Fatalf("Health failed: %v", err)
		}
		finding, ok := findingsByCode(report)[FindingMissingStorageBranch]
		if !ok {
			t.Fatalf("missing storage branch not reported: %+v", report.Findings)
		}
		if finding.Severity != SeverityWarning {
			t.Errorf("missing storage branch should be a warning, got %q", finding.Severity)
		}
	})

	t.Run("StorageBranchCarriesCode", func(t *testing.T) {
		repo := gitRepo(t)
		s, _ := newGitBackedStore(t, repo)
		ignoreIssueCache(t, repo)

		// What a pre-2.1 version left behind: the storage branch points at a
		// commit whose tree still contains code files.
		if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit(t, repo, "add", "main.go")
		runGit(t, repo, "commit", "-m", "code")
		runGit(t, repo, "update-ref", "refs/heads/issues", "HEAD")

		report, err := s.Health()
		if err != nil {
			t.Fatalf("Health failed: %v", err)
		}
		finding, ok := findingsByCode(report)[FindingStorageBranchHasCode]
		if !ok {
			t.Fatalf("code-carrying storage branch not reported: %+v", report.Findings)
		}
		if finding.Severity != SeverityInfo {
			t.Errorf("a code-carrying storage branch self-heals, so it should be info, got %q", finding.Severity)
		}
	})
}

// TestBranchStoreHealthStrayEventLog verifies the leftover current-mode event
// log is reported in branch mode.
func TestBranchStoreHealthStrayEventLog(t *testing.T) {
	s, _ := healthyBranchStore(t)

	eventsFile := filepath.Join(s.basePath, "events.jsonl")
	if err := os.WriteFile(eventsFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	if _, ok := findingsByCode(report)[FindingStrayEventLog]; !ok {
		t.Fatalf("stray event log not reported: %+v", report.Findings)
	}
}

// TestBranchStoreHealthPendingChanges verifies uncommitted issue changes are
// reported as information, not as a warning: an uncommitted change is normal
// workflow and must not make every command noisy.
func TestBranchStoreHealthPendingChanges(t *testing.T) {
	s, _ := healthyBranchStore(t)

	if _, err := s.CreateIssue("Not committed", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, true); err != nil {
		t.Fatalf("failed to create issue: %v", err)
	}

	report, err := s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	finding, ok := findingsByCode(report)[FindingPendingChanges]
	if !ok {
		t.Fatalf("pending changes not reported: %+v", report.Findings)
	}
	if finding.Severity != SeverityInfo {
		t.Errorf("pending changes should be info, got %q", finding.Severity)
	}
	if len(report.Warnings()) != 0 {
		t.Errorf("pending changes must not reach the per-command warning: %+v", report.Warnings())
	}
}

// TestBranchStoreHealthLegacyConfig verifies an older config schema is reported
// for both stores: it is the one invariant that does not depend on the mode.
func TestBranchStoreHealthLegacyConfig(t *testing.T) {
	repo := gitRepo(t)
	s, gitClient := newGitBackedStore(t, repo)
	ignoreIssueCache(t, repo)

	legacy := `{"mode":"branch","issues_branch":"issues","auto_sync":false}`
	if err := os.WriteFile(s.configPath, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(s.basePath, types.ModeBranch, gitClient)
	if err != nil {
		t.Fatalf("failed to reopen store: %v", err)
	}

	report, err := reopened.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	finding, ok := findingsByCode(report)[FindingLegacyConfig]
	if !ok {
		t.Fatalf("legacy config not reported: %+v", report.Findings)
	}
	if finding.Severity != SeverityWarning {
		t.Errorf("legacy config should be a warning, got %q", finding.Severity)
	}

	t.Run("CurrentModeToo", func(t *testing.T) {
		gitClient, err := git.New(repo)
		if err != nil {
			t.Fatalf("failed to open git repo: %v", err)
		}
		jsonlPath := filepath.Join(t.TempDir(), ".dingles")
		if _, err := New(jsonlPath, types.ModeCurrent, gitClient); err != nil {
			t.Fatalf("failed to open current-mode store: %v", err)
		}
		if err := os.WriteFile(filepath.Join(jsonlPath, "config.json"), []byte(`{"mode":"current"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		reopenedCurrent, err := New(jsonlPath, types.ModeCurrent, gitClient)
		if err != nil {
			t.Fatalf("failed to reopen current-mode store: %v", err)
		}
		report, err := reopenedCurrent.Health()
		if err != nil {
			t.Fatalf("Health failed: %v", err)
		}
		if _, ok := findingsByCode(report)[FindingLegacyConfig]; !ok {
			t.Errorf("legacy config not reported in current mode: %+v", report.Findings)
		}
	})
}

// TestJSONLStoreHealthCurrentModeIsQuiet verifies current mode makes no claim
// about a branch: issues living on the working branch is the point there.
func TestJSONLStoreHealthCurrentModeIsQuiet(t *testing.T) {
	repo := gitRepo(t)
	gitClient, err := git.New(repo)
	if err != nil {
		t.Fatalf("failed to open git repo: %v", err)
	}
	dinglesPath := filepath.Join(repo, ".dingles")
	s, err := New(dinglesPath, types.ModeCurrent, gitClient)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}

	report, err := s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	if !report.Healthy() {
		t.Errorf("current mode reported findings: %+v", report.Findings)
	}
	if report.Mode != types.ModeCurrent {
		t.Errorf("report mode = %q, want current", report.Mode)
	}
}

// TestBranchStoreHealthSchemaAhead verifies a config written by a newer dingles
// is reported as a warning in both storage modes, naming both versions
// (ding-ed914abe). It is the mirror image of legacy-config: this build may
// ignore options it does not know, so the file must never be rewritten.
func TestBranchStoreHealthSchemaAhead(t *testing.T) {
	repo := gitRepo(t)
	s, gitClient := newGitBackedStore(t, repo)
	ignoreIssueCache(t, repo)

	ahead := `{"schema_version":99,"storage_mode":"branch","issues_branch":"issues"}`
	if err := os.WriteFile(s.configPath, []byte(ahead), 0o644); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(s.basePath, types.ModeBranch, gitClient)
	if err != nil {
		t.Fatalf("failed to reopen store: %v", err)
	}

	report, err := reopened.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	findings := findingsByCode(report)
	finding, ok := findings[FindingSchemaAhead]
	if !ok {
		t.Fatalf("a newer config is not reported: %+v", report.Findings)
	}
	if finding.Severity != SeverityWarning {
		t.Errorf("schema-ahead should be a warning, got %q", finding.Severity)
	}
	for _, want := range []string{"99", "2"} {
		if !strings.Contains(finding.Message, want) {
			t.Errorf("message should name version %s: %s", want, finding.Message)
		}
	}
	if !strings.Contains(finding.Repair, "upgrade") {
		t.Errorf("repair should say to upgrade dingles: %s", finding.Repair)
	}
	if _, ok := findings[FindingLegacyConfig]; ok {
		t.Errorf("a newer config must not also be reported as legacy: %+v", report.Findings)
	}

	// The warning is what the per-command stderr notice prints.
	warnings := report.Warnings()
	if len(warnings) != 1 || warnings[0].Code != FindingSchemaAhead {
		t.Errorf("schema-ahead should be the only warning on an otherwise clean repo: %+v", warnings)
	}

	t.Run("CurrentModeToo", func(t *testing.T) {
		gitClient, err := git.New(repo)
		if err != nil {
			t.Fatalf("failed to open git repo: %v", err)
		}
		jsonlPath := filepath.Join(t.TempDir(), ".dingles")
		if _, err := New(jsonlPath, types.ModeCurrent, gitClient); err != nil {
			t.Fatalf("failed to open current-mode store: %v", err)
		}
		if err := os.WriteFile(filepath.Join(jsonlPath, "config.json"), []byte(ahead), 0o644); err != nil {
			t.Fatal(err)
		}
		reopenedCurrent, err := New(jsonlPath, types.ModeCurrent, gitClient)
		if err != nil {
			t.Fatalf("failed to reopen current-mode store: %v", err)
		}
		report, err := reopenedCurrent.Health()
		if err != nil {
			t.Fatalf("Health failed: %v", err)
		}
		if _, ok := findingsByCode(report)[FindingSchemaAhead]; !ok {
			t.Errorf("a newer config is not reported in current mode: %+v", report.Findings)
		}
	})
}

// TestStoreRepairNeverRewritesConfig verifies doctor --fix declines both config
// findings and leaves the file byte-identical. Regenerating the file would drop
// every key this build does not know; in the schema-ahead case it would also
// downgrade the declared version (ding-ed914abe).
func TestStoreRepairNeverRewritesConfig(t *testing.T) {
	cases := map[string]string{
		"legacy": `{"mode":"branch","issues_branch":"issues","auto_sync":false}`,
		"ahead":  `{"schema_version":99,"storage_mode":"branch","issues_branch":"issues","future_option":true}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			repo := gitRepo(t)
			s, gitClient := newGitBackedStore(t, repo)
			ignoreIssueCache(t, repo)
			if err := os.WriteFile(s.configPath, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			reopened, err := New(s.basePath, types.ModeBranch, gitClient)
			if err != nil {
				t.Fatalf("failed to reopen store: %v", err)
			}

			report, err := reopened.Repair(RepairOptions{})
			if err != nil {
				t.Fatalf("Repair failed: %v", err)
			}
			if err := report.Failed(); err != nil {
				t.Fatalf("declining a config repair is not a failure: %v", err)
			}
			var declined bool
			for _, result := range report.Results {
				if result.Code == FindingLegacyConfig || result.Code == FindingSchemaAhead {
					declined = true
					if !result.Skipped {
						t.Errorf("%s claims to have rewritten the config: %+v", result.Code, result)
					}
				}
			}
			if !declined {
				t.Errorf("the config finding was not reported as declined: %+v", report.Results)
			}
			if data, err := os.ReadFile(s.configPath); err != nil || string(data) != content {
				t.Fatalf("repair rewrote the config file: %v\n%s", err, data)
			}
		})
	}
}

// publishStorageBranch pushes the storage branch to a fresh bare origin and
// returns the path the tests clone from.
func publishStorageBranch(t *testing.T, repo string, s *BranchStore) string {
	t.Helper()
	origin := filepath.Join(t.TempDir(), "origin.git")
	runGit(t, t.TempDir(), "init", "--bare", origin)
	runGit(t, origin, "symbolic-ref", "HEAD", "refs/heads/main")
	runGit(t, repo, "remote", "add", "origin", origin)
	runGit(t, repo, "push", "-u", "origin", "main")
	runGit(t, repo, "push", "origin", "issues")
	return origin
}

// storageBranchClone clones origin and checks out the storage branch, so a test
// can make the remote side diverge the way a colleague would.
func storageBranchClone(t *testing.T, origin string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "other")
	runGit(t, filepath.Dir(dir), "clone", origin, dir)
	runGit(t, dir, "config", "user.email", "other@test.com")
	runGit(t, dir, "config", "user.name", "Other")
	runGit(t, dir, "checkout", "issues")
	return dir
}

func commitFile(t *testing.T, repo, name, message string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-m", message)
}

// TestBranchStoreHealthRemoteDivergence verifies decision 15's reporting rule: a
// storage branch that disagrees with its remote is worth saying out loud, but it
// is information, not a warning — a branch that is merely ahead of origin is the
// normal state between two pushes.
func TestBranchStoreHealthRemoteDivergence(t *testing.T) {
	repo := gitRepo(t)
	s, _ := newGitBackedStore(t, repo)
	ignoreIssueCache(t, repo)
	if _, err := s.CreateIssue("Stored issue", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, true); err != nil {
		t.Fatalf("failed to create issue: %v", err)
	}
	if err := s.Commit("dingles: create issue"); err != nil {
		t.Fatalf("failed to commit: %v", err)
	}
	origin := publishStorageBranch(t, repo, s)

	// The remote side gains two commits, the local side one: the counts in the
	// message are asymmetric so an ahead/behind swap would fail this test.
	other := storageBranchClone(t, origin)
	commitFile(t, other, "theirs-1.md", "theirs 1")
	commitFile(t, other, "theirs-2.md", "theirs 2")
	runGit(t, other, "push", "origin", "issues")

	if _, err := s.CreateIssue("Second issue", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, true); err != nil {
		t.Fatalf("failed to create issue: %v", err)
	}
	if err := s.Commit("dingles: create second issue"); err != nil {
		t.Fatalf("failed to commit: %v", err)
	}
	runGit(t, repo, "fetch", "origin")

	report, err := s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	finding, ok := findingsByCode(report)[FindingRemoteDivergence]
	if !ok {
		t.Fatalf("diverged storage branch not reported: %+v", report.Findings)
	}
	if finding.Severity != SeverityInfo {
		t.Errorf("divergence is information, not a warning: %s", finding.Severity)
	}
	if !strings.Contains(finding.Message, "1 ahead") || !strings.Contains(finding.Message, "2 behind") {
		t.Errorf("message should carry both counts: %q", finding.Message)
	}
	if warnings := report.Warnings(); len(warnings) != 0 {
		t.Errorf("the per-command warning must not nag about divergence: %+v", warnings)
	}
}

// TestBranchStoreHealthNoRemoteStorageBranch verifies the other half of the rule:
// a storage branch the remote has never seen is not a finding at all, so working
// locally without publishing the issue branch stays quiet.
func TestBranchStoreHealthNoRemoteStorageBranch(t *testing.T) {
	repo := gitRepo(t)
	s, _ := newGitBackedStore(t, repo)
	ignoreIssueCache(t, repo)
	if _, err := s.CreateIssue("Stored issue", "", types.TypeTask, types.PriorityP2, "", "", nil, nil, true); err != nil {
		t.Fatalf("failed to create issue: %v", err)
	}
	if err := s.Commit("dingles: create issue"); err != nil {
		t.Fatalf("failed to commit: %v", err)
	}

	// A remote exists and main is pushed, but the issue branch never was.
	origin := filepath.Join(t.TempDir(), "origin.git")
	runGit(t, t.TempDir(), "init", "--bare", origin)
	runGit(t, repo, "remote", "add", "origin", origin)
	runGit(t, repo, "push", "-u", "origin", "main")

	report, err := s.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	if finding, ok := findingsByCode(report)[FindingRemoteDivergence]; ok {
		t.Errorf("an unpublished storage branch is not divergence: %+v", finding)
	}
	if !report.Healthy() {
		t.Errorf("nothing should be reported: %+v", report.Findings)
	}
}

// TestBranchStoreHealthLegacyAutoSync verifies the pre-2.1 `auto_sync: true`
// is reported as a downgrade rather than silently behaving like auto_commit:
// the key's name promised a push, and nothing pushes.
func TestBranchStoreHealthLegacyAutoSync(t *testing.T) {
	repo := gitRepo(t)
	s, gitClient := newGitBackedStore(t, repo)
	ignoreIssueCache(t, repo)

	legacy := `{"mode":"branch","issues_branch":"issues","auto_sync":true}`
	if err := os.WriteFile(s.configPath, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(s.basePath, types.ModeBranch, gitClient)
	if err != nil {
		t.Fatalf("failed to reopen store: %v", err)
	}

	report, err := reopened.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	finding, ok := findingsByCode(report)[FindingLegacyAutoSync]
	if !ok {
		t.Fatalf("legacy auto_sync not reported: %+v", report.Findings)
	}
	if finding.Severity != SeverityWarning {
		t.Errorf("a downgraded auto_sync should be a warning, got %q", finding.Severity)
	}
	if !strings.Contains(finding.Repair, "auto_push") {
		t.Errorf("the remedy should name the key that restores pushing: %q", finding.Repair)
	}

	// Explicit auto_push means the user already asked for the old behaviour.
	upgraded := `{"mode":"branch","issues_branch":"issues","auto_sync":true,"auto_push":true}`
	if err := os.WriteFile(s.configPath, []byte(upgraded), 0o644); err != nil {
		t.Fatal(err)
	}
	reopened, err = New(s.basePath, types.ModeBranch, gitClient)
	if err != nil {
		t.Fatalf("failed to reopen store: %v", err)
	}
	report, err = reopened.Health()
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	if finding, ok := findingsByCode(report)[FindingLegacyAutoSync]; ok {
		t.Errorf("auto_push: true already restores the behaviour: %+v", finding)
	}
}
