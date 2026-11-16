package e2e

import (
	"strings"
	"testing"
)

// TestDinglesE2E_OpenAliasReopens covers `open`: the transition back to open is
// the same write path as `update --status open`, so it also drops the close
// metadata the ticket no longer has.
func TestDinglesE2E_OpenAliasReopens(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "Reopen me"))

	r.mustRun("close", "--reason", "done for now", id)
	if got, _ := r.issueFields(t, id)["status"].(string); got != "closed" {
		t.Fatalf("status = %q before open, want closed", got)
	}

	out := r.mustRun("open", id)
	if !strings.Contains(out, "Opened issue "+id) {
		t.Errorf("open should report the transition it made, got:\n%s", out)
	}

	fields := r.issueFields(t, id)
	if got, _ := fields["status"].(string); got != "open" {
		t.Errorf("status = %q, want open", got)
	}
	if _, ok := fields["closed_reason"]; ok {
		t.Errorf("reopening must clear closed_reason: %v", fields["closed_reason"])
	}
}

// TestDinglesE2E_AliasRejectsConflictingStatus covers the guard the aliases
// need: `close --status open` asks for two contradictory things, and silently
// ignoring one of them is how a script closes a ticket it meant to reopen.
func TestDinglesE2E_AliasRejectsConflictingStatus(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "Contradict me"))

	for _, args := range [][]string{
		{"close", "--status", "open", id},
		{"close", "--status=in_progress", id},
		{"open", "--status", "closed", id},
	} {
		stdout, stderr, code := r.runSplit(args...)
		if code == 0 {
			t.Errorf("%v succeeded; a contradicting --status must be refused:\n%s", args, stdout)
			continue
		}
		if combined := stdout + stderr; !strings.Contains(combined, "contradicts it") {
			t.Errorf("%v should explain the contradiction, got:\n%s", args, combined)
		}
	}

	// Nothing landed, and restating the alias's own status is redundant rather
	// than a conflict.
	if got, _ := r.issueFields(t, id)["status"].(string); got != "open" {
		t.Errorf("status = %q after the refusals, want open", got)
	}
	r.mustRun("close", "--status", "closed", "--reason", "redundant but fine", id)
	if got, _ := r.issueFields(t, id)["status"].(string); got != "closed" {
		t.Errorf("status = %q after close --status closed, want closed", got)
	}
}

// TestDinglesE2E_CloseAliasEnforcesClosedUnderEdit covers the --edit path: the
// editor form carries no status field, so a close --edit has to end closed even
// when the user saves an edit.
func TestDinglesE2E_CloseAliasEnforcesClosedUnderEdit(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "Edit while closing"))
	r.env = []string{"EDITOR=true"}

	r.mustRun("close", "--edit", "--title", "Edited while closing", "--reason", "tidy up", id)

	fields := r.issueFields(t, id)
	if got, _ := fields["status"].(string); got != "closed" {
		t.Errorf("status = %q, want closed", got)
	}
	if got, _ := fields["title"].(string); got != "Edited while closing" {
		t.Errorf("title = %q, want the edited title", got)
	}
	if got, _ := fields["closed_reason"].(string); got != "tidy up" {
		t.Errorf("closed_reason = %q, want tidy up", got)
	}
}

// TestDinglesE2E_CloseForceKeepsClosedAt covers --force: re-closing is only a
// new closure when the reason says something different, so the recorded time a
// ticket was closed must not move for a repeat close.
func TestDinglesE2E_CloseForceKeepsClosedAt(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "Close me twice"))

	r.mustRun("close", "--reason", "first", id)
	first, _ := r.issueFields(t, id)["closed_at"].(string)
	if first == "" {
		t.Fatal("closed_at should be set by the first close")
	}

	// Same reason: a repeat close, so the original timestamp stands.
	r.mustRun("close", "--force", "--reason", "first", id)
	if got, _ := r.issueFields(t, id)["closed_at"].(string); got != first {
		t.Errorf("close --force with the same reason restamped closed_at: %q -> %q", first, got)
	}

	// Different reason: a new explanation, so it replaces the old one.
	r.mustRun("close", "--force", "--reason", "second", id)
	if got, _ := r.issueFields(t, id)["closed_reason"].(string); got != "second" {
		t.Errorf("closed_reason = %q, want second", got)
	}
}
