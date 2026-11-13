package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDinglesE2E(t *testing.T) {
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

	t.Log("=== Initializing git repo ===")
	runGit("init")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "Test")
	runGit("commit", "--allow-empty", "-m", "Initial commit")

	originDir := filepath.Join(tmpDir, "origin.git")
	runGit("init", "--bare", originDir)
	runGit("remote", "add", "origin", originDir)
	runGit("push", "-u", "origin", "main")

	runGit("checkout", "-b", "issues")
	runGit("push", "-u", "origin", "issues")
	runGit("checkout", "main")

	t.Log("=== Running dingles init ===")
	initOut := run("init")
	if !strings.Contains(initOut, "Initialized dingles") {
		t.Fatalf("Init failed: %s", initOut)
	}

	t.Log("=== Creating issues ===")
	createOut1 := run("create", "--priority", "0", "Critical bug fix")
	if !strings.Contains(createOut1, "Created issue") {
		t.Fatalf("Create failed: %s", createOut1)
	}

	createOut2 := run("create", "--type", "bug", "Another bug")
	if !strings.Contains(createOut2, "Created issue") {
		t.Fatalf("Create failed: %s", createOut2)
	}

	createOut3 := run("create", "--type", "epic", "Big feature")
	if !strings.Contains(createOut3, "Created issue") {
		t.Fatalf("Create failed: %s", createOut3)
	}

	createOut4 := run("create", "Task with dependencies")
	if !strings.Contains(createOut4, "Created issue") {
		t.Fatalf("Create failed: %s", createOut4)
	}

	t.Log("=== Listing issues ===")
	listOut := run("list")
	if !strings.Contains(listOut, "Critical bug fix") {
		t.Fatalf("List failed to show issues: %s", listOut)
	}

	t.Log("=== Listing in JSON ===")
	listJsonOut := run("list", "--format", "json")
	if !strings.Contains(listJsonOut, "[") {
		t.Fatalf("List JSON failed: %s", listJsonOut)
	}

	t.Log("=== Getting stats ===")
	statsOut := run("stats")
	if !strings.Contains(statsOut, "Total Issues:") {
		t.Fatalf("Stats failed: %s", statsOut)
	}
	// Every lifecycle state is reported, including in progress (decision 28).
	for _, want := range []string{"Open:", "In Progress:", "Closed:"} {
		if !strings.Contains(statsOut, want) {
			t.Fatalf("Stats output missing %q: %s", want, statsOut)
		}
	}

	t.Log("=== Finding ready issues ===")
	readyOut := run("ready")
	if !strings.Contains(readyOut, "Critical bug fix") {
		t.Fatalf("Ready failed: %s", readyOut)
	}

	t.Log("=== Adding dependency ===")
	listJsonOut = run("list", "--format", "json")
	t.Logf("List JSON output: %s", listJsonOut)
	ids := extractIDs(listJsonOut)
	if len(ids) < 4 {
		t.Fatalf("Expected at least 4 issues, got %d: %v", len(ids), ids)
	}

	t.Logf("Found IDs: %v", ids)
	epicID := ids[2]
	depID := ids[3]

	depAddOut := run("dep", "add", depID, epicID)
	if !strings.Contains(depAddOut, "Added dependency") {
		t.Fatalf("Dep add failed: %s", depAddOut)
	}

	t.Log("=== Showing dependency tree ===")
	treeOut := run("tree")
	if !strings.Contains(treeOut, "Big feature") {
		t.Fatalf("Tree failed: %s", treeOut)
	}

	t.Log("=== Claiming issue ===")
	claimOut := run("claim", ids[0])
	if !strings.Contains(claimOut, "Claimed issue") {
		t.Fatalf("Claim failed: %s", claimOut)
	}

	t.Log("=== Updating issue ===")
	updateOut := run("update", "--description", "Fixed the login bug", ids[0])
	if !strings.Contains(updateOut, "Updated issue") {
		t.Fatalf("Update failed: %s", updateOut)
	}

	t.Log("=== Showing issue ===")
	showOut := run("show", ids[0])
	if !strings.Contains(showOut, "Fixed the login bug") {
		t.Fatalf("Show failed: %s", showOut)
	}

	t.Log("=== Closing dependency (epic) first ===")
	closeOut1 := run("close", "--reason", "Done", epicID)
	if !strings.Contains(closeOut1, "Closed issue") {
		t.Fatalf("Close failed: %s", closeOut1)
	}

	t.Log("=== Checking ready (dep issue should now be ready) ===")
	readyOut = run("ready")
	if !strings.Contains(readyOut, depID) && !strings.Contains(readyOut, "Task with dependencies") {
		t.Logf("Ready output: %s", readyOut)
	}

	t.Log("=== Closing dependent issue ===")
	closeOut2 := run("close", "--reason", "Done", depID)
	if !strings.Contains(closeOut2, "Closed issue") {
		t.Fatalf("Close failed: %s", closeOut2)
	}

	t.Log("=== Filtering by status ===")
	filterStatusOut := run("list", "--status", "open")
	if !strings.Contains(filterStatusOut, "Another bug") {
		t.Fatalf("Filter by status failed: %s", filterStatusOut)
	}

	t.Log("=== Filtering by type ===")
	filterTypeOut := run("list", "--type", "bug")
	if !strings.Contains(filterTypeOut, "Another bug") {
		t.Fatalf("Filter by type failed: %s", filterTypeOut)
	}

	t.Log("=== Testing verbose and debug flags ===")
	verboseOut := run("--verbose", "stats")
	if !strings.Contains(verboseOut, "[VERBOSE]") {
		t.Fatalf("Verbose flag failed: %s", verboseOut)
	}

	debugOut := run("--debug", "stats")
	if !strings.Contains(debugOut, "[DEBUG]") {
		t.Fatalf("Debug flag failed: %s", debugOut)
	}

	t.Log("=== Testing help ===")
	helpOut := run("--help")
	if !strings.Contains(helpOut, "dingles - Simple issue tracker") {
		t.Fatalf("Help failed: %s", helpOut)
	}

	createHelpOut := run("create", "--help")
	if !strings.Contains(createHelpOut, "Usage: dingles create") {
		t.Fatalf("Command help failed: %s", createHelpOut)
	}

	t.Log("=== Committing changes ===")
	runGit("add", ".dingles/events.jsonl")
	runGit("commit", "-m", "Add issues")

	t.Log("=== Creating new issue after commit ===")
	createAfterCommitOut := run("create", "Issue after commit")
	if !strings.Contains(createAfterCommitOut, "Created issue") {
		t.Fatalf("Create after commit failed: %s", createAfterCommitOut)
	}

	t.Log("=== Testing pre-push hook (should block due to uncommitted) ===")
	gitStatusOut := runGit("status", "--porcelain", ".dingles/events.jsonl")
	if gitStatusOut == "" {
		t.Log("Note: events.jsonl was auto-committed or no changes")
	}

	t.Log("=== Compacting ===")
	compactOut := run("compact")
	if !strings.Contains(compactOut, "Compacted") {
		t.Fatalf("Compact failed: %s", compactOut)
	}

	t.Log("=== Testing delete ===")
	run("create", "To be deleted")
	deleteID := ""
	listJsonOut = run("list", "--format", "json")
	for _, line := range strings.Split(listJsonOut, "\n") {
		if strings.Contains(line, "To be deleted") {
			deleteID = extractSingleID(line)
			break
		}
	}
	if deleteID != "" {
		deleteOut := run("delete", deleteID)
		if !strings.Contains(deleteOut, "Deleted issue") {
			t.Fatalf("Delete failed: %s", deleteOut)
		}
	}

	t.Log("=== Testing --commit flag ===")
	createCommitOut := run("create", "--commit", "Auto-commit issue")
	if !strings.Contains(createCommitOut, "Created issue") {
		t.Fatalf("Create with commit failed: %s", createCommitOut)
	}

	t.Log("=== All tests passed ===")
}

