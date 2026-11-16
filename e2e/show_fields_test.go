package e2e

import (
	"regexp"
	"strings"
	"testing"
)

// TestDinglesE2E_ShowRendersEveryField verifies decision 26: show prints every
// field, including the version and content hash it used to omit, and comments
// carry their IDs.
func TestDinglesE2E_ShowRendersEveryField(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	blocker := extractCreateID(t, r.mustRun("create", "Blocker"))
	id := extractCreateID(t, r.mustRun("create", "Everything",
		"--priority", "2", "--assignee", "alice",
		"--depends-on", blocker, "--tags", "ui,api",
		"--description", "the body"))
	// --force because the ticket is alice's and this is not her shell: the
	// guard is not what this test is about (ding-f08d45b1).
	r.mustRun("update", "--comment", "needs a test", "--force", id)

	stdout, stderr, code := r.runSplit("show", id)
	if code != 0 {
		t.Fatalf("show failed (%d): %s", code, stderr)
	}
	for _, want := range []string{
		"ID:", "Title:", "Type:", "Priority:", "Status:", "Assignee:",
		"Parent:", "Depends On:", "Tags:", "Created:", "Updated:",
		"Version:", "Hash:", "Description:", "Comments:",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("show should render %q, got:\n%s", want, stdout)
		}
	}
	if !regexp.MustCompile(`Version:\s+\d+`).MatchString(stdout) {
		t.Errorf("show should print the version number, got:\n%s", stdout)
	}
	if !regexp.MustCompile(`Hash:\s+[0-9a-f]{8,}`).MatchString(stdout) {
		t.Errorf("show should print the content hash, got:\n%s", stdout)
	}
	if !regexp.MustCompile(`cmt-[0-9a-f]{8}`).MatchString(stdout) {
		t.Errorf("show should identify comments by ID, got:\n%s", stdout)
	}
	if !strings.Contains(stdout, "needs a test") {
		t.Errorf("show should print the comment body, got:\n%s", stdout)
	}
}

// TestDinglesE2E_ShowWarnsMissingDependency verifies the dependency check in
// decision 26: a dangling dependency is a stderr warning naming the missing ID,
// and showing the ticket is still success.
func TestDinglesE2E_ShowWarnsMissingDependency(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	blocker := extractCreateID(t, r.mustRun("create", "Blocker"))
	dependent := extractCreateID(t, r.mustRun("create", "Dependent", "--depends-on", blocker))
	// Leave the dependency dangling on purpose: that is what show warns about.
	r.mustRun("delete", "--allow-dangling-refs", blocker)

	stdout, stderr, code := r.runSplit("show", dependent)
	if code != 0 {
		t.Fatalf("show with a missing dependency must exit 0 (%d): %s", code, stderr)
	}
	if !strings.Contains(stdout, blocker) {
		t.Errorf("show should still print the dependency it recorded, got:\n%s", stdout)
	}
	if !strings.Contains(stderr, "missing issue "+blocker) {
		t.Errorf("stderr should name the missing dependency, got:\n%s", stderr)
	}
	if !strings.Contains(stderr, "missing-dependency") {
		t.Errorf("stderr should carry the warning code, got:\n%s", stderr)
	}
}

// TestDinglesE2E_ShowJSONStaysParseableWithWarnings verifies the split: JSON on
// stdout stays valid JSON even when the ticket has a missing dependency, because
// warnings go to stderr.
func TestDinglesE2E_ShowJSONStaysParseableWithWarnings(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	blocker := extractCreateID(t, r.mustRun("create", "Blocker"))
	dependent := extractCreateID(t, r.mustRun("create", "Dependent", "--depends-on", blocker))
	// Leave the dependency dangling on purpose: that is what show warns about.
	r.mustRun("delete", "--allow-dangling-refs", blocker)

	stdout, stderr, code := r.runSplit("show", "--format", "json", dependent)
	if code != 0 {
		t.Fatalf("show --format json failed (%d): %s", code, stderr)
	}
	if !strings.Contains(stdout, `"depends_on"`) {
		t.Errorf("JSON should carry the recorded dependency, got:\n%s", stdout)
	}
	if strings.Contains(stdout, "missing issue") {
		t.Errorf("warnings must not corrupt the JSON on stdout, got:\n%s", stdout)
	}
	if !strings.Contains(stderr, "missing issue "+blocker) {
		t.Errorf("the warning should still reach stderr, got:\n%s", stderr)
	}
}
