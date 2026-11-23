package e2e

import (
	"strings"
	"testing"
)

// refFixture builds a repository with a blocker a dependent points at, plus a
// parent with a child, and returns the ticket IDs.
func refFixture(t *testing.T) (r *storageRepo, blocker, dependent, parent, child string) {
	t.Helper()

	r = newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	blocker = extractCreateID(t, r.mustRun("create", "Blocker"))
	dependent = extractCreateID(t, r.mustRun("create", "--depends-on", blocker, "Dependent"))
	parent = extractCreateID(t, r.mustRun("create", "Parent"))
	child = extractCreateID(t, r.mustRun("create", "--parent", parent, "Child"))
	return r, blocker, dependent, parent, child
}

// TestDinglesE2E_DeleteRefusesReferencedTicket covers decision 22: a delete that
// would break references in other tickets is refused, and --force is not a way
// out of it.
func TestDinglesE2E_DeleteRefusesReferencedTicket(t *testing.T) {
	r, blocker, dependent, parent, child := refFixture(t)

	stdout, stderr, code := r.runSplit("delete", blocker)
	if code == 0 {
		t.Fatalf("delete of a referenced ticket succeeded:\n%s", stdout)
	}
	combined := stdout + stderr
	for _, want := range []string{
		"--update-deps",
		"--allow-dangling-refs",
		dependent + " (depends on " + blocker + ")",
		"--force does not override this",
	} {
		if !strings.Contains(combined, want) {
			t.Errorf("refusal does not mention %q, got:\n%s", want, combined)
		}
	}

	if _, _, code := r.runSplit("show", blocker); code != 0 {
		t.Fatalf("the refused delete removed the ticket")
	}
	if fields := r.issueFields(t, dependent); fields["version"] != float64(1) {
		t.Errorf("dependent version = %v after a refused delete, want 1", fields["version"])
	}

	if stdout, stderr, code := r.runSplit("delete", "--force", blocker); code == 0 {
		t.Fatalf("--force deleted a referenced ticket:\n%s%s", stdout, stderr)
	}

	// --allow-dangling-refs is the declared way to leave the reference broken,
	// and the run names every reference it leaves that way.
	out := r.mustRun("delete", "--allow-dangling-refs", blocker)
	if want := "kept a broken reference: " + dependent + " depends on " + blocker; !strings.Contains(out, want) {
		t.Errorf("output does not report %q, got:\n%s", want, out)
	}
	if fields := r.issueFields(t, dependent); fields["depends_on"] == nil {
		t.Errorf("the reference was dropped even though --allow-dangling-refs was given: %v", fields)
	}

	// The ticket is gone, so the broken edge is now doctor's business.
	doctor := r.mustRun("doctor")
	if !strings.Contains(doctor, "code: dangling-dependency") {
		t.Errorf("doctor does not report the dangling dependency, got:\n%s", doctor)
	}
	if !strings.Contains(doctor, dependent) {
		t.Errorf("doctor does not name the ticket with the dangling reference, got:\n%s", doctor)
	}

	// A parent with children needs its own declaration.
	stdout, stderr, code = r.runSplit("delete", parent)
	if code == 0 {
		t.Fatalf("delete of a parent succeeded:\n%s", stdout)
	}
	combined = stdout + stderr
	for _, want := range []string{"--allow-orphans", child + " (has parent " + parent + ")"} {
		if !strings.Contains(combined, want) {
			t.Errorf("refusal does not mention %q, got:\n%s", want, combined)
		}
	}

	out = r.mustRun("delete", "--allow-orphans", parent)
	if want := "kept a broken reference: " + child + " has parent " + parent; !strings.Contains(out, want) {
		t.Errorf("output does not report %q, got:\n%s", want, out)
	}
}

// TestDinglesE2E_DeleteUpdateDepsRewritesDependents is the other half of
// decision 22: --update-deps drops the reference and rewrites the ticket that
// held it, so nothing dangles afterwards.
func TestDinglesE2E_DeleteUpdateDepsRewritesDependents(t *testing.T) {
	r, blocker, dependent, _, _ := refFixture(t)

	before := r.issueFields(t, dependent)
	if before["depends_on"] == nil {
		t.Fatalf("fixture did not record the dependency: %v", before)
	}

	out := r.mustRun("delete", "--update-deps", blocker)
	if want := "Rewrote 1 ticket(s) so they no longer point at it: " + dependent; !strings.Contains(out, want) {
		t.Errorf("output does not report %q, got:\n%s", want, out)
	}
	if strings.Contains(out, "broken reference") {
		t.Errorf("--update-deps left a broken reference, got:\n%s", out)
	}

	if _, _, code := r.runSplit("show", blocker); code == 0 {
		t.Fatalf("the blocker still exists")
	}

	after := r.issueFields(t, dependent)
	if after["depends_on"] != nil {
		t.Errorf("depends_on = %v after --update-deps, want empty", after["depends_on"])
	}
	if after["version"] != float64(2) {
		t.Errorf("version = %v after the rewrite, want 2", after["version"])
	}

	if doctor := r.mustRun("doctor"); strings.Contains(doctor, "dangling-dependency") {
		t.Errorf("doctor still reports a broken reference after --update-deps:\n%s", doctor)
	}
}

