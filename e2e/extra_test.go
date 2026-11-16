package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// extractCreateID returns the ID `create` reported.
//
// It scans every line, because a read-time warning (a dangling dependency, a
// stale storage mode) is printed on stderr before `Created issue ding-…` and so
// becomes the first line of the combined output; reading only the first line
// silently returned an empty ID and the test then failed somewhere else with
// `invalid issue ID ""`. Nothing found is a hard failure here, where the
// output is still available to show.
func extractCreateID(t *testing.T, out string) string {
	t.Helper()
	const prefix = "Created issue "
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if name, ok := strings.CutPrefix(trimmed, prefix); ok {
			return strings.TrimSpace(name)
		}
	}
	t.Fatalf("create printed no %q line:\n%s", strings.TrimSpace(prefix), out)
	return ""
}

// TestExtractCreateIDSkipsWarningLines pins the helper's contract: the ID is
// found on whichever line carries it, whatever warning came first.
func TestExtractCreateIDSkipsWarningLines(t *testing.T) {
	tests := []struct {
		name string
		out  string
		want string
	}{
		{
			name: "clean output",
			out:  "Created issue ding-1a2b3c4d\nWarning: Issue changes are local.\n",
			want: "ding-1a2b3c4d",
		},
		{
			name: "warning before the ID",
			out: "[WARN] dependency ding-ffffffff does not exist\n" +
				"  fix: dingles dep add ... or --force\n" +
				"Created issue ding-1a2b3c4d\nWarning: Issue changes are local.\n",
			want: "ding-1a2b3c4d",
		},
		{
			name: "indented line",
			out:  "\n   Created issue ding-1a2b3c4d   \n",
			want: "ding-1a2b3c4d",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := extractCreateID(t, test.out); got != test.want {
				t.Errorf("extractCreateID(%q) = %q, want %q", test.out, got, test.want)
			}
		})
	}
}

func TestDinglesE2EUpdateFields(t *testing.T) {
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
	runGit("commit", "--allow-empty", "-m", "Initial")

	run("init")
	createOut := run("create", "Original Title")
	id := extractCreateID(t, createOut)
	if id == "" {
		t.Fatalf("Failed to extract ID from: %s", createOut)
	}

	// The parent must be a ticket that exists, and a ticket cannot be its own
	// parent (decision 17).
	parentID := extractCreateID(t, run("create", "Parent Title"))
	if parentID == "" {
		t.Fatal("Failed to create the parent ticket")
	}

	updateOut := run("update", "--title", "New Title", "--type", "bug", "--priority", "2", "--parent", parentID, id)
	if !strings.Contains(updateOut, "Updated issue") {
		t.Fatalf("Update failed: %s", updateOut)
	}

	showOut := run("show", "--format", "json", id)
	if !strings.Contains(showOut, `"title": "New Title"`) {
		t.Errorf("Title not updated in show output: %s", showOut)
	}
	if !strings.Contains(showOut, `"type": "bug"`) {
		t.Errorf("Type not updated in show output: %s", showOut)
	}
	if !strings.Contains(showOut, `"priority": 2`) {
		t.Errorf("Priority not updated in show output: %s", showOut)
	}
	if !strings.Contains(showOut, `"parent": "`+parentID+`"`) {
		t.Errorf("Parent not updated in show output: %s", showOut)
	}
}

func TestDinglesE2EReopenViaStatus(t *testing.T) {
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
	runGit("commit", "--allow-empty", "-m", "Initial")

	run("init")
	createOut := run("create", "Lifecycle")
	id := extractCreateID(t, createOut)
	if id == "" {
		t.Fatalf("Failed to extract ID from: %s", createOut)
	}

	run("close", "--reason", "done", id)
	updateOut := run("update", "--status", "open", id)
	if !strings.Contains(updateOut, "Updated issue") {
		t.Fatalf("Reopen via --status failed: %s", updateOut)
	}

	showOut := run("show", "--format", "json", id)
	if !strings.Contains(showOut, `"status": "open"`) {
		t.Errorf("Issue not reopened: %s", showOut)
	}
	if strings.Contains(showOut, `"closed_reason"`) {
		t.Errorf("closed_reason should be cleared after reopen: %s", showOut)
	}
}

