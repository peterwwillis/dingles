package e2e

import (
	"strconv"
	"strings"
	"testing"
)

// The tests in this file complete the guard flag matrix from decision 13:
// --if-unassigned and --expect-version are registered on claim, update and close,
// and each cell needs a refusal and an allow case through the real binary. Every
// case sets USER explicitly, so the identity a command derives is the test's,
// never the developer's.

// actingIdentity sets the process identity the CLI derives for commands that have
// no --assignee flag (close), and for the ownership guard in general.
func actingIdentity(r *storageRepo, who string) {
	r.env = []string{"USER=" + who}
}

// TestDinglesE2E_UpdateIfUnassigned covers the update column of the matrix: the
// flag refuses an assigned ticket and permits an unassigned one, so "only touch
// free work" scripts can update status safely.
func TestDinglesE2E_UpdateIfUnassigned(t *testing.T) {
	r := newStorageRepo(t)
	actingIdentity(r, "carol")
	r.mustRun("init", "--mode", "branch")

	free := extractCreateID(t, r.mustRun("create", "Free work"))
	if out, _, code := r.runSplit("update", "--status", "in_progress", "--if-unassigned", free); code != 0 {
		t.Fatalf("--if-unassigned must allow an unassigned ticket:\n%s", out)
	}

	held := extractCreateID(t, r.mustRun("create", "Held work"))
	r.mustRun("claim", "--assignee", "alice", held)

	stdout, stderr, code := r.runSplit("update", "--status", "in_progress", "--if-unassigned", held)
	if code == 0 {
		t.Fatalf("--if-unassigned must refuse an assigned ticket:\n%s%s", stdout, stderr)
	}
	if combined := stdout + stderr; !strings.Contains(combined, "--if-unassigned") {
		t.Errorf("the refusal should name the flag:\n%s", combined)
	}

	// Force is the documented way through, and it must work through update too.
	if out, _, code := r.runSplit("update", "--status", "in_progress", "--if-unassigned", "--force", held); code != 0 {
		t.Fatalf("--force should override --if-unassigned on update:\n%s", out)
	}
}

// TestDinglesE2E_CloseIfUnassigned covers the close column: the flag refuses an
// assigned ticket even when the caller is the holder, because that is exactly the
// case a "never touch assigned work" loop must not fall into.
func TestDinglesE2E_CloseIfUnassigned(t *testing.T) {
	r := newStorageRepo(t)
	actingIdentity(r, "carol")
	r.mustRun("init", "--mode", "branch")

	id := extractCreateID(t, r.mustRun("create", "Held by me"))
	r.mustRun("claim", "--assignee", "carol", id)

	stdout, stderr, code := r.runSplit("close", "--if-unassigned", id)
	if code == 0 {
		t.Fatalf("--if-unassigned must refuse even the holder's ticket:\n%s%s", stdout, stderr)
	}
	if combined := stdout + stderr; !strings.Contains(combined, "--if-unassigned") {
		t.Errorf("the refusal should name the flag:\n%s", combined)
	}
	if got := r.onlyIssue(t).Status; got == "closed" {
		t.Fatalf("the ticket was closed despite the refusal")
	}

	if out, _, code := r.runSplit("close", "--if-unassigned", "--force", id); code != 0 {
		t.Fatalf("--force should close it:\n%s", out)
	}
	if got := r.onlyIssue(t).Status; got != "closed" {
		t.Errorf("status = %q after --force, want closed", got)
	}
}

