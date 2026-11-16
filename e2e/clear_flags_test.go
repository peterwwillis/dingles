package e2e

import (
	"strings"
	"testing"
)

// TestDinglesE2E_ClearFlags covers decision 15 at the CLI: clearing is explicit
// because an empty string cannot mean both "unchanged" and "clear", and only
// the command line knows which one it is.
func TestDinglesE2E_ClearFlags(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	parent := extractCreateID(t, r.mustRun("create", "Parent"))
	dependency := extractCreateID(t, r.mustRun("create", "Dependency"))
	id := extractCreateID(t, r.mustRun("create", "--description", "Original body", "--parent", parent, "Subject"))

	t.Run("EmptyValueLeavesTheFieldAlone", func(t *testing.T) {
		before := r.issueFields(t, id)["version"]

		r.mustRun("update", "--description", "", id)

		fields := r.issueFields(t, id)
		if fields["description"] != "Original body" {
			t.Errorf("description = %q, want the original body: an empty --description is not a clear", fields["description"])
		}
		if fields["version"] != before {
			t.Errorf("version = %v, want %v: nothing changed, so nothing was written", fields["version"], before)
		}
	})

	t.Run("ClearDescription", func(t *testing.T) {
		r.mustRun("update", "--clear-description", id)

		if fields := r.issueFields(t, id); fields["description"] != nil {
			t.Errorf("description = %q, want it gone", fields["description"])
		}
	})

	t.Run("ClearParent", func(t *testing.T) {
		r.mustRun("update", "--clear-parent", id)

		if fields := r.issueFields(t, id); fields["parent"] != nil {
			t.Errorf("parent = %q, want it gone", fields["parent"])
		}
	})

	t.Run("ClearDependsOn", func(t *testing.T) {
		r.mustRun("dep", "add", id, dependency)
		r.mustRun("update", "--clear-depends-on", id)

		if deps, ok := r.issueFields(t, id)["depends_on"].([]any); ok && len(deps) != 0 {
			t.Errorf("depends_on = %v, want it empty", deps)
		}
	})

	t.Run("EmptyDependsOnClearsLikeTags", func(t *testing.T) {
		// A comma list is a list: given but empty means "none left", the same
		// reading --tags "" already has.
		r.mustRun("dep", "add", id, dependency)
		r.mustRun("update", "--depends-on", "", id)

		if deps, ok := r.issueFields(t, id)["depends_on"].([]any); ok && len(deps) != 0 {
			t.Errorf("depends_on = %v, want it empty", deps)
		}
	})

	t.Run("ContradictionsAreRefused", func(t *testing.T) {
		tests := [][]string{
			{"update", "--clear-description", "--description", "Body", id},
			{"update", "--clear-parent", "--parent", parent, id},
			{"update", "--clear-depends-on", "--depends-on", dependency, id},
		}

		for _, args := range tests {
			result := r.run(args...)
			if result.code == 0 {
				t.Errorf("dingles %v succeeded, want a refusal", args)
				continue
			}
			if !strings.Contains(result.out, "cannot be combined") {
				t.Errorf("dingles %v said %q, want it to name the contradiction", args, result.out)
			}
		}
	})

	t.Run("EditorEmptyingAFieldClearsIt", func(t *testing.T) {
		// The form's own documentation says deleting a section's contents
		// clears it; the emptied field reaches the store as "", which needs the
		// same explicit clear the flags carry.
		r.mustRun("update", "--description", "Second body", "--parent", parent, id)

		r.env = []string{"EDITOR=sed -i -e '/:parent>>>/{n;d}' -e '/:description>>>/{n;d}'"}
		defer func() { r.env = nil }()

		r.mustRun("update", "--edit", id)

		fields := r.issueFields(t, id)
		if fields["description"] != nil {
			t.Errorf("description = %q, want the emptied form to clear it", fields["description"])
		}
		if fields["parent"] != nil {
			t.Errorf("parent = %q, want the emptied form to clear it", fields["parent"])
		}
	})
}
