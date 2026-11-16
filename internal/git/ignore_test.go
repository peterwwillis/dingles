package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readGitignore is the raw text of the path, or "" when the file is absent.
func readGitignore(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEnsureIgnoreEntriesAddsBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".gitignore")

	changed, err := EnsureIgnoreEntries(path, ".dingles/", "*.tmp")
	if err != nil {
		t.Fatalf("EnsureIgnoreEntries: %v", err)
	}
	if !changed {
		t.Error("first call should report a change")
	}

	got := readGitignore(t, path)
	for _, want := range []string{".dingles", "*.tmp"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// Entries are written normalized: git treats ".dingles/" and ".dingles" the
	// same, and writing the bare form keeps a later bare-form call a no-op.
	if strings.Contains(got, ".dingles/") {
		t.Errorf("the entry should be normalized to \".dingles\":\n%s", got)
	}
}

func TestEnsureIgnoreEntriesIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".gitignore")
	if _, err := EnsureIgnoreEntries(path, ".dingles/"); err != nil {
		t.Fatal(err)
	}
	before := readGitignore(t, path)

	changed, err := EnsureIgnoreEntries(path, ".dingles/")
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if changed {
		t.Error("a repeated call should be a no-op")
	}
	if after := readGitignore(t, path); after != before {
		t.Errorf("the file changed on the no-op call:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// An entry already present without its trailing slash is the same entry: users
// write ".dingles" by hand, and appending ".dingles/" next to it would be noise.
func TestEnsureIgnoreEntriesTreatsTrailingSlashAsSame(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".gitignore")
	if err := os.WriteFile(path, []byte(".dingles\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	changed, err := EnsureIgnoreEntries(path, ".dingles/")
	if err != nil {
		t.Fatalf("EnsureIgnoreEntries: %v", err)
	}
	if changed {
		t.Errorf("an existing bare entry should satisfy the slash form:\n%s", readGitignore(t, path))
	}
}

// A user's file must survive: entries are appended, never rewritten. Comments and
// blank lines are part of the file's meaning to the people who wrote them.
func TestEnsureIgnoreEntriesPreservesExistingContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".gitignore")
	original := "# build output\n/dist/\n\n*.log\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := EnsureIgnoreEntries(path, ".dingles/"); err != nil {
		t.Fatal(err)
	}

	got := readGitignore(t, path)
	if !strings.HasPrefix(got, original) {
		t.Errorf("existing content was not preserved verbatim:\n%q", got)
	}
	if !strings.Contains(got, ".dingles") {
		t.Errorf("the new entry is missing:\n%s", got)
	}
}

// A file that does not end in a newline must not have the new entry glued onto
// its last line, which would silently change that pattern.
func TestEnsureIgnoreEntriesSeparatesMissingTrailingNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".gitignore")
	if err := os.WriteFile(path, []byte("/dist/"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := EnsureIgnoreEntries(path, ".dingles/"); err != nil {
		t.Fatal(err)
	}

	got := readGitignore(t, path)
	if strings.Contains(got, "/dist/.dingles") {
		t.Fatalf("the new entry was glued onto the previous line:\n%q", got)
	}
	if !strings.Contains(got, "/dist/\n") {
		t.Errorf("the previous pattern was not terminated:\n%q", got)
	}
}

func TestEnsureIgnoreEntriesCreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", ".gitignore")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	changed, err := EnsureIgnoreEntries(path, ".dingles/")
	if err != nil {
		t.Fatalf("EnsureIgnoreEntries: %v", err)
	}
	if !changed {
		t.Error("creating the file is a change")
	}
	if got := readGitignore(t, path); !strings.Contains(got, ".dingles") {
		t.Errorf("missing entry in:\n%s", got)
	}
}

func TestEnsureIgnoreEntriesNoEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".gitignore")

	changed, err := EnsureIgnoreEntries(path)
	if err != nil {
		t.Fatalf("EnsureIgnoreEntries: %v", err)
	}
	if changed {
		t.Error("no entries means no change")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("an empty call should not create the file (err=%v)", err)
	}
}
