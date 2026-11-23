package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// branchTree returns the paths stored on the issues branch.
func (r *storageRepo) branchTree(branch string) string {
	r.t.Helper()
	return r.tryGit("ls-tree", "-r", "--name-only", branch)
}

// TestDinglesE2E_BranchModeInitStoresTicketsByDefault pins the decision that
// made branch mode's promise true: a repository initialised in branch mode
// commits issue changes, so a created ticket is on the storage branch (the one
// copy git keeps) rather than only in the gitignored cache. Before this, the
// default wrote the ticket to .dingles/issues and nothing else, and
// `git clean -xdf` deleted it.
func TestDinglesE2E_BranchModeInitStoresTicketsByDefault(t *testing.T) {
	r := newStorageRepo(t)

	r.mustRun("init", "--mode", "branch")

	cfg := r.readConfig()
	if cfg["auto_commit"] != true {
		t.Fatalf("a new branch-mode repository must commit by default, config has auto_commit=%v", cfg["auto_commit"])
	}

	out := r.mustRun("create", "Durable ticket")
	id := extractCreateID(t, out)

	tree := r.branchTree("issues")
	if !strings.Contains(tree, id) {
		t.Fatalf("created ticket %s is not on the issues branch:\n%s", id, tree)
	}
	if strings.Contains(out, "Issue changes are local") {
		t.Errorf("a committed change must not warn about local-only storage:\n%s", out)
	}
}

// TestDinglesE2E_CacheOnlyCreateIsLoud verifies the warning names the
// consequence and the command when a repository deliberately turns auto_commit
// off: the ticket then exists only in .dingles/issues, which is gitignored.
func TestDinglesE2E_CacheOnlyCreateIsLoud(t *testing.T) {
	r := newStorageRepo(t)

	r.mustRun("init", "--mode", "branch")
	r.setConfigValue("auto_commit", false)

	res := r.run("create", "Cache-only ticket")
	if res.code != 0 {
		t.Fatalf("create failed: %s", res.out)
	}
	id := extractCreateID(t, res.out)

	for _, want := range []string{"Issue changes are local", "gitignored", "git clean -xdf", "dingles sync"} {
		if !strings.Contains(res.out, want) {
			t.Errorf("the cache-only warning should mention %q:\n%s", want, res.out)
		}
	}
	if strings.Contains(r.branchTree("issues"), id) {
		t.Errorf("auto_commit=false must not write the ticket to the branch: %s", id)
	}
}

// TestDinglesE2E_SyncStoresPendingTickets verifies the standalone `sync`
// command is the universal spelling for "commit and push what is pending", in
// both a repository without a remote and one with a non-origin remote.
func TestDinglesE2E_SyncStoresPendingTickets(t *testing.T) {
	t.Run("local only", func(t *testing.T) {
		r := newStorageRepo(t)
		r.mustRun("init", "--mode", "branch")
		r.setConfigValue("auto_commit", false)

		id := extractCreateID(t, r.mustRun("create", "Pending ticket"))

		out := r.mustRun("sync")
		if !strings.Contains(out, "committed") {
			t.Errorf("sync should say what it stored:\n%s", out)
		}
		if !strings.Contains(r.branchTree("issues"), id) {
			t.Fatalf("sync did not store %s on the issues branch:\n%s", id, r.branchTree("issues"))
		}
	})

	t.Run("non-origin remote", func(t *testing.T) {
		r := newStorageRepo(t)
		backup := filepath.Join(filepath.Dir(r.dir), "backup.git")
		mustCommand(t, "git", "init", "--bare", "-b", "main", backup)
		r.mustGit("remote", "add", "backup", backup)
		r.mustGit("push", "-u", "backup", "main")

		r.mustRun("init", "--mode", "branch")
		r.setConfigValue("auto_commit", false)

		id := extractCreateID(t, r.mustRun("create", "Shared ticket"))
		r.mustRun("sync")

		remoteTip := strings.TrimSpace(string(mustCommand(t, "git", "-C", backup, "rev-parse", "--verify", "refs/heads/issues")))
		localTip := r.branchTip("issues")
		if remoteTip == "" {
			t.Fatal("sync did not push the issues branch to the backup remote")
		}
		if remoteTip != localTip {
			t.Errorf("backup/issues is %s, local issues is %s", remoteTip, localTip)
		}
		if !strings.Contains(r.branchTree("issues"), id) {
			t.Errorf("the pushed branch does not carry %s", id)
		}
	})
}

// TestDinglesE2E_AutoPushUsesOnlyRemote verifies auto_push reaches a remote that
// is not called origin: the remote is resolved instead of assumed.
func TestDinglesE2E_AutoPushUsesOnlyRemote(t *testing.T) {
	r := newStorageRepo(t)
	backup := filepath.Join(filepath.Dir(r.dir), "backup.git")
	mustCommand(t, "git", "init", "--bare", "-b", "main", backup)
	r.mustGit("remote", "add", "backup", backup)
	r.mustGit("push", "-u", "backup", "main")

	r.mustRun("init", "--mode", "branch")
	r.setConfigValue("auto_push", true)

	out := r.mustRun("create", "Pushed ticket")
	if strings.Contains(out, "not on the remote") {
		t.Fatalf("auto_push should not warn with a resolvable remote:\n%s", out)
	}
	if strings.TrimSpace(r.tryGit("rev-parse", "--verify", "--quiet", "refs/heads/issues")) == "" {
		t.Fatal("the issues branch was not created")
	}
	if strings.TrimSpace(string(mustCommand(t, "git", "-C", backup, "rev-parse", "--verify", "refs/heads/issues"))) == "" {
		t.Fatal("auto_push did not reach the backup remote")
	}
}

// TestDinglesE2E_DoctorFixCommitsPendingTickets verifies doctor --fix repairs the
// one drift a user can lose a ticket to: a working copy that is ahead of the
// storage branch. It used to print "Nothing to repair." and leave the ticket in
// the cache.
func TestDinglesE2E_DoctorFixCommitsPendingTickets(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.setConfigValue("auto_commit", false)

	id := extractCreateID(t, r.mustRun("create", "At-risk ticket"))
	if strings.Contains(r.branchTree("issues"), id) {
		t.Fatal("the ticket should be cache-only before the repair")
	}

	out := r.mustRun("doctor", "--fix")
	if !strings.Contains(r.branchTree("issues"), id) {
		t.Fatalf("doctor --fix did not store the pending ticket:\n%s\nbranch:\n%s", out, r.branchTree("issues"))
	}
	if strings.Contains(out, "Nothing to repair") {
		t.Errorf("doctor --fix had work to do and said it had none:\n%s", out)
	}
}
