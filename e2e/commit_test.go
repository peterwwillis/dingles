package e2e

import (
	"os/exec"
	"strings"
	"testing"
)

// TestDinglesE2E_ConcurrentCommitsLoseNothing verifies two commands committing
// at the same time both land on the storage branch: a lost compare-and-swap is
// retried, so neither issue disappears (ding-70efd32d).
func TestDinglesE2E_ConcurrentCommitsLoseNothing(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	type result struct {
		out  string
		code int
	}
	run := func(title string, done chan<- result) {
		cmd := exec.Command(r.bin, "create", "--commit", title)
		cmd.Dir = r.dir
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				code = exitErr.ExitCode()
			} else {
				code = -1
			}
		}
		done <- result{out: string(out), code: code}
	}

	done := make(chan result, 2)
	go run("Concurrent A", done)
	go run("Concurrent B", done)
	for i := 0; i < 2; i++ {
		res := <-done
		if res.code != 0 {
			t.Errorf("concurrent create failed (code=%d):\n%s", res.code, res.out)
		}
	}

	listing := r.mustRun("list")
	for _, want := range []string{"Concurrent A", "Concurrent B"} {
		if !strings.Contains(listing, want) {
			t.Errorf("issue %q was lost by concurrent commits:\n%s", want, listing)
		}
	}
	tree := r.git("ls-tree", "-r", "--name-only", "issues")
	if got := strings.Count(tree, "ding-"); got < 2 {
		t.Errorf("storage branch holds %d issue files, want 2:\n%s", got, tree)
	}
}