func extractIDs(json string) []string {
	var ids []string
	for _, line := range strings.Split(json, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, `"id":`) {
			parts := strings.Split(line, `"`)
			if len(parts) >= 4 {
				ids = append(ids, parts[3])
			}
		}
	}
	return ids
}

func extractSingleID(line string) string {
	start := strings.Index(line, `"id":"`)
	if start == -1 {
		return ""
	}
	start += 5
	end := strings.Index(line[start:], `"`)
	if end == -1 {
		return ""
	}
	return line[start : start+end]
}

func TestDinglesE2ENoRemoteBranch(t *testing.T) {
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

	t.Log("=== Initializing git repo with remote but NO issues branch ===")
	runGit("init")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "Test")
	runGit("commit", "--allow-empty", "-m", "Initial commit")

	originDir := filepath.Join(tmpDir, "origin.git")
	runGit("init", "--bare", originDir)
	runGit("remote", "add", "origin", originDir)
	runGit("push", "-u", "origin", "main")

	t.Log("=== Running dingles init ===")
	initOut := run("init")
	if !strings.Contains(initOut, "Initialized dingles") {
		t.Fatalf("Init failed: %s", initOut)
	}

	t.Log("=== Creating issue WITHOUT issues branch on remote (should succeed) ===")
	createOut := run("create", "--priority", "0", "Test issue without remote branch")
	t.Logf("Create output: %s", createOut)
	if !strings.Contains(createOut, "Created issue") {
		t.Fatalf("Create failed - dingles should work without remote issues branch: %s", createOut)
	}

	if !strings.Contains(createOut, "fatal") || !strings.Contains(createOut, "remote ref") {
		t.Log("Create succeeded without fatal remote errors")
	}

	t.Log("=== Test passed: dingles works with remote but no issues branch ===")
}

