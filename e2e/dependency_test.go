package e2e

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
)

// showJSON returns the parsed `dingles show --format json` document.
//
// The whole output must be one JSON document: consumers decode the stream, and
// a second document after the first makes every decoder but the first fail.
// This helper used to skip to the first `{` because the dependency list
// followed as a separate document (ding-ab41e269); it now demands the whole
// output decode, with nothing trailing it.
func showJSON(t *testing.T, r *storageRepo, id string) map[string]any {
	t.Helper()
	out := strings.TrimSpace(r.mustRun("show", "--format", "json", id))
	decoder := json.NewDecoder(strings.NewReader(out))
	var documents []map[string]any
	if err := decoder.Decode(&documents); err != nil {
		t.Fatalf("show --format json is not JSON: %v\n%s", err, out)
	}
	if len(documents) != 1 {
		t.Fatalf("show --format json returned %d tickets, want 1:\n%s", len(documents), out)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		t.Fatalf("show --format json printed more than one JSON document:\n%s", out)
	}
	return documents[0]
}

// TestDinglesE2E_ShowJSONIsOneDocument pins what ding-ab41e269 was about: the
// dependency list travels inside the ticket object, so `show --format json` is
// a single document that a plain decoder can read to the end. A second
// document would make every consumer but the first decode fail.
func TestDinglesE2E_ShowJSONIsOneDocument(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	base := extractCreateID(r.mustRun("create", "Base"))
	dependent := extractCreateID(r.mustRun("create", "Dependent"))
	r.mustRun("dep", "add", dependent, base)

	stdout := strings.TrimSpace(r.mustRun("show", "--format", "json", dependent))
	decoder := json.NewDecoder(strings.NewReader(stdout))
	var documents []map[string]any
	if err := decoder.Decode(&documents); err != nil {
		t.Fatalf("show --format json is not JSON: %v\n%s", err, stdout)
	}
	if len(documents) != 1 {
		t.Fatalf("show --format json returned %d tickets, want 1:\n%s", len(documents), stdout)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		t.Fatalf("show --format json printed content after the ticket document:\n%s", stdout)
	}

	dependencies, ok := documents[0]["depends_on"].([]any)
	if !ok || len(dependencies) != 1 || dependencies[0] != base {
		t.Fatalf("depends_on = %v, want [%s] inside the ticket object", documents[0]["depends_on"], base)
	}
	if _, ok := documents[0]["dependencies"]; ok {
		t.Fatalf("the ticket object still carries a separate dependencies field: %v", documents[0])
	}
}

// TestDinglesE2E_DepAddValidatesParent covers decision 17 at the CLI: a
// dependency on a ticket that does not exist is refused by name, --force
// records it anyway, and allow_dangling_refs makes that the default for
// repositories whose tickets live on more than one branch or remote.
func TestDinglesE2E_DepAddValidatesParent(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	// Every ticket is created before any dangling reference exists: a read
	// warning would become the first line of the output, and extractCreateID
	// reads the created ID from the first line only.
	child := extractCreateID(r.mustRun("create", "Child"))
	parent := extractCreateID(r.mustRun("create", "Parent"))
	other := extractCreateID(r.mustRun("create", "Second child"))

	stdout, stderr, code := r.runSplit("dep", "add", child, "ding-ffffffff")
	if code == 0 {
		t.Fatalf("a dependency on a missing ticket should be refused:\n%s%s", stdout, stderr)
	}
	combined := stdout + stderr
	for _, want := range []string{"ding-ffffffff", "--force", "allow_dangling_refs"} {
		if !strings.Contains(combined, want) {
			t.Errorf("the refusal should mention %q:\n%s", want, combined)
		}
	}

	// A refused add records nothing.
	if out := r.mustRun("show", child); strings.Contains(out, "ding-ffffffff") {
		t.Errorf("the refused dependency was recorded anyway:\n%s", out)
	}

	// --force is the deliberate override.
	r.mustRun("dep", "add", "--force", child, "ding-ffffffff")
	if out := r.mustRun("show", child); !strings.Contains(out, "ding-ffffffff") {
		t.Errorf("--force did not record the dangling dependency:\n%s", out)
	}

	// A parent that exists needs no force.
	r.mustRun("dep", "add", child, parent)
	if out := r.mustRun("show", child); !strings.Contains(out, parent) {
		t.Errorf("a real parent was not recorded:\n%s", out)
	}

	// The same rule for the config option.
	r.setConfigValue("allow_dangling_refs", true)
	if out, stderr, code := r.runSplit("dep", "add", other, "ding-ffffffff"); code != 0 {
		t.Fatalf("allow_dangling_refs should permit a dangling dependency: code=%d\n%s%s", code, out, stderr)
	}
	if out := r.mustRun("show", other); !strings.Contains(out, "ding-ffffffff") {
		t.Errorf("the dangling dependency was not recorded under allow_dangling_refs:\n%s", out)
	}
}

