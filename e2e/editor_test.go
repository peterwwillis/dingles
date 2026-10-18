package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2E_EditorWithArguments verifies that $EDITOR values containing
// arguments are honored by --edit instead of being exec'd as a single path
// (ding-7015b039). EDITOR="sed -i 's/^priority: 2$/priority: 3/'" must work:
// the first word is the program, the rest is argv.
func TestDinglesE2E_EditorWithArguments(t *testing.T) {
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

	createOut := run(nil, "create", "--priority", "2", "Editor Args Target").out
	id := extractCreateID(createOut)
	if id == "" {
		t.Fatalf("Failed to extract ID from: %s", createOut)
	}

	// EDITOR with arguments: sed rewrites the priority line in the template.
	sedEditor := "sed -i 's/^priority: 2$/priority: 3/'"
	t.Run("EDITORWithArgumentsWorks", func(t *testing.T) {
		r := run([]string{"EDITOR=" + sedEditor}, "update", id, "--edit")
		if r.code != 0 {
			t.Fatalf("update --edit with EDITOR=%q failed: %s", sedEditor, r.out)
		}
		showOut := run(nil, "show", id).out
		if !strings.Contains(showOut, "P3") {
			t.Errorf("expected priority rewritten to P3 by EDITOR sed command, show output: %s", showOut)
		}
	})

	t.Run("EDITORBarePathStillWorks", func(t *testing.T) {
		r := run([]string{"EDITOR=true"}, "update", id, "--edit")
		if r.code != 0 {
			t.Fatalf("update --edit with a bare EDITOR failed: %s", r.out)
		}
	})
}
