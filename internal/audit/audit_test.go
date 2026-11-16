package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readEntries parses the log back into entries.
func readEntries(t *testing.T, gitDir string) []Entry {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(gitDir, File))
	if err != nil {
		t.Fatalf("failed to read the audit log: %v", err)
	}
	var entries []Entry
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var entry Entry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("audit line is not valid JSON (%q): %v", line, err)
		}
		entries = append(entries, entry)
	}
	return entries
}

// TestAppendWritesOneLinePerEntry pins the format: one JSON object per line,
// appended, so a crash can cost the line being written and nothing else.
func TestAppendWritesOneLinePerEntry(t *testing.T) {
	gitDir := t.TempDir()

	if err := Append(gitDir, Entry{Event: "commit", Detail: "added 1, removed 0"}); err != nil {
		t.Fatalf("append failed: %v", err)
	}
	if err := Append(gitDir, Entry{Event: "remove", Detail: "removed ding-1234abcd"}); err != nil {
		t.Fatalf("second append failed: %v", err)
	}

	entries := readEntries(t, gitDir)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d: %+v", len(entries), entries)
	}
	if entries[0].Event != "commit" || entries[1].Event != "remove" {
		t.Errorf("entries lost their order or event: %+v", entries)
	}
	if entries[1].Detail != "removed ding-1234abcd" {
		t.Errorf("detail not preserved: %q", entries[1].Detail)
	}
}

// TestAppendFillsInWhoAndWhen verifies an entry always says which build and
// which command line wrote it: the postmortem could not establish either.
func TestAppendFillsInWhoAndWhen(t *testing.T) {
	gitDir := t.TempDir()
	Version = "v9.9.9-test"

	if err := Append(gitDir, Entry{Event: "commit", Dir: "/repo"}); err != nil {
		t.Fatalf("append failed: %v", err)
	}

	entry := readEntries(t, gitDir)[0]
	if entry.Time == "" {
		t.Error("entry has no timestamp")
	}
	if entry.Program != "v9.9.9-test" {
		t.Errorf("entry does not name the build that wrote it: %q", entry.Program)
	}
	if entry.PID == 0 {
		t.Error("entry has no pid")
	}
	if len(entry.Argv) == 0 {
		t.Error("entry has no command line")
	}
	if entry.Dir != "/repo" {
		t.Errorf("entry lost its directory: %q", entry.Dir)
	}
}

// TestAppendNeedsAGitDirectory: the log's whole point is living where a wiped
// working copy cannot take it with it, so it is never written to a bare path.
func TestAppendNeedsAGitDirectory(t *testing.T) {
	if err := Append("", Entry{Event: "commit"}); err == nil {
		t.Fatal("appending without a git directory should fail")
	}
}
