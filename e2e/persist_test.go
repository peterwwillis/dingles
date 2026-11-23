package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rejectPushes installs a pre-receive hook in the bare origin so every push
// fails for a real reason: the remote refuses it. Nothing is mocked, and the
// commit side of the command runs exactly as it does against a healthy remote.
func rejectPushes(t *testing.T, origin string) {
	t.Helper()

	hook := filepath.Join(origin, "hooks", "pre-receive")
	script := "#!/bin/sh\necho 'push rejected by the test hook' >&2\nexit 1\n"
	if err := os.WriteFile(hook, []byte(script), 0o755); err != nil {
		t.Fatalf("failed to install the pre-receive hook: %v", err)
	}
}

// TestDinglesE2E_SyncPushFailureIsAWarning covers the rule that a requested
// commit which cannot be made is an error, while a failed push is a warning:
// the commit the command was asked for did land, so `--commit --sync` still
// exits 0 and only reports the push on stderr.
func TestDinglesE2E_SyncPushFailureIsAWarning(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.commitInit()

	origin := r.addBareOrigin()
	rejectPushes(t, origin)

	stdout, stderr, code := r.runSplit("create", "--commit", "--sync", "Synced but unpushed")
	if code != 0 {
		t.Fatalf("a failed push must not fail the command (exit %d):\n%s%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "Created issue") {
		t.Errorf("the issue output is missing:\n%s", stdout)
	}
	if !strings.Contains(stderr, "Sync failed") {
		t.Errorf("stderr should report the failed push, got:\n%s", stderr)
	}
	if !strings.Contains(stderr, "push rejected by the test hook") {
		t.Errorf("stderr should carry git's reason, got:\n%s", stderr)
	}

	// The commit it was asked to make did happen, on the storage branch.
	stored := r.mustGit("ls-tree", "-r", "--name-only", "issues")
	if !strings.Contains(stored, "ding-") {
		t.Errorf("the issue is not committed on the issues branch:\n%s", stored)
	}
	if log := r.mustGit("log", "-1", "--format=%s", "issues"); !strings.Contains(log, "dingles:") {
		t.Errorf("the last storage-branch commit is not a dingles commit: %q", log)
	}
	if listing := r.mustRun("list"); !strings.Contains(listing, "Synced but unpushed") {
		t.Errorf("the created issue is not listable:\n%s", listing)
	}
}

// TestDinglesE2E_AutoCommitFailureIsAnError covers the config half of the same
// rule: an auto_commit the repository cannot satisfy fails the command, because
// the commit was the point of the setting. The issue itself still exists, which
// is what makes the message ("saved locally but not committed") accurate.
func TestDinglesE2E_AutoCommitFailureIsAnError(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init")
	r.setConfigValue("auto_commit", true)

	stdout, stderr, code := r.runSplit("--no-git", "create", "Saved but uncommitted")
	if code == 0 {
		t.Fatalf("auto_commit without git must fail the command:\n%s%s", stdout, stderr)
	}
	if !strings.Contains(stderr, "issue change saved locally but not committed") {
		t.Errorf("stderr should say the change was saved but not committed, got:\n%s", stderr)
	}
	if !strings.Contains(stderr, "git is not available") {
		t.Errorf("stderr should name the reason, got:\n%s", stderr)
	}

	// The distinction the message draws has to be true: the change landed.
	if listing := r.mustRun("list"); !strings.Contains(listing, "Saved but uncommitted") {
		t.Errorf("the issue was not saved despite the message claiming it was:\n%s", listing)
	}
}

// TestDinglesE2E_StatusFailsOnlyWhenItCannotReport covers status's documented
// failure condition: findings never make it exit non-zero, but being unable to
// produce a report does.
func TestDinglesE2E_StatusFailsOnlyWhenItCannotReport(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init")

	// Replace the config with a directory: readable-or-not is about producing a
	// report at all, and this fails for every user, root included.
	configPath := r.configPath()
	if err := os.Remove(configPath); err != nil {
		t.Fatalf("failed to remove the config: %v", err)
	}
	if err := os.Mkdir(configPath, 0o755); err != nil {
		t.Fatalf("failed to replace the config with a directory: %v", err)
	}

	stdout, stderr, code := r.runSplit("status")
	if code == 0 {
		t.Fatalf("status must fail when it cannot read the config:\n%s%s", stdout, stderr)
	}
	if !strings.Contains(stderr, "config.json") {
		t.Errorf("the error should name the file it could not read, got:\n%s", stderr)
	}
}

// TestDinglesE2E_QuietShorthandSilencesDrift covers `-q`: it is registered as a
// shorthand for --quiet, so a drifted repository must not warn when it is used
// and the command's own output must be untouched.
func TestDinglesE2E_QuietShorthandSilencesDrift(t *testing.T) {
	r := newStorageRepo(t)
	driftStorage(t, r)

	// The long form first, so the two spellings are proven equivalent.
	longOut, longErr, longCode := r.runSplit("--quiet", "list")
	if longCode != 0 {
		t.Fatalf("list --quiet failed (%d):\n%s%s", longCode, longOut, longErr)
	}

	stdout, stderr, code := r.runSplit("-q", "create", "Quiet issue")
	if code != 0 {
		t.Fatalf("create -q failed (%d):\n%s%s", code, stdout, stderr)
	}
	for _, unwanted := range []string{"[WARN]", "fix:"} {
		if strings.Contains(stderr, unwanted) {
			t.Errorf("-q should silence the drift warning, got %q in:\n%s", unwanted, stderr)
		}
	}
	if !strings.Contains(stdout, "Created issue") {
		t.Errorf("the command's own output must survive -q, got:\n%s", stdout)
	}
	if longErr != stderr && strings.Contains(longErr, "[WARN]") {
		t.Errorf("--quiet should silence the drift warning too, got:\n%s", longErr)
	}
}
