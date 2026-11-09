package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2E_AgentsTemplateRules verifies that 'init --agents' embeds the
// agent guardrails learned from field reports (dingles store must only be
// touched via the CLI; state changes go through claim/close/update --status).
func TestDinglesE2E_AgentsTemplateRules(t *testing.T) {
	projectRoot := findProjectRoot(t)
	tmpDir := t.TempDir()

	dinglesBin := filepath.Join(tmpDir, "dingles")
	buildCmd := exec.Command("go", "build", "-o", dinglesBin, "./cmd/dingles")
	buildCmd.Dir = projectRoot
	buildOut, err := buildCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Build failed: %v\n%s", err, buildOut)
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

	cmd := exec.Command(dinglesBin, "init", "--agents")
	cmd.Dir = tmpDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("init --agents failed: %v\n%s", err, out)
	}

	agents, err := os.ReadFile(filepath.Join(tmpDir, "AGENTS.md"))
	if err != nil {
		t.Fatalf("AGENTS.md not created: %v", err)
	}
	agentsText := string(agents)

	for _, want := range []string{
		"NEVER read, grep, or parse the `.dingles/` store directly",
		"`dingles update --status <open|in_progress|closed>`",
		"`.dingles/issues/` and",
		"`dingles doctor --fix`",
	} {
		if !strings.Contains(agentsText, want) {
			t.Errorf("AGENTS.md missing rule: %q\n---\n%s", want, agentsText)
		}
	}

	// Re-running init --agents must update the block in place, not stack copies.
	again := exec.Command(dinglesBin, "init", "--agents")
	again.Dir = tmpDir
	if out, err := again.CombinedOutput(); err != nil {
		t.Fatalf("second init --agents failed: %v\n%s", err, out)
	}
	second, err := os.ReadFile(filepath.Join(tmpDir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(second), "<!-- BEGIN DINGLES INTEGRATION -->"); got != 1 {
		t.Errorf("AGENTS.md holds %d dingles blocks, want 1:\n%s", got, second)
	}

	readme, err := os.ReadFile(filepath.Join(tmpDir, ".dingles", "README.md"))
	if err != nil {
		t.Fatalf(".dingles/README.md not created: %v", err)
	}
	for _, want := range []string{
		"`dingles update --status <status>`",
		"`dingles update --status open <id>`",
	} {
		if !strings.Contains(string(readme), want) {
			t.Errorf(".dingles/README.md missing status rule %q:\n%s", want, readme)
		}
	}
}
