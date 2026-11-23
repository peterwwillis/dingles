package e2e

import (
	"os"
	"strings"
	"testing"
)

// aheadConfig is a config file written by a newer dingles: a schema_version
// beyond this build, plus an option this build has never heard of. Every test
// below asserts it survives byte-for-byte.
const aheadConfig = `{
  "schema_version": 99,
  "storage_mode": "branch",
  "issues_branch": "issues",
  "auto_commit": true,
  "auto_fetch": false,
  "auto_push": false,
  "future_option": { "some": ["new", "setting"] }
}`

// writeAheadConfig initializes a branch-mode repository and replaces its config
// with aheadConfig, returning the repository.
func writeAheadConfig(t *testing.T) *storageRepo {
	t.Helper()
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	if err := os.WriteFile(r.configPath(), []byte(aheadConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	return r
}

// assertConfigUnchanged fails when the config file is not byte-identical to
// aheadConfig.
func assertConfigUnchanged(t *testing.T, r *storageRepo, context string) {
	t.Helper()
	data, err := os.ReadFile(r.configPath())
	if err != nil {
		t.Fatalf("failed to read config after %s: %v", context, err)
	}
	if string(data) != aheadConfig {
		t.Fatalf("%s rewrote a config newer than this build:\n%s", context, data)
	}
}

// TestDinglesE2E_SchemaAheadWarns verifies an ordinary command warns on stderr
// about a config written by a newer dingles, still succeeds, and leaves the file
// alone (ding-ed914abe).
func TestDinglesE2E_SchemaAheadWarns(t *testing.T) {
	r := writeAheadConfig(t)

	stdout, stderr, code := r.runSplit("list")
	if code != 0 {
		t.Fatalf("a newer config must not fail an ordinary command: code=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{"newer than this build", "99", "schema version 2"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("warning should mention %q: %s", want, stderr)
		}
	}
	// The one-line warning names the finding and points at status, where the
	// remedy ("upgrade dingles") lives.
	if !strings.Contains(stderr, "dingles status") {
		t.Errorf("warning should point at status: %s", stderr)
	}
	statusOut := r.mustRun("status")
	if !strings.Contains(statusOut, "upgrade dingles") {
		t.Errorf("status should say to upgrade dingles: %s", statusOut)
	}
	// stdout stays clean: the warning is stderr-only, like every other finding.
	if strings.Contains(stdout, "newer than this build") {
		t.Errorf("warning leaked into stdout: %s", stdout)
	}
	assertConfigUnchanged(t, r, "list")
}

// TestDinglesE2E_SchemaAheadStatus verifies the finding shows up in status with
// its code, so tooling and humans see the same thing (ding-ed914abe).
func TestDinglesE2E_SchemaAheadStatus(t *testing.T) {
	r := writeAheadConfig(t)

	stdout, stderr, code := r.runSplit("status")
	if code != 0 {
		t.Fatalf("status must report, not fail: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "schema-ahead") {
		t.Errorf("status should report schema-ahead: %s", stdout)
	}
	if !strings.Contains(stdout, "99") {
		t.Errorf("status should name the file's version: %s", stdout)
	}
	if strings.Contains(stderr, "newer than this build") {
		t.Errorf("status rendered the finding, so the warning must not repeat it: %s", stderr)
	}

	// The same finding is in the JSON contract.
	jsonOut := r.mustRun("status", "--format", "json")
	if !strings.Contains(jsonOut, `"schema-ahead"`) {
		t.Errorf("status --format json should carry the finding: %s", jsonOut)
	}
	assertConfigUnchanged(t, r, "status")
}

// TestDinglesE2E_SchemaAheadNeverRewritten verifies the two write paths that used
// to regenerate config.json both decline a newer file: doctor --fix reports it as
// declined and exits 0, and init (with or without --mode) leaves it alone
// (ding-ed914abe).
func TestDinglesE2E_SchemaAheadNeverRewritten(t *testing.T) {
	r := writeAheadConfig(t)

	// doctor --fix: reports, declines, exits 0, writes nothing.
	stdout, stderr, code := r.runSplit("doctor", "--fix")
	if code != 0 {
		t.Fatalf("doctor --fix must not fail on a newer config: code=%d stderr=%s stdout=%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "schema-ahead") {
		t.Errorf("doctor should name the finding it declined: %s", stdout)
	}
	if !strings.Contains(stdout, "not repaired") {
		t.Errorf("doctor should say the config was not repaired: %s", stdout)
	}
	assertConfigUnchanged(t, r, "doctor --fix")

	// init without --mode changes nothing.
	if out := r.mustRun("init"); strings.Contains(out, "schema_version") {
		t.Errorf("init claimed an upgrade it must not perform: %s", out)
	}
	assertConfigUnchanged(t, r, "init")

	// init --mode would switch storage mode; it refuses on a newer file and says
	// why, rather than editing a config this build does not fully understand.
	_, stderr, code = r.runSplit("init", "--mode", "current")
	if code != 0 {
		t.Fatalf("init --mode must warn, not fail: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stderr, "newer than this build") {
		t.Errorf("init --mode should explain why it declined: %s", stderr)
	}
	assertConfigUnchanged(t, r, "init --mode current")
}

// TestDinglesE2E_SchemaAheadFailsWhenConfigured verifies the opt-in
// fail_on_newer_schema option turns the warning into a fatal error, which is how
// a team stops an older binary from running against a newer configuration
// (ding-ed914abe).
func TestDinglesE2E_SchemaAheadFailsWhenConfigured(t *testing.T) {
	r := writeAheadConfig(t)

	strict := strings.Replace(aheadConfig, `"future_option"`, `"fail_on_newer_schema": true,
  "future_option"`, 1)
	if err := os.WriteFile(r.configPath(), []byte(strict), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code := r.runSplit("list")
	if code == 0 {
		t.Fatalf("fail_on_newer_schema should make the command fail: stdout=%s", stdout)
	}
	for _, want := range []string{"99", "fail_on_newer_schema", "upgrade dingles"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("error should mention %q: %s", want, stderr)
		}
	}
	if data, err := os.ReadFile(r.configPath()); err != nil || string(data) != strict {
		t.Fatalf("a failing command rewrote the config: %v\n%s", err, data)
	}
}

// TestDinglesE2E_InitModeIsSurgical verifies --mode edits exactly one key of an
// existing config and preserves everything else, including options this build
// does not know. That is what makes switching storage mode safe.
func TestDinglesE2E_InitModeIsSurgical(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init")

	// A current-schema config carrying an option from a future version.
	original := `{
  "_documentation": {"schema_version": "kept"},
  "schema_version": 2,
  "storage_mode": "current",
  "issues_branch": "issues",
  "auto_commit": false,
  "auto_fetch": false,
  "auto_push": false,
  "future_option": true
}`
	if err := os.WriteFile(r.configPath(), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	out := r.mustRun("init", "--mode", "branch")
	if !strings.Contains(out, "storage_mode") {
		t.Errorf("init --mode should report what it changed: %s", out)
	}

	cfg := r.readConfig()
	if got := cfg["storage_mode"]; got != "branch" {
		t.Errorf("storage_mode = %v, want branch", got)
	}
	if got := cfg["future_option"]; got != true {
		t.Errorf("init --mode dropped an option it does not understand: %v", cfg)
	}
	if got := cfg["_documentation"]; got == nil {
		t.Errorf("init --mode dropped the _documentation block: %v", cfg)
	}
	if got := cfg["schema_version"]; got != float64(2) {
		t.Errorf("schema_version = %v, want 2 (unchanged)", got)
	}
}
