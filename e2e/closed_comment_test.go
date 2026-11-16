package e2e

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2ECommentOnClosedIssue verifies that:
//  1. comments can be added to closed issues (post-close lessons learned),
//  2. the issue status remains closed afterwards,
//  3. field mutations on closed issues work without --force (closed is a
//     state, not a lock — decision 21) and leave the status alone,
//  4. an update without --priority does not silently reset the priority.
func TestDinglesE2ECommentOnClosedIssue(t *testing.T) {
	projectRoot := findProjectRoot(t)
	tmpDir := t.TempDir()

	run := func(args ...string) string {
		args = append([]string{"./dingles"}, args...)
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = tmpDir
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	runGit := func(args ...string) string {
		args = append([]string{"git"}, args...)
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = tmpDir
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	t.Log("=== Building dingles ===")
	dinglesBin := filepath.Join(tmpDir, "dingles")
	buildCmd := exec.Command("go", "build", "-o", dinglesBin, "./cmd/dingles")
	buildCmd.Dir = projectRoot
	buildOut, err := buildCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Build failed: %v\n%s", err, buildOut)
	}

	runGit("init")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "Test")

	initOut := run("init")
	if !strings.Contains(initOut, "Initialized dingles") {
		t.Fatalf("Init failed: %s", initOut)
	}

	createOut := run("create", "--priority", "3", "Lessons learned ticket")
	if !strings.Contains(createOut, "Created issue") {
		t.Fatalf("Create failed: %s", createOut)
	}
	id := extractCreateID(t, createOut)
	if id == "" {
		t.Fatalf("could not extract issue ID from: %s", createOut)
	}

	// Title-only update must not reset priority (P3 stays P3).
	updateOut := run("update", "--title", "Renamed only", id)
	if !strings.Contains(updateOut, "Updated issue") {
		t.Fatalf("Update failed: %s", updateOut)
	}
	showOut := run("show", id)
	if !hasFieldValue(showOut, "Priority:", "P3") {
		t.Errorf("title-only update should preserve P3 priority, got:\n%s", showOut)
	}

	closeOut := run("close", "--reason", "Done", id)
	if !strings.Contains(closeOut, "Closed issue") {
		t.Fatalf("Close failed: %s", closeOut)
	}

	// Comment on closed issue must succeed and keep status closed.
	cmtOut := run("update", "--comment", "Lessons learned after close", id)
	if !strings.Contains(cmtOut, "Updated issue") {
		t.Fatalf("comment on closed issue failed: %s", cmtOut)
	}
	showOut = run("show", id)
	if !hasFieldValue(showOut, "Status:", "closed") {
		t.Errorf("status should remain closed after comment, got:\n%s", showOut)
	}
	if !strings.Contains(showOut, "Lessons learned after close") {
		t.Errorf("comment should appear in show output, got:\n%s", showOut)
	}

	// Field mutations on a closed issue land without --force and leave the
	// status alone: closed is a state, not a lock (decision 21).
	mutOut := run("update", "--title", "Recorded after close", id)
	if !strings.Contains(mutOut, "Updated issue") {
		t.Errorf("field mutation on a closed issue should succeed, got: %s", mutOut)
	}
	showOut = run("show", id)
	if !hasFieldValue(showOut, "Status:", "closed") {
		t.Errorf("the edit should not reopen the issue, got:\n%s", showOut)
	}
	if !strings.Contains(showOut, "Recorded after close") {
		t.Errorf("the edit should be visible, got:\n%s", showOut)
	}
}

// hasFieldValue reports whether the line starting with label has the trimmed
// remainder equal to want (e.g. "Status:" / "closed").
func hasFieldValue(out, label, want string) bool {
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, label) {
			return strings.TrimSpace(strings.TrimPrefix(line, label)) == want
		}
	}
	return false
}

// end of test
