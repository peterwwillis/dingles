package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2E_DocsMatchHelp verifies the documentation shipped with the
// binary describes the commands and flags the binary actually has. A flag that
// exists only in --help is invisible to readers; one that exists only in the
// README is a lie (ding-5b6d4c13).
func TestDinglesE2E_DocsMatchHelp(t *testing.T) {
	r := newStorageRepo(t)
	root := findProjectRoot(t)

	readme, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatalf("failed to read README.md: %v", err)
	}

	pairs := []struct {
		command string
		flag    string
	}{
		{"status", "--format"},
		{"doctor", "--fix"},
		{"doctor", "--fix-branches"},
		{"claim", "--if-unassigned"},
		{"claim", "--expect-version"},
		{"update", "--if-unassigned"},
		{"update", "--expect-version"},
		{"close", "--if-unassigned"},
		{"close", "--expect-version"},
	}
	for _, pair := range pairs {
		help := r.mustRun("help", pair.command)
		if !strings.Contains(help, pair.flag) {
			t.Errorf("`dingles help %s` does not document %s:\n%s", pair.command, pair.flag, help)
		}
		if !strings.Contains(string(readme), pair.flag) {
			t.Errorf("README does not document %s (used by `dingles %s`)", pair.flag, pair.command)
		}
	}

	globalHelp := r.mustRun("--help")
	for _, command := range []string{"status", "doctor"} {
		if !strings.Contains(globalHelp, command) {
			t.Errorf("global --help does not list the %s command:\n%s", command, globalHelp)
		}
		if !strings.Contains(string(readme), "`dingles "+command) {
			t.Errorf("README command table does not list `dingles %s`", command)
		}
	}
	if !strings.Contains(globalHelp, "--quiet") || !strings.Contains(string(readme), "--quiet") {
		t.Error("--quiet is missing from --help or the README")
	}

	design, err := os.ReadFile(filepath.Join(root, "DESIGN.md"))
	if err != nil {
		t.Fatalf("failed to read DESIGN.md: %v", err)
	}
	designText := string(design)
	for _, want := range []string{
		"## Storage Invariants And Health",
		"tracked-issue-cache",
		"missing-ignore-entries",
		"legacy-config",
		"schema-ahead",
		"refs/dingles/backup/",
	} {
		if !strings.Contains(designText, want) {
			t.Errorf("DESIGN.md is missing %q", want)
		}
	}

	// The config-repair rules are reachable from both entry points.
	for _, doc := range []string{string(readme), designText} {
		if !strings.Contains(doc, "CONFIG_REPAIRS.md") {
			t.Error("README and DESIGN.md should both link CONFIG_REPAIRS.md")
		}
	}

	// The exit-code contract is stated where users look for it.
	if !strings.Contains(string(readme), "The command did what it was asked to do") {
		t.Error("README exit codes should describe success as doing the job")
	}
}
