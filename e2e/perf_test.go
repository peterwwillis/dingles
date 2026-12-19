package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2E_GitProcessCountGuard pins the shape of a branch-mode read and
// write so a later change cannot quietly bring back streaming the whole
// storage branch on every command:
//
//   - with an unchanged tip, `list`, `ready` and `show` run no `cat-file`
//     (the ticket blobs are never streamed) and stay under a small git process
//     count;
//   - `claim` still goes through the commit guards (throwaway index, write-tree,
//     commit-tree, update-ref) and stays bounded.
func TestDinglesE2E_GitProcessCountGuard(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	created := r.mustRun("create", "--commit", "Seed issue")
	id := extractCreateID(t, created)
	// Warm the parsed index cache for the committed tip.
	r.mustRun("list")

	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	shimDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "git.log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"" + logPath + "\"\nexec \"" + realGit + "\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(shimDir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r.env = []string{"PATH=" + shimDir + string(os.PathListSeparator) + os.Getenv("PATH")}

	calls := func(args ...string) []string {
		t.Helper()
		if err := os.Remove(logPath); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		res := r.run(args...)
		if res.code != 0 {
			t.Fatalf("dingles %v failed: %s", args, res.out)
		}
		data, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatalf("git shim wrote nothing for %v: %v", args, err)
		}
		var out []string
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			if line != "" {
				out = append(out, line)
			}
		}
		return out
	}

	const maxReadProcesses = 20
	for _, command := range [][]string{{"list"}, {"ready"}, {"show", id}} {
		got := calls(command...)
		if len(got) > maxReadProcesses {
			t.Errorf("dingles %v ran %d git processes, want at most %d:\n%s",
				command, len(got), maxReadProcesses, strings.Join(got, "\n"))
		}
		for _, call := range got {
			if strings.Contains(call, "cat-file") {
				t.Errorf("dingles %v streamed ticket blobs (cat-file) with an unchanged tip: %s", command, call)
			}
		}
	}

	const maxWriteProcesses = 40
	claim := calls("claim", "--assignee", "bench", id)
	if len(claim) > maxWriteProcesses {
		t.Errorf("claim ran %d git processes, want at most %d:\n%s",
			len(claim), maxWriteProcesses, strings.Join(claim, "\n"))
	}
	joined := strings.Join(claim, "\n")
	for _, want := range []string{"read-tree", "add -f -A", "write-tree", "commit-tree", "update-ref"} {
		if !strings.Contains(joined, want) {
			t.Errorf("claim did not go through the commit guards (%q missing):\n%s", want, joined)
		}
	}
	if n := strings.Count(joined, "cat-file"); n > 1 {
		t.Errorf("claim streamed ticket blobs %d times (cat-file); want at most the new tip's own index fetch:\n%s", n, joined)
	}
}
