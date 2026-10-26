package e2e

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2E_HelpTopicResolution verifies that 'help <cmd>' resolves the
// topic relative to the help word's actual position, even when global flags
// precede the command word (ding-705a8e4e).
func TestDinglesE2E_HelpTopicResolution(t *testing.T) {
	projectRoot := findProjectRoot(t)
	tmpDir := t.TempDir()

	dinglesBin := filepath.Join(tmpDir, "dingles")
	buildCmd := exec.Command("go", "build", "-o", dinglesBin, "./cmd/dingles")
	buildCmd.Dir = projectRoot
	buildOut, err := buildCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Build failed: %v\n%s", err, buildOut)
	}

	run := func(args ...string) string {
		cmd := exec.Command(dinglesBin, args...)
		cmd.Dir = tmpDir
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"plain help topic", []string{"help", "claim"}, "Usage: dingles claim"},
		{"global flag before help", []string{"--no-git", "help", "claim"}, "Usage: dingles claim"},
		{"mode flag before help", []string{"--mode", "jsonl", "help", "show"}, "Usage: dingles show"},
		{"removed command help", []string{"help", "reopen"}, "The 'reopen' command has been removed"},
		{"global flag, bare help", []string{"--no-git", "help"}, "dingles - Simple issue tracker"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := run(tc.args...)
			if !strings.Contains(out, tc.want) {
				t.Errorf("dingles %v: output %q does not contain %q", tc.args, out, tc.want)
			}
			if strings.Contains(out, "Unknown command: help") {
				t.Errorf("dingles %v: mis-resolved the help topic as 'help': %q", tc.args, out)
			}
		})
	}
}