// TestDinglesE2E_DepAddRejectsSelfDependency verifies the typo case is named: a
// ticket cannot depend on itself, and --force does not make it possible.
func TestDinglesE2E_DepAddRejectsSelfDependency(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	id := extractCreateID(r.mustRun("create", "Lonely"))

	for _, args := range [][]string{
		{"dep", "add", id, id},
		{"dep", "add", "--force", id, id},
	} {
		stdout, stderr, code := r.runSplit(args...)
		if code == 0 {
			t.Fatalf("`dingles %s` should be refused:\n%s%s", strings.Join(args, " "), stdout, stderr)
		}
		if combined := stdout + stderr; !strings.Contains(combined, "cannot depend on itself") {
			t.Errorf("the refusal should say a ticket cannot depend on itself:\n%s", combined)
		}
	}

	if out := r.mustRun("show", id); strings.Contains(out, id+" ") && strings.Contains(out, "Dependencies") {
		// A self edge would show up as a dependency line; the ticket has none.
		if strings.Contains(out, "depends on") {
			t.Errorf("a self-dependency was recorded:\n%s", out)
		}
	}
}

// TestDinglesE2E_DepRemoveIsIdempotent verifies decision 21's remove half: the
// second `dep remove` is a successful no-op — no error, no edit, no version
// bump — so a script can re-run it safely.
func TestDinglesE2E_DepRemoveIsIdempotent(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	parent := extractCreateID(r.mustRun("create", "Parent"))
	child := extractCreateID(r.mustRun("create", "Child"))
	r.mustRun("dep", "add", child, parent)
	r.mustRun("dep", "remove", child, parent)

	afterFirst := showJSON(t, r, child)

	if out, stderr, code := r.runSplit("dep", "remove", child, parent); code != 0 {
		t.Fatalf("re-removing an absent dependency should succeed: code=%d\n%s%s", code, out, stderr)
	}

	afterSecond := showJSON(t, r, child)
	if afterSecond["version"] != afterFirst["version"] {
		t.Errorf("the no-op remove bumped the version: %v -> %v", afterFirst["version"], afterSecond["version"])
	}

	// Nothing follows from a missing dependency, either.
	absent := extractCreateID(r.mustRun("create", "Never a parent"))
	if out, stderr, code := r.runSplit("dep", "remove", child, absent); code != 0 {
		t.Fatalf("removing a dependency that never existed should succeed: code=%d\n%s%s", code, out, stderr)
	}
}

// TestDinglesE2E_ClosedTicketTakesDependencyEdits verifies the last sentence of
// decision 21: closed is a state, not a lock, so dependency edits on a closed
// ticket are ordinary edits.
func TestDinglesE2E_ClosedTicketTakesDependencyEdits(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	parent := extractCreateID(r.mustRun("create", "Parent"))
	child := extractCreateID(r.mustRun("create", "Closed child"))
	r.mustRun("close", "--reason", "done", child)

	r.mustRun("dep", "add", child, parent)
	if out := r.mustRun("show", child); !strings.Contains(out, parent) {
		t.Errorf("adding a dependency to a closed ticket failed:\n%s", out)
	}
	r.mustRun("dep", "remove", child, parent)
	if out := r.mustRun("show", child); strings.Contains(out, parent) {
		t.Errorf("removing a dependency from a closed ticket failed:\n%s", out)
	}
	if status := showJSON(t, r, child)["status"]; status != "closed" {
		t.Errorf("dependency edits reopened the ticket: status=%v", status)
	}
}
