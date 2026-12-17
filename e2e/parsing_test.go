package e2e

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2E_ArgParsingSafety verifies that argument parsing is
// position-independent and that invalid arguments are fatal with no partial
// application. Regression tests for the parsing-safety overhaul
// (ding-d1ac9e27): an agent's 'update <id> --bogus-flag x --comment y' once
// applied only the comment and reported success.
func TestDinglesE2E_ArgParsingSafety(t *testing.T) {
	projectRoot := findProjectRoot(t)
	tmpDir := t.TempDir()

	dinglesBin := filepath.Join(tmpDir, "dingles")
	buildCmd := exec.Command("go", dinglesBuildArgs(dinglesBin)...)
	buildCmd.Dir = projectRoot
	buildOut, err := buildCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Build failed: %v\n%s", err, buildOut)
	}

	type result struct {
		out  string
		code int
	}
	run := func(args ...string) result {
		cmd := exec.Command(dinglesBin, args...)
		cmd.Dir = tmpDir
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			ee, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatalf("failed to run dingles %v: %v", args, err)
			}
			code = ee.ExitCode()
		}
		return result{out: string(out), code: code}
	}
	runGit := func(args ...string) string {
		args = append([]string{"git"}, args...)
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = tmpDir
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	runGit("init")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "Test")
	runGit("commit", "--allow-empty", "-m", "Initial")

	if r := run("init"); r.code != 0 {
		t.Fatalf("init failed: %s", r.out)
	}

	createOut := run("create", "Parse Target").out
	id := extractCreateID(t, createOut)
	if id == "" {
		t.Fatalf("Failed to extract ID from: %s", createOut)
	}

	t.Run("FlagOrderDoesNotMatter", func(t *testing.T) {
		if r := run("update", id, "--comment", "id first"); r.code != 0 {
			t.Fatalf("update with ID first failed: %s", r.out)
		}
		if r := run("update", "--comment", "id last", id); r.code != 0 {
			t.Fatalf("update with ID last failed: %s", r.out)
		}
		showOut := run("show", id).out
		if !strings.Contains(showOut, "id first") || !strings.Contains(showOut, "id last") {
			t.Errorf("expected both comments regardless of flag order: %s", showOut)
		}
	})

	t.Run("UnknownFlagIsFatalAndAppliesNothing", func(t *testing.T) {
		r := run("update", id, "--bogus", "x", "--comment", "must not land")
		if r.code == 0 {
			t.Fatalf("unknown flag must be fatal, got success: %s", r.out)
		}
		if !strings.Contains(r.out, "flag provided but not defined") || !strings.Contains(r.out, "Usage") {
			t.Errorf("error should name the bad flag and list valid options: %s", r.out)
		}
		showOut := run("show", id).out
		if strings.Contains(showOut, "must not land") {
			t.Errorf("comment applied despite fatal parse error: %s", showOut)
		}
	})

	t.Run("ExtraPositionalIsFatalAndAppliesNothing", func(t *testing.T) {
		r := run("update", id, "junk", "--comment", "must not land")
		if r.code == 0 {
			t.Fatalf("extra positional must be fatal, got success: %s", r.out)
		}
		if !strings.Contains(r.out, "unexpected argument") {
			t.Errorf("error should name the unexpected argument: %s", r.out)
		}
		showOut := run("show", id).out
		if strings.Contains(showOut, "must not land") {
			t.Errorf("comment applied despite fatal argument error: %s", showOut)
		}
	})

	t.Run("UpdateStatusChangesState", func(t *testing.T) {
		// in_progress -> open is the transition the removed reopen command
		// could not do (ding-dc18dec7).
		if r := run("claim", id); r.code != 0 {
			t.Fatalf("claim failed: %s", r.out)
		}
		if r := run("update", "--status", "open", id); r.code != 0 {
			t.Fatalf("update --status open failed: %s", r.out)
		}
		showOut := run("show", "--format", "json", id).out
		if !strings.Contains(showOut, `"status": "open"`) {
			t.Errorf("in_progress issue not moved back to open: %s", showOut)
		}
	})

	t.Run("InvalidStatusIsFatalAndAppliesNothing", func(t *testing.T) {
		r := run("update", "--status", "bogus", "--comment", "must not land", id)
		if r.code == 0 {
			t.Fatalf("invalid --status must be fatal, got success: %s", r.out)
		}
		if !strings.Contains(r.out, "valid values: open, in_progress, blocked, closed") {
			t.Errorf("error should list valid statuses: %s", r.out)
		}
		showOut := run("show", id).out
		if strings.Contains(showOut, "must not land") {
			t.Errorf("comment applied despite invalid status: %s", showOut)
		}
	})

	t.Run("ReopenCommandIsRemoved", func(t *testing.T) {
		r := run("reopen", id)
		if r.code == 0 {
			t.Fatalf("reopen must be gone, got success: %s", r.out)
		}
		if !strings.Contains(r.out, "dingles update --status open") {
			t.Errorf("removal error should name the replacement command: %s", r.out)
		}
	})

	t.Run("MissingPositionalIsFatal", func(t *testing.T) {
		r := run("close", "--reason", "no id given")
		if r.code == 0 {
			t.Fatalf("missing issue ID must be fatal, got success: %s", r.out)
		}
		if !strings.Contains(r.out, "missing required argument") {
			t.Errorf("error should explain what is missing: %s", r.out)
		}
	})

	t.Run("InvalidListFilterIsFatal", func(t *testing.T) {
		r := run("list", "--status", "bogus")
		if r.code == 0 {
			t.Fatalf("invalid --status filter must be fatal, got success: %s", r.out)
		}
		if !strings.Contains(r.out, "valid values: open, in_progress, blocked, closed") {
			t.Errorf("error should list valid values: %s", r.out)
		}
		r = run("list", "--type", "feature")
		if r.code == 0 {
			t.Fatalf("invalid --type filter must be fatal, got success: %s", r.out)
		}
		if !strings.Contains(r.out, "valid values: task, bug, epic") {
			t.Errorf("error should list valid values: %s", r.out)
		}
	})

	t.Run("CloseReopenLifecycle", func(t *testing.T) {
		createOut := run("create", "Lifecycle Target").out
		lid := extractCreateID(t, createOut)
		if lid == "" {
			t.Fatalf("Failed to extract ID from: %s", createOut)
		}
		if r := run("close", lid, "--reason", "premature"); r.code != 0 {
			t.Fatalf("close failed: %s", r.out)
		}
		if r := run("update", "--status", "open", lid); r.code != 0 {
			t.Fatalf("reopen via --status failed: %s", r.out)
		}
		showOut := run("show", "--format", "json", lid).out
		if !strings.Contains(showOut, `"status": "open"`) {
			t.Errorf("issue not reopened: %s", showOut)
		}
		if strings.Contains(showOut, `"closed_reason"`) {
			t.Errorf("closed_reason should be cleared after reopen: %s", showOut)
		}
	})
}