// TestDinglesE2E_CompactRefusesReferencedClosedTicket covers decision 23: the
// same discipline apply to compact, so a compact cannot launder a delete that
// would have been refused.
func TestDinglesE2E_CompactRefusesReferencedClosedTicket(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	closed := extractCreateID(t, r.mustRun("create", "Closed"))
	dependent := extractCreateID(t, r.mustRun("create", "--depends-on", closed, "Dependent"))
	r.mustRun("close", closed)

	stdout, stderr, code := r.runSplit("compact")
	if code == 0 {
		t.Fatalf("compact removed a referenced closed ticket:\n%s", stdout)
	}
	combined := stdout + stderr
	for _, want := range []string{
		"--update-deps",
		"--allow-dangling-refs",
		dependent + " (depends on " + closed + ")",
	} {
		if !strings.Contains(combined, want) {
			t.Errorf("refusal does not mention %q, got:\n%s", want, combined)
		}
	}
	if _, _, code := r.runSplit("show", closed); code != 0 {
		t.Fatalf("the refused compact removed the ticket")
	}

	// A dry run reports the same plan without touching anything.
	out := r.mustRun("compact", "--dry-run", "--update-deps")
	for _, want := range []string{"Would remove 1 closed issue(s)", dependent} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run output does not mention %q, got:\n%s", want, out)
		}
	}
	if _, _, code := r.runSplit("show", closed); code != 0 {
		t.Fatalf("the dry run compacted anyway")
	}

	out = r.mustRun("compact", "--update-deps")
	if want := "Compacted 1 closed issue(s)"; !strings.Contains(out, want) {
		t.Errorf("output does not report %q, got:\n%s", want, out)
	}
	if _, _, code := r.runSplit("show", closed); code == 0 {
		t.Fatalf("the closed ticket survived the compact")
	}
	if fields := r.issueFields(t, dependent); fields["depends_on"] != nil {
		t.Errorf("depends_on = %v after compact --update-deps, want empty", fields["depends_on"])
	}
	if doctor := r.mustRun("doctor"); strings.Contains(doctor, "dangling-dependency") {
		t.Errorf("doctor still reports a broken reference after compact --update-deps:\n%s", doctor)
	}
}

// TestDinglesE2E_CompactDanglingRefsHaveTheirOwnFlag checks compact's third
// outcome: keep the broken reference deliberately, and say so.
func TestDinglesE2E_CompactDanglingRefsHaveTheirOwnFlag(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	closed := extractCreateID(t, r.mustRun("create", "Closed"))
	dependent := extractCreateID(t, r.mustRun("create", "--depends-on", closed, "Dependent"))
	r.mustRun("close", closed)

	out := r.mustRun("compact", "--allow-dangling-refs")
	if want := "kept a broken reference: " + dependent + " depends on " + closed; !strings.Contains(out, want) {
		t.Errorf("output does not report %q, got:\n%s", want, out)
	}
	if fields := r.issueFields(t, dependent); fields["depends_on"] == nil {
		t.Errorf("the reference was dropped even though --allow-dangling-refs was given: %v", fields)
	}
}

// TestDinglesE2E_RemovalHelpDocumentsReferenceFlags keeps the two refusal paths
// discoverable: the flags have to be in the help the refusal points at.
func TestDinglesE2E_RemovalHelpDocumentsReferenceFlags(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	for _, tc := range []struct {
		command string
		flags   []string
	}{
		{"delete", []string{"--update-deps", "--allow-dangling-refs", "--allow-orphans"}},
		{"compact", []string{"--update-deps", "--allow-dangling-refs", "--allow-orphans", "--dry-run"}},
	} {
		stdout, stderr, code := r.runSplit(tc.command, "--help")
		if code != 0 {
			t.Fatalf("%s --help failed: %s", tc.command, stderr)
		}
		for _, flag := range tc.flags {
			if !strings.Contains(stdout, flag) {
				t.Errorf("%s help does not document %q, got:\n%s", tc.command, flag, stdout)
			}
		}
	}
}
