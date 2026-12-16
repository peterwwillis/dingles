package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2E_ModeSwitchMovesTickets verifies decision 32 end to end:
// switching storage modes warns that tickets are stranded in the other layout,
// and `dingles doctor --fix` moves them into the configured store.
func TestDinglesE2E_ModeSwitchMovesTickets(t *testing.T) {
	t.Run("CurrentToBranch", func(t *testing.T) {
		r := newStorageRepo(t)
		r.mustRun("init", "--mode", "current")
		created := r.mustRun("create", "Current ticket")
		id := extractCreateID(t, created)
		if id == "" {
			t.Fatalf("did not get an issue ID from: %s", created)
		}

		res := r.run("init", "--mode", "branch")
		if res.code != 0 {
			t.Fatalf("init --mode branch failed: %s", res.out)
		}
		if !strings.Contains(res.out, "doctor --fix") {
			t.Errorf("mode switch did not warn to run doctor --fix:\n%s", res.out)
		}

		if resFix := r.run("doctor", "--fix"); resFix.code != 0 {
			t.Fatalf("doctor --fix failed: %s", resFix.out)
		}
		listing := r.mustRun("list")
		if !strings.Contains(listing, id) || !strings.Contains(listing, "Current ticket") {
			t.Errorf("ticket did not move into the branch store:\n%s", listing)
		}
	})

	t.Run("BranchToCurrent", func(t *testing.T) {
		r := newStorageRepo(t)
		r.mustRun("init", "--mode", "branch")
		created := r.mustRun("create", "Branch ticket")
		id := extractCreateID(t, created)
		if id == "" {
			t.Fatalf("did not get an issue ID from: %s", created)
		}

		res := r.run("init", "--mode", "current")
		if res.code != 0 {
			t.Fatalf("init --mode current failed: %s", res.out)
		}
		if !strings.Contains(res.out, "doctor --fix") {
			t.Errorf("mode switch did not warn to run doctor --fix:\n%s", res.out)
		}

		if resFix := r.run("doctor", "--fix"); resFix.code != 0 {
			t.Fatalf("doctor --fix failed: %s", resFix.out)
		}
		listing := r.mustRun("list")
		if !strings.Contains(listing, id) || !strings.Contains(listing, "Branch ticket") {
			t.Errorf("ticket did not move into the current-mode store:\n%s", listing)
		}
	})
}

// TestDinglesE2E_CurrentModeWithoutGitRepository verifies decision 32's other
// half: current-mode commands work in a directory that is not a git repository.
func TestDinglesE2E_CurrentModeWorksWithoutGitRepository(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "nogit")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dinglesBin := buildDingles(t, base)

	run := func(args ...string) (string, int) {
		cmd := exec.Command(dinglesBin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				t.Fatalf("failed to run dingles %v: %v", args, err)
			}
		}
		return string(out), code
	}

	if out, code := run("init"); code != 0 {
		t.Fatalf("init without git failed: %s", out)
	}
	createOut, code := run("create", "Offline ticket")
	if code != 0 {
		t.Fatalf("create without git failed: %s", createOut)
	}
	id := extractCreateID(t, createOut)
	if id == "" {
		t.Fatalf("did not get an issue ID from: %s", createOut)
	}
	if out, code := run("list"); code != 0 || !strings.Contains(out, "Offline ticket") {
		t.Errorf("list without git failed or hid the ticket (exit %d):\n%s", code, out)
	}
	if out, code := run("show", id); code != 0 || !strings.Contains(out, "Offline ticket") {
		t.Errorf("show without git failed (exit %d):\n%s", code, out)
	}
	if out, code := run("close", "--reason", "done", id); code != 0 {
		t.Errorf("close without git failed (exit %d):\n%s", code, out)
	}
}

// TestDinglesE2E_CommitRestoreReportsFinding verifies decision 33's reporting
// side: a commit that had to restore issue files the working copy lost says so
// through the usual finding warning, not only in the commit message.
func TestDinglesE2E_CommitRestoreReportsFinding(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "First")

	var victim string
	err := filepath.WalkDir(filepath.Join(r.dir, ".dingles", "issues"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".json") && victim == "" {
			victim = path
		}
		return nil
	})
	if err != nil || victim == "" {
		t.Fatalf("could not find an issue file to remove: %v", err)
	}
	if err := os.Remove(victim); err != nil {
		t.Fatal(err)
	}

	res := r.run("create", "Second")
	if res.code != 0 {
		t.Fatalf("create after a lost file failed: %s", res.out)
	}
	if !strings.Contains(res.out, "restored") {
		t.Errorf("the repairing commit did not report the restore:\n%s", res.out)
	}
	if !strings.Contains(res.out, "incomplete-issue-working-copy") {
		t.Errorf("the restore report is not in the finding-warning shape:\n%s", res.out)
	}
	if listing := r.mustRun("list"); !strings.Contains(listing, "First") {
		t.Errorf("the restored ticket is missing from the listing:\n%s", listing)
	}
}
