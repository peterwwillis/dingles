package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// committedFile writes rel and commits it, so the file is actually tracked — the
// state UntrackPaths exists to undo.
func committedFile(t *testing.T, repo, rel, content string) {
	t.Helper()
	writeFile(t, repo, rel, content)
	gitRun(t, repo, "add", rel)
	gitRun(t, repo, "commit", "-m", "track "+rel)
}

func TestUntrackPathsKeepsFileOnDisk(t *testing.T) {
	g, dir := newTestRepo(t)
	committedFile(t, dir, "notes/keep.txt", "hello")

	if err := g.UntrackPaths("notes"); err != nil {
		t.Fatalf("UntrackPaths: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "notes/keep.txt")); err != nil {
		t.Fatalf("the file must stay on disk: %v", err)
	}
	if tracked := gitOutput(t, dir, "ls-files"); strings.Contains(tracked, "notes/keep.txt") {
		t.Errorf("the path is still tracked:\n%s", tracked)
	}
}

// git rm --cached fails on a pathspec that matches nothing, and the error must
// reach the caller: a silent no-op would let a repair claim success without
// having changed anything.
func TestUntrackPathsReportsUnknownPath(t *testing.T) {
	g, dir := newTestRepo(t)

	err := g.UntrackPaths("does-not-exist")
	if err == nil {
		t.Fatal("an untracked path should be an error")
	}
	if !strings.Contains(err.Error(), "does-not-exist") {
		t.Errorf("the error should name the path: %v", err)
	}
	_ = dir
}

func TestUntrackPathsNoPathsIsNoOp(t *testing.T) {
	g, _ := newTestRepo(t)
	if err := g.UntrackPaths(); err != nil {
		t.Fatalf("no paths should be a no-op: %v", err)
	}
}

func TestBackupRefPointsAtCommit(t *testing.T) {
	g, dir := newTestRepo(t)
	head := gitOutput(t, dir, "rev-parse", "HEAD")

	ref, err := g.BackupRef("issues/main", head)
	if err != nil {
		t.Fatalf("BackupRef: %v", err)
	}

	if !strings.HasPrefix(ref, "refs/dingles/backup/issues/main-") {
		t.Errorf("unexpected ref name %q", ref)
	}
	if got := gitOutput(t, dir, "rev-parse", ref); got != head {
		t.Errorf("ref points at %q, want %q", got, head)
	}
}

// Two repairs in the same second must not overwrite each other's backup, which is
// what the nanosecond timestamp in the ref name is for.
func TestBackupRefIsUniquePerCall(t *testing.T) {
	g, dir := newTestRepo(t)
	head := gitOutput(t, dir, "rev-parse", "HEAD")

	first, err := g.BackupRef("repair", head)
	if err != nil {
		t.Fatal(err)
	}
	second, err := g.BackupRef("repair", head)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("two backups reused the ref %q", first)
	}

	refs := gitOutput(t, dir, "for-each-ref", "--format=%(refname)", "refs/dingles/backup")
	if n := len(strings.Split(refs, "\n")); n != 2 {
		t.Errorf("expected 2 backup refs, got %d:\n%s", n, refs)
	}
}

func TestBackupRefValidatesArguments(t *testing.T) {
	g, _ := newTestRepo(t)

	if _, err := g.BackupRef("", "HEAD"); err == nil {
		t.Error("an empty name should be refused")
	}
	if _, err := g.BackupRef("   ", "HEAD"); err == nil {
		t.Error("a blank name should be refused")
	}
	if _, err := g.BackupRef("repair", ""); err == nil {
		t.Error("an empty commit should be refused")
	}
	if _, err := g.BackupRef("repair", "  "); err == nil {
		t.Error("a blank commit should be refused")
	}
}

// A ref cannot be written to an object that is not in the repository, and the
// failure has to surface: a silent backup would let ref surgery proceed with no
// way back.
func TestBackupRefRefusesUnknownCommit(t *testing.T) {
	g, dir := newTestRepo(t)
	const ghost = "0123456789012345678901234567890123456789"

	if _, err := g.BackupRef("repair", ghost); err == nil {
		t.Fatal("a commit that does not exist should be refused")
	}
	if refs := gitOutput(t, dir, "for-each-ref", "--format=%(refname)", "refs/dingles/backup"); refs != "" {
		t.Errorf("a failed backup left refs behind:\n%s", refs)
	}
}

func TestSanitizeRefPart(t *testing.T) {
	cases := map[string]string{
		"issues/main":  "issues/main",
		"a~b^c:d?e*f":  "a-b-c-d-e-f",
		"[x]\\y z":     "x]-y-z",
		"..dots":       "dots",
		"-trimmed-":    "trimmed",
		"plain":        "plain",
		"branch/1/2 3": "branch/1/2-3",
		"?":            "repair",
		"***":          "repair",
	}
	for in, want := range cases {
		if got := sanitizeRefPart(in); got != want {
			t.Errorf("sanitizeRefPart(%q) = %q, want %q", in, got, want)
		}
	}

	// Whatever comes out has to be safe as a single ref path component.
	for _, in := range []string{"a..b", "with space", "~tilde", "^caret", ":colon", "?", "*", "[bracket]", "back\\slash"} {
		got := sanitizeRefPart(in)
		for _, bad := range []string{"..", " ", "~", "^", ":", "?", "*", "[", "\\"} {
			if strings.Contains(got, bad) {
				t.Errorf("sanitizeRefPart(%q) = %q still contains %q", in, got, bad)
			}
		}
		if got == "" {
			t.Errorf("sanitizeRefPart(%q) produced an empty component", in)
		}
	}
}
