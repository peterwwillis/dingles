package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2E_EditorFormIsSectioned pins the editor form contract
// (ding-a1-bleed): sections are delimited by seeded markers, so
//
//   - an untouched form stores an empty description (it used to store the
//     whole remainder of the template),
//   - text inside a field can look like any section label without being
//     interpreted as one.
func TestDinglesE2E_EditorFormIsSectioned(t *testing.T) {
	projectRoot := findProjectRoot(t)
	tmpDir := t.TempDir()

	dinglesBin := filepath.Join(tmpDir, "dingles")
	buildCmd := exec.Command("go", "build", "-o", dinglesBin, "./cmd/dingles")
	buildCmd.Dir = projectRoot
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("Build failed: %v\n%s", err, out)
	}

	run := func(env []string, args ...string) (string, int) {
		cmd := exec.Command(dinglesBin, args...)
		cmd.Dir = tmpDir
		if len(env) > 0 {
			cmd.Env = append(os.Environ(), env...)
		}
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				t.Fatalf("failed to run dingles %v: %v", args, err)
			}
		}
		return string(out), code
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = tmpDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}

	runGit("init")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "Test")
	runGit("commit", "--allow-empty", "-m", "Initial")

	if out, code := run(nil, "init"); code != 0 {
		t.Fatalf("init failed: %s", out)
	}

	t.Run("UntouchedCreateFormHasNoDescription", func(t *testing.T) {
		out, code := run([]string{"EDITOR=true"}, "create", "--edit", "Bare Create")
		if code != 0 {
			t.Fatalf("create --edit failed: %s", out)
		}
		id := extractCreateID(t, out)
		if id == "" {
			t.Fatalf("could not extract issue ID from: %s", out)
		}
		listOut, _ := run(nil, "list", "--format", "json")
		if !strings.Contains(listOut, id) {
			t.Fatalf("issue %s missing from list: %s", id, listOut)
		}
		if strings.Contains(listOut, "description") {
			t.Errorf("an untouched --edit form must not invent a description: %s", listOut)
		}
	})

	t.Run("SectionLabelsInDescriptionSurviveRoundTrip", func(t *testing.T) {
		description := "title: not a title\ncomment: not a comment\ntags: not tags"
		out, code := run(nil, "create", "--description", description, "Labelled Body")
		if code != 0 {
			t.Fatalf("create failed: %s", out)
		}
		id := extractCreateID(t, out)
		if id == "" {
			t.Fatalf("could not extract issue ID from: %s", out)
		}

		// Saving the form unchanged must leave every field alone.
		if out, code := run([]string{"EDITOR=true"}, "update", id, "--edit"); code != 0 {
			t.Fatalf("update --edit failed: %s", out)
		}

		showOut, _ := run(nil, "show", id)
		for _, want := range []string{"title: not a title", "comment: not a comment", "tags: not tags"} {
			if !strings.Contains(showOut, want) {
				t.Errorf("description lost %q after --edit round trip:\n%s", want, showOut)
			}
		}
		if strings.Contains(showOut, "Comments:") {
			t.Errorf("a label inside the description must not create a comment:\n%s", showOut)
		}
	})
}
