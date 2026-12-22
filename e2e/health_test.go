package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runSplit runs dingles keeping stdout and stderr apart, which is how the
// warning tests can prove that a warning does not corrupt machine-readable
// output.
func (r *storageRepo) runSplit(args ...string) (stdout, stderr string, code int) {
	r.t.Helper()
	cmd := exec.Command(r.bin, args...)
	cmd.Dir = r.dir
	if len(r.env) > 0 {
		cmd.Env = append(os.Environ(), r.env...)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut

	err := cmd.Run()
	code = 0
	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			r.t.Fatalf("failed to run dingles %v: %v", args, err)
		}
		code = exitErr.ExitCode()
	}
	return out.String(), errOut.String(), code
}

// driftStorage makes a branch-mode repository look like one written by a
// pre-2.1 dingles: the issue cache is un-ignored and tracked on the code
// branch. That is the state the health warning exists to catch.
func driftStorage(t *testing.T, r *storageRepo) {
	t.Helper()
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "--commit", "Stored issue")

	if err := os.WriteFile(filepath.Join(r.dir, ".gitignore"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	r.mustGit("add", "-f", ".dingles/issues")
	r.mustGit("commit", "-m", "sweep the issue cache into the code branch")
}

// TestDinglesE2E_StorageDriftWarning verifies an ordinary command warns about
// storage drift on stderr and still succeeds (ding-04413c9f).
func TestDinglesE2E_StorageDriftWarning(t *testing.T) {
	r := newStorageRepo(t)
	driftStorage(t, r)

	stdout, stderr, code := r.runSplit("create", "Another issue")
	if code != 0 {
		t.Fatalf("a drifted repository must not fail commands: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stderr, "tracked on this branch") {
		t.Errorf("tracked issue cache not warned about: %s", stderr)
	}
	if !strings.Contains(stderr, "git add -A") {
		t.Errorf("missing ignore entries not warned about: %s", stderr)
	}
	// The routine warning is one line per finding and points at status, where
	// the meaning, cost and remedies live.
	if !strings.Contains(stderr, "see `dingles status`") {
		t.Errorf("warning should point at status for the remedies: %s", stderr)
	}
	statusOut := r.mustRun("status")
	if !strings.Contains(statusOut, "dingles doctor --fix") {
		t.Errorf("status should carry the runnable remedy: %s", statusOut)
	}
	if !strings.Contains(stdout, "Created issue") {
		t.Errorf("command output lost: %s", stdout)
	}
}

// TestDinglesE2E_StorageDriftWarningQuiet verifies --quiet silences the
// warning without silencing the command.
func TestDinglesE2E_StorageDriftWarningQuiet(t *testing.T) {
	r := newStorageRepo(t)
	driftStorage(t, r)

	stdout, stderr, code := r.runSplit("--quiet", "create", "Quiet issue")
	if code != 0 {
		t.Fatalf("--quiet must not fail the command: code=%d stderr=%s", code, stderr)
	}
	if strings.Contains(stderr, "tracked on this branch") {
		t.Errorf("--quiet did not silence the drift warning: %s", stderr)
	}
	if !strings.Contains(stdout, "Created issue") {
		t.Errorf("--quiet silenced the command output: %s", stdout)
	}
}

// TestDinglesE2E_StorageDriftWarningHealthy verifies a clean branch-mode
// repository says nothing, so the warning keeps its meaning.
func TestDinglesE2E_StorageDriftWarningHealthy(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "--commit", "Stored issue")

	_, stderr, code := r.runSplit("list")
	if code != 0 {
		t.Fatalf("list failed: code=%d stderr=%s", code, stderr)
	}
	for _, unwanted := range []string{"tracked on this branch", "git add -A", "fix:"} {
		if strings.Contains(stderr, unwanted) {
			t.Errorf("healthy repository warned %q: %s", unwanted, stderr)
		}
	}
}

// TestDinglesE2E_StorageDriftWarningKeepsStdoutClean verifies the warning goes
// to stderr only: `--format json` output must stay parseable on a drifted repo.
func TestDinglesE2E_StorageDriftWarningKeepsStdoutClean(t *testing.T) {
	r := newStorageRepo(t)
	driftStorage(t, r)

	stdout, stderr, code := r.runSplit("list", "--format", "json")
	if code != 0 {
		t.Fatalf("list --format json failed: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stderr, "tracked on this branch") {
		t.Fatalf("expected a drift warning on stderr: %s", stderr)
	}

	var issues []map[string]any
	if err := json.Unmarshal([]byte(stdout), &issues); err != nil {
		t.Fatalf("warning polluted stdout, which is no longer valid JSON: %v\n%s", err, stdout)
	}
	if len(issues) == 0 {
		t.Error("expected the stored issue in the JSON output")
	}
}

// TestDinglesE2E_LegacyConfigWarning verifies an old config schema is reported
// by an ordinary command, since nothing else would ever mention it.
func TestDinglesE2E_LegacyConfigWarning(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	legacy := `{"mode":"branch","issues_branch":"issues","auto_sync":false}`
	if err := os.WriteFile(r.configPath(), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	_, stderr, code := r.runSplit("list")
	if code != 0 {
		t.Fatalf("list failed with a legacy config: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stderr, "schema version") {
		t.Errorf("legacy config not warned about: %s", stderr)
	}
	// The per-command warning stays one line and points at status, where the
	// meaning, cost and remedies live. Migration is explicit: nothing rewrites
	// the file unless `doctor --upgrade --fix` is asked for.
	if !strings.Contains(stderr, "dingles status") {
		t.Errorf("legacy config warning should point at status: %s", stderr)
	}
	status := r.mustRun("status")
	if !strings.Contains(status, "doctor --upgrade --fix") {
		t.Errorf("status should name the explicit migration: %s", status)
	}
	if !strings.Contains(status, "config --schema") {
		t.Errorf("status should name the command that publishes the target format: %s", status)
	}
}

// TestDinglesE2E_StatusHealthy verifies status on a clean branch-mode repo
// reports no problems and does not repeat the per-command warning
// (ding-ab9ffdb9).
func TestDinglesE2E_StatusHealthy(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "--commit", "Stored issue")

	stdout, stderr, code := r.runSplit("status")
	if code != 0 {
		t.Fatalf("status failed: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "No problems found.") {
		t.Errorf("clean repository should report no problems: %s", stdout)
	}
	if !strings.Contains(stdout, "branch") {
		t.Errorf("status should name the storage mode: %s", stdout)
	}
	if strings.Contains(stderr, "tracked on this branch") {
		t.Errorf("status rendered the findings, so the warning must not repeat them: %s", stderr)
	}
}

// TestDinglesE2E_StatusReportsDrift verifies findings are listed with their
// code and repair, and that finding them is still a successful command.
func TestDinglesE2E_StatusReportsDrift(t *testing.T) {
	r := newStorageRepo(t)
	driftStorage(t, r)

	stdout, stderr, code := r.runSplit("status")
	if code != 0 {
		t.Fatalf("findings must not fail status: code=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{
		"tracked-issue-cache",
		"missing-ignore-entries",
		"warning:",
		"fix:",
		"dingles doctor --fix",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("status output missing %q:\n%s", want, stdout)
		}
	}
}

// TestDinglesE2E_StatusJSON verifies the machine-readable report agents use.
func TestDinglesE2E_StatusJSON(t *testing.T) {
	r := newStorageRepo(t)
	driftStorage(t, r)

	stdout, stderr, code := r.runSplit("status", "--format", "json")
	if code != 0 {
		t.Fatalf("status --format json failed: code=%d stderr=%s", code, stderr)
	}

	var doc struct {
		Healthy       bool   `json:"healthy"`
		Mode          string `json:"mode"`
		StorageBranch string `json:"storage_branch"`
		Findings      []struct {
			Code     string `json:"code"`
			Severity string `json:"severity"`
			Message  string `json:"message"`
			Repair   string `json:"repair"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("status --format json is not valid JSON: %v\n%s", err, stdout)
	}
	if doc.Healthy {
		t.Error("a drifted repository should not report healthy")
	}
	if doc.Mode != "branch" || doc.StorageBranch != "issues" {
		t.Errorf("mode/branch = %q/%q, want branch/issues", doc.Mode, doc.StorageBranch)
	}

	byCode := make(map[string]bool, len(doc.Findings))
	for _, finding := range doc.Findings {
		byCode[finding.Code] = true
		if finding.Severity == "" || finding.Message == "" {
			t.Errorf("finding is missing its severity or message: %+v", finding)
		}
	}
	for _, want := range []string{"tracked-issue-cache", "missing-ignore-entries"} {
		if !byCode[want] {
			t.Errorf("finding %q missing from the report: %+v", want, doc.Findings)
		}
	}
}

// TestDinglesE2E_StatusWritesNothing verifies the read-only promise with the
// strongest evidence available: every ref and the working tree are identical
// before and after (ding-ab9ffdb9).
func TestDinglesE2E_StatusWritesNothing(t *testing.T) {
	r := newStorageRepo(t)
	driftStorage(t, r)

	snapshot := func() string {
		return r.git("status", "--porcelain") + r.git("for-each-ref", "--format=%(refname) %(objectname)")
	}
	before := snapshot()

	if _, stderr, code := r.runSplit("status"); code != 0 {
		t.Fatalf("status failed: code=%d stderr=%s", code, stderr)
	}
	if _, stderr, code := r.runSplit("status", "--format", "json"); code != 0 {
		t.Fatalf("status --format json failed: code=%d stderr=%s", code, stderr)
	}

	if after := snapshot(); after != before {
		t.Errorf("status changed the repository:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// TestDinglesE2E_StatusStrictExitsNonZeroOnFindings verifies decision 1: status
// reports rather than judges and exits 0 on findings, while --strict is the
// opt-in CI exception. Strict still prints the whole report first, because the
// exit code is a signal, not the output.
func TestDinglesE2E_StatusStrictExitsNonZeroOnFindings(t *testing.T) {
	r := newStorageRepo(t)
	driftStorage(t, r)

	if _, _, code := r.runSplit("status"); code != 0 {
		t.Fatalf("plain status must exit 0 on findings, got %d", code)
	}

	stdout, stderr, code := r.runSplit("status", "--strict")
	if code == 0 {
		t.Fatalf("status --strict should exit non-zero on findings: stdout=%s", stdout)
	}
	for _, want := range []string{"Storage mode:", "tracked-issue-cache"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("strict status should still print the report, missing %q in:\n%s", want, stdout)
		}
	}
	if !strings.Contains(stderr, "unhealthy") || !strings.Contains(stderr, "dingles doctor") {
		t.Errorf("the strict failure should name the problem and its repair: %s", stderr)
	}
}

// TestDinglesE2E_StatusStrictJSONStaysParseable verifies --strict keeps stdout
// machine-readable: the report is JSON, and only the exit code (plus stderr)
// carries the failure.
func TestDinglesE2E_StatusStrictJSONStaysParseable(t *testing.T) {
	r := newStorageRepo(t)
	driftStorage(t, r)

	stdout, _, code := r.runSplit("status", "--format", "json", "--strict")
	if code == 0 {
		t.Fatalf("status --strict --format json should exit non-zero on findings: %s", stdout)
	}

	var doc struct {
		Healthy  bool `json:"healthy"`
		Findings []struct {
			Code string `json:"code"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("strict JSON output is not valid JSON: %v\n%s", err, stdout)
	}
	if doc.Healthy || len(doc.Findings) == 0 {
		t.Errorf("strict JSON should still report the findings: %+v", doc)
	}
}

// TestDinglesE2E_StatusStrictPassesOnHealthy verifies --strict is not
// trigger-happy: a clean repository exits 0.
func TestDinglesE2E_StatusStrictPassesOnHealthy(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "--commit", "Stored issue")

	stdout, stderr, code := r.runSplit("status", "--strict")
	if code != 0 {
		t.Fatalf("status --strict on a clean repository: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "No problems found.") {
		t.Errorf("clean report missing: %s", stdout)
	}
}

// TestDinglesE2E_DoctorPlanChangesNothing verifies plain doctor reports the plan
// and leaves the repository exactly as it found it (ding-c191b8a7).
func TestDinglesE2E_DoctorPlanChangesNothing(t *testing.T) {
	r := newStorageRepo(t)
	driftStorage(t, r)

	snapshot := func() string {
		return r.git("status", "--porcelain") + r.git("for-each-ref", "--format=%(refname) %(objectname)")
	}
	before := snapshot()

	stdout, stderr, code := r.runSplit("doctor")
	if code != 0 {
		t.Fatalf("doctor failed: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "Repair plan:") {
		t.Errorf("doctor should present a plan: %s", stdout)
	}
	if !strings.Contains(stdout, "dingles doctor --fix") {
		t.Errorf("doctor should name the repair command: %s", stdout)
	}
	if after := snapshot(); after != before {
		t.Errorf("doctor without --fix changed the repository:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// TestDinglesE2E_DoctorFixRepairs verifies --fix clears the routine findings,
// keeps the issue files on disk, and reports nothing left to repair.
func TestDinglesE2E_DoctorFixRepairs(t *testing.T) {
	r := newStorageRepo(t)
	driftStorage(t, r)

	stdout, stderr, code := r.runSplit("doctor", "--fix")
	if code != 0 {
		t.Fatalf("doctor --fix failed: code=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{"Repairs:", "tracked-issue-cache", "missing-ignore-entries", "Nothing left to repair."} {
		if !strings.Contains(stdout, want) {
			t.Errorf("doctor --fix output missing %q:\n%s", want, stdout)
		}
	}

	// The issue data is still there: untracked, not deleted.
	listing := r.mustRun("list")
	if !strings.Contains(listing, "Stored issue") {
		t.Errorf("doctor --fix lost the issues: %s", listing)
	}

	// status agrees with doctor, which is the point of one detector.
	statusOut, _, code := r.runSplit("status")
	if code != 0 {
		t.Fatalf("status failed after repair: code=%d", code)
	}
	if !strings.Contains(statusOut, "No problems found.") {
		t.Errorf("status still reports findings after --fix:\n%s", statusOut)
	}

	// Running it again is a no-op.
	again, _, code := r.runSplit("doctor", "--fix")
	if code != 0 {
		t.Fatalf("second doctor --fix failed: code=%d", code)
	}
	// A pass with nothing automatic to do says so without claiming the
	// repository is clean: "Nothing to repair" above a non-empty Remaining list
	// was the wording bug this pins shut.
	if !strings.Contains(again, "No automatic repair available.") {
		t.Errorf("doctor --fix is not idempotent:\n%s", again)
	}
	if !strings.Contains(again, "Nothing left to repair.") {
		t.Errorf("a clean repository should stay clean after a second pass:\n%s", again)
	}
}

// TestDinglesE2E_DoctorFixBranchesCreatesBranch verifies --fix-branches creates
// a missing storage branch from the working copy.
func TestDinglesE2E_DoctorFixBranchesCreatesBranch(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "Only in the cache")
	r.mustGit("update-ref", "-d", "refs/heads/issues")

	// --fix alone declines the ref surgery and says which flag it needs.
	plan, _, code := r.runSplit("doctor", "--fix")
	if code != 0 {
		t.Fatalf("doctor --fix failed: code=%d", code)
	}
	if !strings.Contains(plan, "needs --fix-branches") {
		t.Errorf("doctor should say the branch repair needs --fix-branches:\n%s", plan)
	}
	if r.branchTip("issues") != "" {
		t.Fatal("doctor --fix created a branch without --fix-branches")
	}

	stdout, stderr, code := r.runSplit("doctor", "--fix", "--fix-branches")
	if code != 0 {
		t.Fatalf("doctor --fix --fix-branches failed: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "created the \"issues\" branch") {
		t.Errorf("doctor should report creating the branch:\n%s", stdout)
	}
	if r.branchTip("issues") == "" {
		t.Fatal("storage branch was not created")
	}
	if branches := r.git("ls-tree", "-r", "--name-only", "issues"); !strings.Contains(branches, ".dingles/issues/") {
		t.Errorf("new storage branch does not hold the issue: %s", branches)
	}
}

// TestDinglesE2E_DoctorFixBranchesAfterModeEditCreatesEmptyBranch reproduces
// the path where a new repository is initialized in current mode, its config is
// edited to branch mode, and doctor --fix --fix-branches is run with no tickets
// yet. The empty storage branch must still be created, and doctor must stop
// reporting it as missing.
func TestDinglesE2E_DoctorFixBranchesAfterModeEditCreatesEmptyBranch(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--agents")
	r.setConfigValue("storage_mode", "branch")

	plan, _, code := r.runSplit("doctor")
	if code != 0 {
		t.Fatalf("doctor failed: code=%d", code)
	}
	if !strings.Contains(plan, "missing-storage-branch") {
		t.Errorf("doctor should report the missing branch:\n%s", plan)
	}

	fixOut, stderr, code := r.runSplit("doctor", "--fix", "--fix-branches")
	if code != 0 {
		t.Fatalf("doctor --fix --fix-branches failed: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(fixOut, `created the "issues" branch`) {
		t.Errorf("doctor should report creating the branch:\n%s", fixOut)
	}
	if r.branchTip("issues") == "" {
		t.Fatal("storage branch was not created for an empty working copy")
	}
	if tree := strings.TrimSpace(r.git("ls-tree", "-r", "--name-only", "issues")); tree != "" {
		t.Errorf("empty storage branch should hold no files:\n%s", tree)
	}
	if parents := strings.TrimSpace(r.git("log", "-1", "--format=%P", "issues")); parents != "" {
		t.Errorf("empty storage branch should be parentless, got parent(s) %q", parents)
	}

	again, stderr, code := r.runSplit("doctor")
	if code != 0 {
		t.Fatalf("doctor after repair failed: code=%d stderr=%s", code, stderr)
	}
	if strings.Contains(again, "missing-storage-branch") || !strings.Contains(again, "Nothing to repair.") {
		t.Errorf("doctor still complains after the repair:\n%s", again)
	}
	if status := r.mustRun("status"); !strings.Contains(status, "No problems found.") {
		t.Errorf("status still reports problems after the repair:\n%s", status)
	}
}

// TestDinglesE2E_DoctorFixBranchesTrimsCode verifies a storage branch left on a
// code commit becomes issues-only, with the old tip backed up.
func TestDinglesE2E_DoctorFixBranchesTrimsCode(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "--commit", "Stored issue")

	// Reproduce the pre-2.1 shape: storage branch pointing at a code commit.
	if err := os.WriteFile(filepath.Join(r.dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.mustGit("add", "main.go")
	r.mustGit("commit", "-m", "code")
	codeTip := strings.TrimSpace(r.git("rev-parse", "HEAD"))
	r.mustGit("update-ref", "refs/heads/issues", "HEAD")

	_, stderr, code := r.runSplit("doctor", "--fix", "--fix-branches")
	if code != 0 {
		t.Fatalf("doctor --fix --fix-branches failed: code=%d stderr=%s", code, stderr)
	}

	tree := r.git("ls-tree", "-r", "--name-only", "issues")
	for _, line := range strings.Split(strings.TrimSpace(tree), "\n") {
		if line != "" && !strings.HasPrefix(line, ".dingles/issues/") {
			t.Errorf("storage branch still carries %q:\n%s", line, tree)
		}
	}

	backups := r.git("for-each-ref", "--format=%(refname) %(objectname)", "refs/dingles/backup")
	if !strings.Contains(backups, codeTip) {
		t.Errorf("no backup ref points at the old tip %s:\n%s", codeTip, backups)
	}

	// The working branch keeps its code file, and its tip never moved.
	if _, err := os.Stat(filepath.Join(r.dir, "main.go")); err != nil {
		t.Errorf("doctor touched the working tree: %v", err)
	}
}

// findIssueFileMentioning locates the working-copy file whose JSON mentions
// text, which is how a test picks a ticket without knowing its ID.
func findIssueFileMentioning(t *testing.T, r *storageRepo, text string) string {
	t.Helper()
	var found string
	err := filepath.WalkDir(filepath.Join(r.dir, ".dingles", "issues"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if strings.Contains(string(data), text) {
			found = path
		}
		return nil
	})
	if err != nil {
		t.Fatalf("failed to walk the issue working copy: %v", err)
	}
	if found == "" {
		t.Fatalf("no issue file mentions %q", text)
	}
	return found
}

// TestDinglesE2E_DoctorFixRestoresIncompleteWorkingCopy verifies the repair for
// the condition that made the 2026-11-11 data loss possible: doctor --fix
// rebuilds the issue files the storage branch holds and the working copy lost,
// and status stops reporting the loss afterwards.
//
// It also pins the warning that the cache is not a backup: the incident's most
// likely trigger was a `git clean -xdf` over a gitignored directory, and
// nothing said so.
func TestDinglesE2E_DoctorFixRestoresIncompleteWorkingCopy(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "--commit", "Kept ticket")
	r.mustRun("create", "--commit", "Lost ticket")

	lostFile := findIssueFileMentioning(t, r, "Lost ticket")
	if err := os.Remove(lostFile); err != nil {
		t.Fatal(err)
	}

	// status names the dangerous direction, and says the cache is not a backup.
	statusOut, _, code := r.runSplit("status")
	if code != 0 {
		t.Fatalf("status failed: code=%d", code)
	}
	if !strings.Contains(statusOut, "incomplete-issue-working-copy") {
		t.Errorf("status does not report the incomplete working copy:\n%s", statusOut)
	}
	if !strings.Contains(statusOut, "git clean -xdf") {
		t.Errorf("status does not warn that the cache is not a backup:\n%s", statusOut)
	}

	stdout, stderr, code := r.runSplit("doctor", "--fix")
	if code != 0 {
		t.Fatalf("doctor --fix failed: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "incomplete-issue-working-copy: restored 1 issue file") {
		t.Errorf("doctor --fix did not report the rebuild:\n%s", stdout)
	}

	// Both tickets are on the branch and back in the working copy.
	listing := r.mustRun("list")
	for _, want := range []string{"Kept ticket", "Lost ticket"} {
		if !strings.Contains(listing, want) {
			t.Errorf("list lost %q after the repair:\n%s", want, listing)
		}
	}
	branchFiles := r.git("ls-tree", "-r", "--name-only", "issues")
	if got := strings.Count(branchFiles, "ding-"); got != 2 {
		t.Errorf("the storage branch holds %d issue file(s), want 2:\n%s", got, branchFiles)
	}

	after, _, code := r.runSplit("status")
	if code != 0 {
		t.Fatalf("status failed after repair: code=%d", code)
	}
	if !strings.Contains(after, "No problems found.") {
		t.Errorf("the loss is still reported after doctor --fix:\n%s", after)
	}
}

// TestDinglesE2E_CommitRecordsDeltaAndKeepsBackup verifies a --commit says what
// it changed and keeps the tip it shrinks: a removal is then recoverable even
// after the storage branch was pushed.
func TestDinglesE2E_CommitRecordsDeltaAndKeepsBackup(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	created := r.mustRun("create", "--commit", "Doomed ticket")
	id := extractCreateID(t, created)

	message := r.git("log", "-1", "--format=%B", "issues")
	if !strings.Contains(message, "issue files: added 1, removed 0") {
		t.Errorf("a create commit does not report its delta:\n%s", message)
	}
	if refs := strings.TrimSpace(r.git("for-each-ref", "refs/dingles/backup")); refs != "" {
		t.Errorf("a commit that only adds must not keep a backup ref:\n%s", refs)
	}

	r.mustRun("delete", "--commit", id)

	message = r.git("log", "-1", "--format=%B", "issues")
	if !strings.Contains(message, "issue files: added 0, removed 1") {
		t.Errorf("the delete commit hides its delta:\n%s", message)
	}
	if !strings.Contains(message, "previous tip kept as refs/dingles/backup/") {
		t.Errorf("the delete commit does not name the backup ref:\n%s", message)
	}
	if refs := strings.TrimSpace(r.git("for-each-ref", "refs/dingles/backup")); refs == "" {
		t.Error("removing a ticket left no backup ref behind")
	}
}
