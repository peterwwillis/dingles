package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The tests here pin the doctor and guard boundaries: what a repair declines to
// touch, and the flag values the guard refuses instead of silently ignoring.

// issueByID reads one issue through the JSON listing, so a test holding more
// than one ticket can assert on a specific one.
func (r *storageRepo) issueByID(t *testing.T, id string) listedIssue {
	t.Helper()
	stdout, stderr, code := r.runSplit("list", "--all", "--format", "json")
	if code != 0 {
		t.Fatalf("list --format json failed: code=%d stderr=%s", code, stderr)
	}
	var issues []listedIssue
	if err := json.Unmarshal([]byte(stdout), &issues); err != nil {
		t.Fatalf("list output is not valid JSON: %v\n%s", err, stdout)
	}
	for _, issue := range issues {
		if issue.ID == id {
			return issue
		}
	}
	t.Fatalf("issue %s is missing from the listing:\n%s", id, stdout)
	return listedIssue{}
}

// TestDinglesE2E_CorruptIssueFileIsReportedNotRepaired verifies that a damaged
// issue file is reported and left alone. Repair must never delete or rewrite
// data it cannot parse: the file is the only copy of what it said.
func TestDinglesE2E_CorruptIssueFileIsReportedNotRepaired(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "--commit", "Healthy issue")
	damagedID := extractCreateID(t, r.mustRun("create", "--commit", "Damaged issue"))

	// The working copy is the cache the store reads, so damaging it is enough to
	// make the ticket unreadable.
	matches, err := filepath.Glob(filepath.Join(r.dir, ".dingles/issues/*/*/"+damagedID+".json"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected exactly one issue file for %s (err=%v, matches=%v)", damagedID, err, matches)
	}
	damaged := matches[0]
	const corrupt = "{ this is not json\n"
	if err := os.WriteFile(damaged, []byte(corrupt), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code := r.runSplit("doctor")
	if code != 0 {
		t.Fatalf("doctor should still report cleanly: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "corrupt-issue-data") {
		t.Errorf("doctor should name the corrupt data finding:\n%s", stdout)
	}
	if !strings.Contains(stdout, damagedID) && !strings.Contains(stdout, damaged) {
		t.Errorf("doctor should name the offending file:\n%s", stdout)
	}

	fixOut, fixErr, code := r.runSplit("doctor", "--fix")
	if code != 0 {
		t.Fatalf("doctor --fix should not fail on unrepairable data: code=%d stderr=%s", code, fixErr)
	}
	// The "Remaining" section is prose, not a code list, so match what it says:
	// the finding survives the repair and the fix is explicitly the user's.
	if !strings.Contains(fixOut, "Remaining:") || !strings.Contains(fixOut, "not a valid issue file") {
		t.Errorf("doctor --fix should list the finding as remaining:\n%s", fixOut)
	}
	if !strings.Contains(fixOut, "will not guess what it said") {
		t.Errorf("doctor --fix should say the file is not repaired automatically:\n%s", fixOut)
	}
	after, err := os.ReadFile(damaged)
	if err != nil {
		t.Fatalf("repair deleted the damaged file: %v", err)
	}
	if string(after) != corrupt {
		t.Errorf("repair rewrote the damaged file:\n%q", after)
	}

	// status --strict is the machine-readable door: it must fail, while doctor
	// (a report) stays exit 0.
	if _, _, code := r.runSplit("status", "--strict"); code == 0 {
		t.Error("status --strict should be non-zero while issue data is corrupt")
	}

	// The healthy ticket still works.
	if listing := r.mustRun("list"); !strings.Contains(listing, "Healthy issue") {
		t.Errorf("healthy issues should still be listed:\n%s", listing)
	}
}

// TestDinglesE2E_DoctorDeclinesConfigRewrite verifies the config boundary: a
// schema-ahead config is reported, the repair is skipped by design, and the file
// is byte-identical afterwards (dingles never rewrites an existing config).
func TestDinglesE2E_DoctorDeclinesConfigRewrite(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	configPath := filepath.Join(r.dir, ".dingles/config.json")
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("config is not JSON: %v", err)
	}
	cfg["schema_version"] = 99
	edited, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	edited = append(edited, '\n')
	if err := os.WriteFile(configPath, edited, 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code := r.runSplit("doctor", "--fix")
	if code != 0 {
		t.Fatalf("doctor --fix failed: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "schema-ahead") {
		t.Errorf("doctor should report the schema-ahead finding:\n%s", stdout)
	}
	if !strings.Contains(stdout, "never rewrites") {
		t.Errorf("doctor should explain why the config is left alone:\n%s", stdout)
	}

	after, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(edited) {
		t.Errorf("doctor rewrote the config:\nbefore:\n%s\nafter:\n%s", edited, after)
	}
}

// TestDinglesE2E_ExpectVersionRejectsUnrepresentableValues covers the sentinel
// boundary: 0 is how the guard spells "flag absent", so an explicit 0 (and any
// negative) must fail loudly instead of skipping the check. Every command that
// registers the flag has to do this, so each is exercised.
func TestDinglesE2E_ExpectVersionRejectsUnrepresentableValues(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "Guarded work"))
	other := extractCreateID(t, r.mustRun("create", "Other work"))
	current := r.issueByID(t, id).Version

	// Flags come before positionals: Go's flag package stops at the first
	// non-flag argument, and the point here is the guard, not arg parsing.
	commands := []struct {
		flags      []string
		positional []string
	}{
		{[]string{"close"}, []string{other}},
		{[]string{"claim"}, []string{other}},
		{[]string{"update", "--status", "in_progress"}, []string{other}},
		{[]string{"delete", "--force"}, []string{other}},
		{[]string{"dep", "add"}, []string{id, other}},
		{[]string{"dep", "remove"}, []string{id, other}},
	}

	for _, cmd := range commands {
		for _, bad := range []string{"0", "-1"} {
			args := append([]string{}, cmd.flags...)
			args = append(args, "--expect-version", bad)
			args = append(args, cmd.positional...)
			label := strings.Join(args, " ")
			stdout, stderr, code := r.runSplit(args...)
			if code == 0 {
				t.Errorf("%s succeeded; an unrepresentable version must be refused:\n%s", label, stdout)
				continue
			}
			if combined := stdout + stderr; !strings.Contains(combined, "--expect-version must be 1 or greater") {
				t.Errorf("%s should explain the flag, got:\n%s", label, combined)
			}
		}
	}

	// Nothing moved: the refusal happens before any store work.
	issue := r.issueByID(t, other)
	if issue.Status != "open" {
		t.Errorf("status = %q after the refusals, want open", issue.Status)
	}
	if issue.Assignee != "" {
		t.Errorf("assignee = %q after the refusals, want empty", issue.Assignee)
	}
	if issue.Version != current {
		t.Errorf("version = %d after the refusals, want %d", issue.Version, current)
	}

	// The positive control: omitting the flag still skips the check, and giving
	// the real version still works.
	if out, _, code := r.runSplit("close", other); code != 0 {
		t.Fatalf("close without the flag should work:\n%s", out)
	}
	if out, _, code := r.runSplit("claim", "--assignee", "alice", "--expect-version", strconv.Itoa(issue.Version), id); code != 0 {
		t.Fatalf("claim with the current version should work:\n%s", out)
	}
}
