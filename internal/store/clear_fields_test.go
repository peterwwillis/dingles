package store

import (
	"testing"

	"peterw.io/dingles/internal/types"
)

// TestApplyIssueFieldsClearsOnlyWhatIsAsked pins decision 15 at the store: an
// empty description or parent is "unchanged" unless the caller names the field
// in clears, because "" is also a legitimate value for those fields.
func TestApplyIssueFieldsClearsOnlyWhatIsAsked(t *testing.T) {
	tests := []struct {
		name            string
		description     string
		parent          string
		clears          []ClearField
		wantDescription string
		wantParent      string
	}{
		{
			name:            "empty values with no clear leave both alone",
			wantDescription: "body",
			wantParent:      "ding-parent",
		},
		{
			name:            "clear description",
			clears:          []ClearField{ClearDescription},
			wantDescription: "",
			wantParent:      "ding-parent",
		},
		{
			name:            "clear parent",
			clears:          []ClearField{ClearParent},
			wantDescription: "body",
			wantParent:      "",
		},
		{
			name:            "clear both",
			clears:          []ClearField{ClearDescription, ClearParent},
			wantDescription: "",
			wantParent:      "",
		},
		{
			name:            "a new value still lands without a clear",
			description:     "new body",
			parent:          "ding-new-parent",
			wantDescription: "new body",
			wantParent:      "ding-new-parent",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			issue := &types.Issue{
				ID:          "ding-00000001",
				Title:       "Ticket",
				Description: "body",
				Parent:      "ding-parent",
			}

			applyIssueFields(issue, "", test.description, "", test.parent, "", nil, nil, test.clears)

			if issue.Description != test.wantDescription {
				t.Errorf("description = %q, want %q", issue.Description, test.wantDescription)
			}
			if issue.Parent != test.wantParent {
				t.Errorf("parent = %q, want %q", issue.Parent, test.wantParent)
			}
		})
	}
}
