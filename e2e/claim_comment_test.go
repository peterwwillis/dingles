package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2E_ClaimComment verifies 'claim <id> --comment' records the
// comment atomically with the claim transition (ding-a4aade63), including
// flag-order independence and all-or-nothing behavior on closed issues.
func TestDinglesE2E_ClaimComment(t *testing.T) {
	projectRoot := findProjectRoot(t)
	tmpDir := t.TempDir()

	dinglesBin := filepath.Join(tmpDir, "dingles")
	buildCmd := exec.Command("go", "build", "-o", dinglesBin, "./cmd/dingles")
	buildCmd.Dir = projectRoot
	buildOut, err := buildCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Build failed: %v\n%s", err, buildOut)
	}

	type result struct {
		out  string
		code int
	}
	run := func(args ...string) result {
		cmd := exec.Command(dinglesBin, args...)
		cmd.Dir = tmpDir
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			ee, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatalf("failed to run dingles %v: %v", args, err)
			}
			code = ee.ExitCode()
		}
		return result{out: string(out), code: code}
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

	if r := run("init"); r.code != 0 {
		t.Fatalf("init failed: %s", r.out)
	}

	createID := func(title string) string {
		out := run("create", title).out
		id := extractCreateID(t, out)
		if id == "" {
			t.Fatalf("Failed to extract ID from: %s", out)
		}
		return id
	}

	t.Run("CommentAfterID", func(t *testing.T) {
		id := createID("Claim Comment After")
		if r := run("claim", id, "--comment", "Starting implementation"); r.code != 0 {
			t.Fatalf("claim --comment failed: %s", r.out)
		}
		showOut := run("show", id).out
		if !strings.Contains(showOut, "Starting implementation") {
			t.Errorf("comment not shown after claim: %s", showOut)
		}
		if !strings.Contains(showOut, "in_progress") {
			t.Errorf("issue not claimed: %s", showOut)
		}
	})

	t.Run("CommentBeforeID", func(t *testing.T) {
		id := createID("Claim Comment Before")
		if r := run("claim", "--comment", "id last", id); r.code != 0 {
			t.Fatalf("claim with comment before ID failed: %s", r.out)
		}
		showOut := run("show", id).out
		if !strings.Contains(showOut, "id last") {
			t.Errorf("comment not shown when flag precedes ID: %s", showOut)
		}
	})

	t.Run("CommentFile", func(t *testing.T) {
		id := createID("Claim Comment File")
		commentFile := filepath.Join(tmpDir, "claim-comment.txt")
		if err := os.WriteFile(commentFile, []byte("comment from file\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if r := run("claim", id, "--comment-file", commentFile); r.code != 0 {
			t.Fatalf("claim --comment-file failed: %s", r.out)
		}
		showOut := run("show", id).out
		if !strings.Contains(showOut, "comment from file") {
			t.Errorf("file comment not shown: %s", showOut)
		}
	})

	t.Run("CommentAndFileMutuallyExclusive", func(t *testing.T) {
		id := createID("Claim Comment Exclusive")
		if r := run("claim", id, "--comment", "x", "--comment-file", "y.txt"); r.code == 0 {
			t.Errorf("expected failure when both --comment and --comment-file given: %s", r.out)
		}
	})

	t.Run("ClosedIssueAllOrNothing", func(t *testing.T) {
		id := createID("Claim Comment Closed")
		if r := run("close", id, "--reason", "done"); r.code != 0 {
			t.Fatalf("close failed: %s", r.out)
		}
		if r := run("claim", id, "--comment", "should not land"); r.code == 0 {
			t.Fatalf("claiming closed issue with comment should fail: %s", r.out)
		}
		showOut := run("show", id).out
		if strings.Contains(showOut, "should not land") {
			t.Errorf("comment must not be applied when claim fails: %s", showOut)
		}
		if !strings.Contains(showOut, "closed") {
			t.Errorf("issue must remain closed: %s", showOut)
		}
	})
}
