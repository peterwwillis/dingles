package e2e

import (
	"strings"
	"testing"
)

// TestDinglesE2E_UpdateValidatesParent covers decision 17 on the update path:
// a parent that names nothing is refused, and the refusal names the ID.
func TestDinglesE2E_UpdateValidatesParent(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(r.mustRun("create", "Child"))

	stdout, stderr, code := r.runSplit("update", "--parent", "ding-missing", id)
	if code == 0 {
		t.Fatalf("update --parent ding-missing succeeded:\n%s", stdout)
	}
	combined := stdout + stderr
	if !strings.Contains(combined, "ding-missing") {
		t.Errorf("the refusal should name the missing ID, got:\n%s", combined)
	}
	if !strings.Contains(combined, "--force") {
		t.Errorf("the refusal should point at --force, got:\n%s", combined)
	}

	// The ticket is untouched.
	fields := r.issueFields(t, id)
	if got, _ := fields["parent"].(string); got != "" {
		t.Errorf("parent = %q after a refused update, want empty", got)
	}
	if got, _ := fields["version"].(float64); got != 1 {
		t.Errorf("version = %v after a refused update, want 1", fields["version"])
	}

	// --force records the reference anyway.
	r.mustRun("update", "--force", "--parent", "ding-missing", id)
	if got, _ := r.issueFields(t, id)["parent"].(string); got != "ding-missing" {
		t.Errorf("parent = %q after --force, want ding-missing", got)
	}
}

// TestDinglesE2E_CreateValidatesReferences covers the create path for both
// reference fields, and the same two escapes.
func TestDinglesE2E_CreateValidatesReferences(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	stdout, stderr, code := r.runSplit("create", "--parent", "ding-missing", "Child")
	if code == 0 {
		t.Fatalf("create --parent ding-missing succeeded:\n%s", stdout)
	}
	if !strings.Contains(stdout+stderr, "ding-missing") {
		t.Errorf("the refusal should name the missing ID, got:\n%s", stdout+stderr)
	}

	stdout, stderr, code = r.runSplit("create", "--depends-on", "ding-missing", "Blocked")
	if code == 0 {
		t.Fatalf("create --depends-on ding-missing succeeded:\n%s", stdout)
	}
	if !strings.Contains(stdout+stderr, "ding-missing") {
		t.Errorf("the refusal should name the missing ID, got:\n%s", stdout+stderr)
	}

	// A real parent is accepted, and the created ticket records it.
	parentID := extractCreateID(r.mustRun("create", "Parent"))
	childID := extractCreateID(r.mustRun("create", "--parent", parentID, "Child"))
	if got, _ := r.issueFields(t, childID)["parent"].(string); got != parentID {
		t.Errorf("parent = %q, want %q", got, parentID)
	}
}

// TestDinglesE2E_AllowDanglingRefsConfig covers the config escape hatch: the
// option is what makes separate-branch workflows workable, so it must reach
// create and update as well as dep add.
func TestDinglesE2E_AllowDanglingRefsConfig(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	// A config file cannot be rewritten by dingles, so it is edited directly.
	// Created before the option is switched on: with dangling references
	// enabled, `list` warns before `create` prints anything, and
	// extractCreateID reads only the first line.
	other := extractCreateID(r.mustRun("create", "Other"))

	r.setConfigValue("allow_dangling_refs", true)

	id := extractCreateID(r.mustRun("create", "--parent", "ding-missing", "Child"))
	if got, _ := r.issueFields(t, id)["parent"].(string); got != "ding-missing" {
		t.Errorf("parent = %q, want ding-missing with allow_dangling_refs on", got)
	}

	r.mustRun("update", "--depends-on", "ding-missing", other)
	deps, _ := r.issueFields(t, other)["depends_on"].([]interface{})
	if len(deps) != 1 || deps[0] != "ding-missing" {
		t.Errorf("depends_on = %v, want [ding-missing]", deps)
	}
}

// TestDinglesE2E_DoctorKeepsDanglingRefsWhenConfigured covers decision 19's
// exception through the CLI: doctor --fix reports the skip instead of pruning.
func TestDinglesE2E_DoctorKeepsDanglingRefsWhenConfigured(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(r.mustRun("create", "Child"))
	r.mustRun("update", "--force", "--parent", "ding-missing", id)

	r.setConfigValue("allow_dangling_refs", true)

	out := r.mustRun("doctor", "--fix")
	if !strings.Contains(out, "allow_dangling_refs") {
		t.Errorf("doctor --fix should explain why it left the reference alone, got:\n%s", out)
	}
	if got, _ := r.issueFields(t, id)["parent"].(string); got != "ding-missing" {
		t.Errorf("parent = %q, want the intended reference kept", got)
	}
}