// TestDinglesE2E_ClaimExpectVersion covers the claim column: the version guard is
// a compare-and-swap, and --force is deliberately not an escape from it.
func TestDinglesE2E_ClaimExpectVersion(t *testing.T) {
	r := newStorageRepo(t)
	actingIdentity(r, "carol")
	r.mustRun("init", "--mode", "branch")

	id := extractCreateID(t, r.mustRun("create", "Versioned claim"))
	first := r.onlyIssue(t).Version

	if out, _, code := r.runSplit("claim", "--assignee", "alice", "--expect-version", strconv.Itoa(first), id); code != 0 {
		t.Fatalf("the current version should be accepted:\n%s", out)
	}

	// The claim bumped the version, so the value just used is now stale.
	current := r.onlyIssue(t).Version
	stdout, stderr, code := r.runSplit("claim", "--assignee", "bob", "--expect-version", strconv.Itoa(first), id)
	if code == 0 {
		t.Fatalf("a stale --expect-version must be refused:\n%s%s", stdout, stderr)
	}
	combined := stdout + stderr
	if !strings.Contains(combined, "version mismatch") {
		t.Errorf("the refusal should explain the mismatch:\n%s", combined)
	}
	for _, want := range []string{strconv.Itoa(current), strconv.Itoa(first)} {
		if !strings.Contains(combined, want) {
			t.Errorf("the refusal should name version %s:\n%s", want, combined)
		}
	}

	// --force takes tickets over; it does not rewrite history, so a stale
	// assertion stays refused.
	stdout, stderr, code = r.runSplit("claim", "--assignee", "bob", "--expect-version", strconv.Itoa(first), "--force", id)
	if code == 0 {
		t.Fatalf("--force must not override a stale --expect-version:\n%s%s", stdout, stderr)
	}
	if got := r.onlyIssue(t).Assignee; got != "alice" {
		t.Errorf("assignee = %q after the refusal, want alice", got)
	}
}

// TestDinglesE2E_CloseExpectVersion covers the close column: a stale version is
// refused and the current one closes, so a script cannot close a ticket that
// changed under it.
func TestDinglesE2E_CloseExpectVersion(t *testing.T) {
	r := newStorageRepo(t)
	actingIdentity(r, "carol")
	r.mustRun("init", "--mode", "branch")

	id := extractCreateID(t, r.mustRun("create", "Versioned close"))
	current := r.onlyIssue(t).Version

	stale := strconv.Itoa(current + 1)
	stdout, stderr, code := r.runSplit("close", "--expect-version", stale, id)
	if code == 0 {
		t.Fatalf("a stale --expect-version must be refused:\n%s%s", stdout, stderr)
	}
	if combined := stdout + stderr; !strings.Contains(combined, "version mismatch") {
		t.Errorf("the refusal should explain the mismatch:\n%s", combined)
	}
	if got := r.onlyIssue(t).Status; got == "closed" {
		t.Fatalf("the ticket was closed despite the refusal")
	}

	if out, _, code := r.runSplit("close", "--expect-version", strconv.Itoa(current), id); code != 0 {
		t.Fatalf("the current version should be accepted:\n%s", out)
	}
	if got := r.onlyIssue(t).Status; got != "closed" {
		t.Errorf("status = %q, want closed", got)
	}
}

// TestDinglesE2E_HolderClosesOwnWork walks the ordinary workflow: claim as $USER,
// then close with no flags. This is the path every normal session takes, and it
// is the one a guard bug would break first.
func TestDinglesE2E_HolderClosesOwnWork(t *testing.T) {
	r := newStorageRepo(t)
	actingIdentity(r, "carol")
	r.mustRun("init", "--mode", "branch")

	id := extractCreateID(t, r.mustRun("create", "My ticket"))
	if out, _, code := r.runSplit("claim", "--assignee", "carol", id); code != 0 {
		t.Fatalf("claim as the acting identity should work:\n%s", out)
	}
	if out, _, code := r.runSplit("close", id); code != 0 {
		t.Fatalf("the holder should be able to close their own ticket:\n%s", out)
	}
	if got := r.onlyIssue(t).Status; got != "closed" {
		t.Errorf("status = %q, want closed", got)
	}
}

// TestDinglesE2E_ForeignHolderWithMatchingVersion is the case that catches an
// ownership check short-circuited by a passing version assertion: the caller has
// the right version and still must not touch somebody else's ticket.
func TestDinglesE2E_ForeignHolderWithMatchingVersion(t *testing.T) {
	r := newStorageRepo(t)
	actingIdentity(r, "carol")
	r.mustRun("init", "--mode", "branch")

	id := extractCreateID(t, r.mustRun("create", "Alice's ticket"))
	r.mustRun("claim", "--assignee", "alice", id)
	current := r.onlyIssue(t).Version

	stdout, stderr, code := r.runSplit("update", "--status", "in_progress", "--expect-version", strconv.Itoa(current), id)
	if code == 0 {
		t.Fatalf("a matching version must not license touching another holder's ticket:\n%s%s", stdout, stderr)
	}
	if combined := stdout + stderr; !strings.Contains(combined, "alice") {
		t.Errorf("the refusal should name the holder:\n%s", combined)
	}
	if got := r.onlyIssue(t).Assignee; got != "alice" {
		t.Errorf("assignee = %q after the refusal, want alice", got)
	}
}