func TestDinglesE2EReopenViaStatusWithoutForce(t *testing.T) {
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
	runGit("commit", "--allow-empty", "-m", "Initial")

	run("init")
	createOut := run("create", "Reopen without force")
	id := extractCreateID(t, createOut)
	if id == "" {
		t.Fatalf("Failed to extract ID from: %s", createOut)
	}

	run("close", "--reason", "done", id)

	updateOut := run("update", "--status", "open", id)
	if !strings.Contains(updateOut, "Updated issue") {
		t.Fatalf("Reopen via --status without --force should work: %s", updateOut)
	}

	showOut := run("show", "--format", "json", id)
	if !strings.Contains(showOut, `"status": "open"`) {
		t.Errorf("Issue not reopened: %s", showOut)
	}
	if strings.Contains(showOut, `"closed_reason"`) {
		t.Errorf("closed_reason should be cleared after reopen: %s", showOut)
	}
}

func TestDinglesE2ECircularDep(t *testing.T) {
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
	runGit("commit", "--allow-empty", "-m", "Initial")

	run("init")
	a := extractCreateID(t, run("create", "A"))
	b := extractCreateID(t, run("create", "B"))
	c := extractCreateID(t, run("create", "C"))

	run("dep", "add", b, a)
	run("dep", "add", c, b)

	out := run("dep", "add", a, c)
	if !strings.Contains(out, "circular") {
		t.Fatalf("Expected circular dependency error, got: %s", out)
	}
}

func TestDinglesE2EDepRemove(t *testing.T) {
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
	runGit("commit", "--allow-empty", "-m", "Initial")

	run("init")
	parent := extractCreateID(t, run("create", "Parent"))
	child := extractCreateID(t, run("create", "Child"))

	addOut := run("dep", "add", child, parent)
	if !strings.Contains(addOut, "Added dependency") {
		t.Fatalf("Dep add failed: %s", addOut)
	}

	removeOut := run("dep", "remove", child, parent)
	if !strings.Contains(removeOut, "Removed dependency") {
		t.Fatalf("Dep remove failed: %s", removeOut)
	}

	showOut := run("show", "--format", "json", child)
	if strings.Contains(showOut, parent) {
		t.Errorf("Dependency not removed: %s", showOut)
	}
}

func TestDinglesE2EClosedUpdateNeedsNoForce(t *testing.T) {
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
	runGit("commit", "--allow-empty", "-m", "Initial")

	run("init")
	id := extractCreateID(t, run("create", "Closed Issue"))
	run("close", "--reason", "done", id)

	// Closed is a state, not a lock (decision 21): the edit lands without
	// --force and does not reopen the issue.
	updateOut := run("update", "--title", "Renamed after close", id)
	if !strings.Contains(updateOut, "Updated issue") {
		t.Fatalf("Expected updating a closed issue to succeed, got: %s", updateOut)
	}
	showOut := run("show", id)
	if !strings.Contains(showOut, "Renamed after close") {
		t.Errorf("the rename did not land: %s", showOut)
	}
	if !hasFieldValue(showOut, "Status:", "closed") {
		t.Errorf("the edit should not reopen the issue: %s", showOut)
	}
}

func TestDinglesE2EJSONLMode(t *testing.T) {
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
	runGit("commit", "--allow-empty", "-m", "Initial")

	initOut := run("init", "--mode", "jsonl")
	if !strings.Contains(initOut, "Storage: current") {
		t.Fatalf("JSONL init failed: %s", initOut)
	}

	createOut := run("create", "JSONL Issue")
	if !strings.Contains(createOut, "Created issue") {
		t.Fatalf("Create failed in JSONL mode: %s", createOut)
	}

	listOut := run("list")
	if !strings.Contains(listOut, "JSONL Issue") {
		t.Fatalf("List failed in JSONL mode: %s", listOut)
	}

	eventsPath := filepath.Join(tmpDir, ".dingles", "events.jsonl")
	if _, err := os.Stat(eventsPath); os.IsNotExist(err) {
		t.Fatal("events.jsonl not created for JSONL mode")
	}
}