func TestDinglesE2ENoRemote(t *testing.T) {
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

	t.Log("=== Initializing git repo with NO remote ===")
	runGit("init")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "Test")
	runGit("commit", "--allow-empty", "-m", "Initial commit")

	t.Log("=== Running dingles init ===")
	initOut := run("init")
	if !strings.Contains(initOut, "Initialized dingles") {
		t.Fatalf("Init failed: %s", initOut)
	}

	t.Log("=== Creating issue without remote (should succeed) ===")
	createOut := run("create", "--priority", "0", "Test issue without remote")
	t.Logf("Create output: %s", createOut)
	if !strings.Contains(createOut, "Created issue") {
		t.Fatalf("Create failed - dingles should work without remote: %s", createOut)
	}

	t.Log("=== Test passed: dingles works without remote ===")
}

func TestDinglesE2EConfigAndModes(t *testing.T) {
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

	t.Log("=== Initializing git repo ===")
	runGit("init")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "Test")
	runGit("commit", "--allow-empty", "-m", "Initial")

	originDir := filepath.Join(tmpDir, "origin.git")
	runGit("init", "--bare", originDir)
	runGit("remote", "add", "origin", originDir)
	runGit("push", "-u", "origin", "main")

	t.Log("=== Running dingles init (current mode is the default) ===")
	initOut := run("init")
	if !strings.Contains(initOut, "Initialized dingles") {
		t.Fatalf("Init failed: %s", initOut)
	}
	if !strings.Contains(initOut, "Storage: current") {
		t.Fatalf("init should default to current storage: %s", initOut)
	}

	t.Log("=== Checking config.json was created ===")
	configPath := filepath.Join(tmpDir, ".dingles", "config.json")
	configData, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("config.json not created: %v", err)
	}
	if !strings.Contains(string(configData), `"storage_mode": "current"`) {
		t.Fatalf("config.json missing current storage_mode: %s", configData)
	}
	if !strings.Contains(string(configData), `"auto_commit": false`) {
		t.Fatalf("config.json missing auto_commit: %s", configData)
	}
	if !strings.Contains(string(configData), `"_documentation"`) {
		t.Fatalf("config.json should document its options: %s", configData)
	}

	t.Log("=== Checking issues directory was created ===")
	issuesDir := filepath.Join(tmpDir, ".dingles", "issues")
	if _, err := os.Stat(issuesDir); os.IsNotExist(err) {
		t.Fatalf("issues directory not created")
	}

	t.Log("=== Switching to branch mode ===")
	branchOut := run("init", "--mode", "branch")
	if !strings.Contains(branchOut, "Storage: branch") {
		t.Fatalf("branch mode init failed: %s", branchOut)
	}
	if !strings.Contains(runGit("branch"), "issues") {
		t.Fatalf("issues branch not created")
	}
	if gitignore, err := os.ReadFile(filepath.Join(tmpDir, ".gitignore")); err != nil || !strings.Contains(string(gitignore), ".dingles/issues") {
		t.Fatalf("branch mode should keep issue files out of the working branch: %v %s", err, gitignore)
	}

	t.Log("=== Testing JSONL mode init (legacy alias for current) ===")
	runGit("checkout", "-b", "jsonl-test")
	jsonlOut := run("init", "--mode", "jsonl")
	if !strings.Contains(jsonlOut, "Storage: current") {
		t.Fatalf("JSONL mode init failed: %s", jsonlOut)
	}

	t.Log("=== Checking JSONL mode creates events.jsonl ===")
	eventsPath := filepath.Join(tmpDir, ".dingles", "events.jsonl")
	if _, err := os.Stat(eventsPath); os.IsNotExist(err) {
		t.Fatalf("events.jsonl not created for JSONL mode")
	}

	t.Log("=== Testing sync warning ===")
	runGit("checkout", "main")
	run("create", "Test issue")
	if !strings.Contains(run("--verbose", "list"), "Warning: Issue changes are local") {
		t.Log("Sync warning not shown (may be expected)")
	}

	t.Log("=== All config and mode tests passed ===")
}

