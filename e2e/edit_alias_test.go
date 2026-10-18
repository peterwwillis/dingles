package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2E_EditAlias verifies 'dingles edit <id>' works as a
// first-class command (alias of 'update <id> --edit'), is discoverable via
// help, and tolerates preceding global flags (ding-55b2708c).
func TestDinglesE2E_EditAlias(t *testing.T) {
	projectRoot := findProjectRoot(t)
	tmpDir := t.TempDir()

	dinglesBin := filepath.Join(tmpDir, "dingles")
	buildCmd := exec.Command("go", "build", "-o", dinglesBin, "./cmd/dingles")
	buildCmd.Dir = projectRoot
	buildOut, err := buildCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Build failed: %v\n%s", err, buildOut)
	}

	type result struct {
		out  string
		code int
	}
	run := func(env []string, args ...string) result {
		cmd := exec.Command(dinglesBin, args...)
		cmd.Dir = tmpDir
		if len(env) > 0 {
			cmd.Env = append(os.Environ(), env...)
		}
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

	if r := run(nil, "init"); r.code != 0 {
		t.Fatalf("init failed: %s", r.out)
	}

	createOut := run(nil, "create", "Edit Alias Target").out
	id := extractCreateID(createOut)
	if id == "" {
		t.Fatalf("Failed to extract ID from: %s", createOut)
	}

	t.Run("EditCommandRewritesFields", func(t *testing.T) {
		// P1 -> P3 via a sed EDITOR, proving the editor round-trip ran.
		r := run([]string{"EDITOR=sed -i 's/^priority: 1$/priority: 3/'"}, "edit", id)
		if r.code != 0 {
			t.Fatalf("edit failed: %s", r.out)
		}
		showOut := run(nil, "show", id).out
		if !strings.Contains(showOut, "P3") {
			t.Errorf("expected priority P3 after edit, show output: %s", showOut)
		}
	})

	t.Run("EditAfterGlobalFlag", func(t *testing.T) {
		r := run([]string{"EDITOR=true"}, "--no-git", "edit", id)
		if r.code != 0 {
			t.Fatalf("--no-git edit failed: %s", r.out)
		}
	})

	t.Run("HelpEditIsDiscoverable", func(t *testing.T) {
		out := run(nil, "help", "edit").out
		if !strings.Contains(out, "Usage: dingles edit") {
			t.Errorf("'help edit' should show edit usage, got: %s", out)
		}
		if strings.Contains(out, "Unknown command") {
			t.Errorf("'help edit' must not report an unknown command: %s", out)
		}
	})

	t.Run("EditMissingPositionalIsFatal", func(t *testing.T) {
		r := run([]string{"EDITOR=true"}, "edit")
		if r.code == 0 {
			t.Errorf("edit without an issue ID should fail: %s", r.out)
		}
	})
}
