package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// issueFields reads one issue's JSON document as a map, so a test can assert on
// fields that only some states carry (closed_reason, closed_at).
func (r *storageRepo) issueFields(t *testing.T, id string) map[string]any {
	t.Helper()
	stdout, stderr, code := r.runSplit("show", id, "--format", "json")
	if code != 0 {
		t.Fatalf("show --format json failed: code=%d stderr=%s", code, stderr)
	}
	var issues []map[string]any
	if err := json.Unmarshal([]byte(stdout), &issues); err != nil {
		t.Fatalf("show output is not valid JSON: %v\n%s", err, stdout)
	}
	if len(issues) != 1 {
		t.Fatalf("expected one issue, got %d", len(issues))
	}
	return issues[0]
}

// TestDinglesE2E_UpdateStatusClosedRecordsReason verifies `update --status
// closed --reason ...` writes the reason it was given (ding-dfee227c), the way
// `close --reason` always has, and that reopening drops it.
func TestDinglesE2E_UpdateStatusClosedRecordsReason(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "Reasoned close"))

	r.mustRun("update", "--status", "closed", "--reason", "shipped in v2.3.0", id)

	fields := r.issueFields(t, id)
	if got, _ := fields["status"].(string); got != "closed" {
		t.Fatalf("status = %q, want closed", got)
	}
	if got, _ := fields["closed_reason"].(string); got != "shipped in v2.3.0" {
		t.Errorf("closed_reason = %q, want %q", got, "shipped in v2.3.0")
	}
	if _, ok := fields["closed_at"].(string); !ok {
		t.Errorf("closed_at should be set: %v", fields["closed_at"])
	}

	// A status change and its reason land in one write, so a comment given at
	// the same time must not disturb either.
	r.mustRun("update", "--status", "open", id)
	fields = r.issueFields(t, id)
	if _, ok := fields["closed_reason"]; ok {
		t.Errorf("reopening should clear closed_reason: %v", fields["closed_reason"])
	}
}

// TestDinglesE2E_ReasonRequiresClosedStatus verifies the guard on the flag
// itself: a reason with no closing status would have nowhere to live, so it is
// a usage error rather than a silently ignored flag.
func TestDinglesE2E_ReasonRequiresClosedStatus(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "Reason without close"))

	for _, args := range [][]string{
		{"update", "--reason", "why", id},
		{"update", "--status", "in_progress", "--reason", "why", id},
		{"update", "--status", "blocked", "--reason", "why", id},
		{"update", "--status", "open", "--reason", "why", id},
	} {
		stdout, stderr, code := r.runSplit(args...)
		if code == 0 {
			t.Errorf("%v succeeded; a reason without --status closed must be refused:\n%s", args, stdout)
			continue
		}
		if combined := stdout + stderr; !strings.Contains(combined, "--reason requires --status closed") {
			t.Errorf("%v should explain the requirement, got:\n%s", args, combined)
		}
	}

	// Nothing was applied by the refusals.
	fields := r.issueFields(t, id)
	if got, _ := fields["status"].(string); got != "open" {
		t.Errorf("status = %q after the refusals, want open", got)
	}
	if version, _ := fields["version"].(float64); version != 1 {
		t.Errorf("version = %v after the refusals, want 1", version)
	}

	// The positive control: the same flag with the closing status is accepted.
	r.mustRun("update", "--status", "closed", "--reason", "why", id)
	if got, _ := r.issueFields(t, id)["closed_reason"].(string); got != "why" {
		t.Errorf("closed_reason = %q, want why", got)
	}
}