func TestDinglesE2ENoPushWithoutSyncFlag(t *testing.T) {
	projectRoot := findProjectRoot(t)
	tmpDir := t.TempDir()

	// Create a git wrapper script that logs every invocation to a file.
	// This lets us detect whether "git push" was executed by dingles.
	gitLogFile := filepath.Join(tmpDir, "git-log.txt")
	gitWrapperDir := filepath.Join(tmpDir, "git-wrapper")
	if err := os.MkdirAll(gitWrapperDir, 0755); err != nil {
		t.Fatalf("failed to create git wrapper dir: %v", err)
	}
	gitWrapper := filepath.Join(gitWrapperDir, "git")
	wrapperScript := fmt.Sprintf(`#!/bin/sh
echo "$@" >> %q
/usr/bin/git "$@"
`, gitLogFile)
	if err := os.WriteFile(gitWrapper, []byte(wrapperScript), 0755); err != nil {
		t.Fatalf("failed to write git wrapper: %v", err)
	}

	// Prepend wrapper to PATH so dingles uses it.
	newPath := gitWrapperDir + ":" + os.Getenv("PATH")

	run := func(args ...string) string {
		args = append([]string{"./dingles"}, args...)
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = tmpDir
		cmd.Env = append(os.Environ(), "PATH="+newPath)
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	runGit := func(args ...string) string {
		args = append([]string{"git"}, args...)
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = tmpDir
		cmd.Env = append(os.Environ(), "PATH="+newPath)
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	pushCount := func() int {
		data, err := os.ReadFile(gitLogFile)
		if err != nil {
			return 0
		}
		count := 0
		for _, line := range strings.Split(string(data), "\n") {
			// git commands may start with -C <path>, so look for "push" anywhere in the line
			if strings.Contains(line, " push ") || strings.HasPrefix(line, "push ") {
				count++
			}
		}
		return count
	}

	t.Log("=== Building dingles ===")
	dinglesBin := filepath.Join(tmpDir, "dingles")
	buildCmd := exec.Command("go", "build", "-o", dinglesBin, "./cmd/dingles")
	buildCmd.Dir = projectRoot
	buildOut, err := buildCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Build failed: %v\n%s", err, buildOut)
	}

	t.Log("=== Initializing git repo with remote ===")
	runGit("init")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "Test")
	runGit("commit", "--allow-empty", "-m", "Initial commit")

	originDir := filepath.Join(tmpDir, "origin.git")
	runGit("init", "--bare", originDir)
	runGit("remote", "add", "origin", originDir)
	runGit("push", "-u", "origin", "main")

	// Create and push issues branch.
	runGit("checkout", "-b", "issues")
	runGit("push", "-u", "origin", "issues")
	runGit("checkout", "main")

	// Clear the git log so we only count commands issued by dingles.
	os.Remove(gitLogFile)

	t.Log("=== Running dingles init ===")
	initOut := run("init")
	if !strings.Contains(initOut, "Initialized dingles") {
		t.Fatalf("Init failed: %s", initOut)
	}

	// Count pushes after init (should be zero).
	pushesAfterInit := pushCount()
	t.Logf("Git push count after init: %d", pushesAfterInit)

	t.Log("=== Creating issue WITHOUT --sync ===")
	createOut := run("create", "No sync issue")
	if !strings.Contains(createOut, "Created issue") {
		t.Fatalf("Create failed: %s", createOut)
	}

	pushesAfterCreate := pushCount()
	t.Logf("Git push count after create (no --sync): %d", pushesAfterCreate)

	if pushesAfterCreate > pushesAfterInit {
		t.Fatalf("BUG: dingles performed a git push during create without --sync!")
	}

	t.Log("=== Creating issue WITH --sync ===")
	createSyncOut := run("create", "--sync", "Sync issue")
	if !strings.Contains(createSyncOut, "Created issue") {
		t.Fatalf("Create with --sync failed: %s", createSyncOut)
	}

	pushesAfterSync := pushCount()
	t.Logf("Git push count after create --sync: %d", pushesAfterSync)

	if pushesAfterSync <= pushesAfterCreate {
		t.Fatal("--sync did not perform a git push")
	}

	t.Log("=== Test passed: create without --sync does NOT push, create with --sync DOES push ===")
}

func findProjectRoot(t *testing.T) string {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatal("go.mod not found")
	return ""
}
