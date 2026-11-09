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
	if !strings.Contains(stderr, "fix:") {
		t.Errorf("warning should carry a repair: %s", stderr)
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
	if !strings.Contains(stderr, "dingles init") {
		t.Errorf("legacy config warning should name the repair: %s", stderr)
	}
}
