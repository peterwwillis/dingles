package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tagIssue is the slice of an issue the tag tests read back.
type tagIssue struct {
	ID   string   `json:"id"`
	Tags []string `json:"tags"`
}

// tagsOf reads one issue's tag list back through the machine-readable door.
func (r *storageRepo) tagsOf(t *testing.T, id string) []string {
	t.Helper()
	stdout, stderr, code := r.runSplit("show", id, "--format", "json")
	if code != 0 {
		t.Fatalf("show --format json failed: code=%d stderr=%s", code, stderr)
	}
	var issues []tagIssue
	if err := json.Unmarshal([]byte(stdout), &issues); err != nil {
		t.Fatalf("show output is not valid JSON: %v\n%s", err, stdout)
	}
	if len(issues) != 1 {
		t.Fatalf("expected one issue, got %d", len(issues))
	}
	return issues[0].Tags
}

// TestDinglesE2E_TagsFlagCanClear verifies `--tags ""` reaches the store
// (ding-e987681e). The help text has always promised it; the flag path used to
// drop the empty value, so the only way to clear tags was the editor.
func TestDinglesE2E_TagsFlagCanClear(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "--tags", "alpha, beta", "Tagged work"))

	if got := r.tagsOf(t, id); len(got) != 2 || got[0] != "alpha" || got[1] != "beta" {
		t.Fatalf("create stored tags %v, want [alpha beta]", got)
	}

	r.mustRun("update", "--tags", "", id)
	// An empty list and an absent key are the same thing on the way out, so the
	// assertion is "nothing left", not "an empty array".
	if got := r.tagsOf(t, id); len(got) != 0 {
		t.Errorf("--tags \"\" left tags %v, want none", got)
	}

	// The same flag still sets a list, and a command that does not mention tags
	// leaves them alone — that is the difference the presence check buys.
	r.mustRun("update", "--tags", "gamma, delta", id)
	if got := r.tagsOf(t, id); strings.Join(got, ",") != "gamma,delta" {
		t.Errorf("--tags gamma,delta stored %v", got)
	}
	r.mustRun("update", "--title", "Renamed", id)
	if got := r.tagsOf(t, id); strings.Join(got, ",") != "gamma,delta" {
		t.Errorf("a title-only update changed tags to %v", got)
	}

	// Whitespace-only is still "provided but empty", which clears.
	r.mustRun("update", "--tags", "   ", id)
	if got := r.tagsOf(t, id); len(got) != 0 {
		t.Errorf("--tags \"   \" left tags %v, want none", got)
	}
}

// TestDinglesE2E_EditorCanClearEveryTag verifies the same clear through the
// editor form (ding-2b8b1a8d): emptying the tags section must reach the store
// instead of being read as "no changes".
func TestDinglesE2E_EditorCanClearEveryTag(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(t, r.mustRun("create", "--tags", "one, two, three", "Editor tags"))

	clearTags := filepath.Join(t.TempDir(), "clear-tags.sh")
	script := "#!/bin/sh\nsed -i -E '/:tags>>>$/{n;s/.*//}' \"$1\"\n"
	if err := os.WriteFile(clearTags, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	// A saved-but-untouched form stays a no-op, so the check below is about the
	// emptying and not about --edit in general. EDITOR=true is the cheapest way
	// to save the form unmodified (and to keep vi out of a test).
	r.env = append(r.env, "EDITOR=true")
	r.mustRun("update", "--edit", id)
	if got := r.tagsOf(t, id); len(got) != 3 {
		t.Fatalf("an untouched --edit session changed tags to %v", got)
	}

	// Replace rather than append: duplicate EDITOR entries would leave the
	// winner up to libc.
	r.env = []string{"EDITOR=" + clearTags}
	stdout, stderr, code := r.runSplit("update", "--edit", id)
	if code != 0 {
		t.Fatalf("update --edit failed: code=%d stderr=%s", code, stderr)
	}
	// The command must not claim there was nothing to do: that message is the
	// symptom this ticket reported.
	if strings.Contains(stdout, "No changes") {
		t.Errorf("clearing every tag was reported as a no-op:\n%s", stdout)
	}
	if got := r.tagsOf(t, id); len(got) != 0 {
		t.Errorf("editor clear left tags %v, want none", got)
	}
}
