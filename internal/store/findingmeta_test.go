package store

import (
	"strings"
	"testing"

	"peterw.io/dingles/internal/types"
)

// TestFindingMetadataIsComplete enforces the rule that a finding code cannot
// exist without an explanation: a reader who sees a code must be able to learn
// what it means, what it costs, whether this configuration expects it, and what
// to do. Adding a code without a table entry fails here.
func TestFindingMetadataIsComplete(t *testing.T) {
	codes := AllFindingCodes()
	seen := map[FindingCode]bool{}
	for _, code := range codes {
		if seen[code] {
			t.Errorf("code %q is listed twice in AllFindingCodes", code)
		}
		seen[code] = true

		meta, ok := findingMetaTable[code]
		if !ok {
			t.Errorf("finding code %q has no entry in findingMetaTable", code)
			continue
		}
		if strings.TrimSpace(meta.Meaning) == "" {
			t.Errorf("code %q has no meaning", code)
		}
		if strings.TrimSpace(meta.Consequence) == "" {
			t.Errorf("code %q has no consequence", code)
		}
		if meta.Actions == nil {
			t.Errorf("code %q has no actions", code)
			continue
		}
		if actions := meta.Actions(types.DefaultConfig()); len(actions) == 0 {
			t.Errorf("code %q offers no action", code)
		}
	}

	for code := range findingMetaTable {
		if !seen[code] {
			t.Errorf("findingMetaTable has %q, which AllFindingCodes does not list", code)
		}
	}
}

// TestFindingDecorationAttachesExplanation verifies a finding produced where the
// condition is detected comes back with the shared explanation attached, and
// that a producer's own more specific text wins over the table.
func TestFindingDecorationAttachesExplanation(t *testing.T) {
	cfg := types.DefaultConfig()
	cfg.StorageMode = types.ModeBranch

	report := HealthReport{Findings: []Finding{
		{Code: FindingPendingChanges, Severity: SeverityInfo, Message: "specific message"},
		{Code: FindingDanglingDependency, Severity: SeverityWarning, Message: "a depends on b",
			Repair: "dingles dep remove a b"},
	}}
	report.decorate(cfg)

	pending := report.Findings[0]
	if pending.Meaning == "" || pending.Consequence == "" || len(pending.Actions) == 0 {
		t.Fatalf("pending changes was not explained: %+v", pending)
	}
	if pending.CausedBy != "auto_commit: false" {
		t.Errorf("caused by = %q, want auto_commit: false", pending.CausedBy)
	}
	// Branch mode with no auto_commit is the data-loss case, so it is not
	// expected; current mode with the same setting is.
	if pending.Expected {
		t.Error("cache-only changes in branch mode must not be reported as expected")
	}
	if !pending.NeedsAttention() {
		t.Error("a finding that can lose data needs attention")
	}

	// Current mode: the documented default, so expected rather than a fault.
	current := HealthReport{Findings: []Finding{{Code: FindingPendingChanges, Severity: SeverityInfo, Message: "m"}}}
	cur := types.DefaultConfig()
	current.decorate(cur)
	if !current.Findings[0].Expected {
		t.Error("uncommitted changes in current mode are the documented default, not a fault")
	}

	// A specific repair from the producer survives decoration.
	if report.Findings[1].Repair != "dingles dep remove a b" {
		t.Errorf("the producer's repair was overwritten: %q", report.Findings[1].Repair)
	}
}

// TestRemoteDivergenceIsExpectedWithoutAutoPush verifies the classification the
// ticket asked for: a branch that is ahead because pushing is deliberately
// explicit is not a failure, and the report names the key responsible.
func TestRemoteDivergenceIsExpectedWithoutAutoPush(t *testing.T) {
	cfg := types.DefaultConfig()
	cfg.StorageMode = types.ModeBranch
	cfg.AutoPush = false

	report := HealthReport{Findings: []Finding{
		{Code: FindingRemoteDivergence, Severity: SeverityInfo, Message: "issues is 3 ahead"},
	}}
	report.decorate(cfg)

	finding := report.Findings[0]
	if !finding.Expected {
		t.Error("not pushing is a documented default, so divergence is expected")
	}
	if finding.CausedBy != "auto_push: false" {
		t.Errorf("caused by = %q, want auto_push: false", finding.CausedBy)
	}
	var sawAutoPush bool
	for _, action := range finding.Actions {
		if action.ConfigEdit == "auto_push: true" {
			sawAutoPush = true
		}
	}
	if !sawAutoPush {
		t.Errorf("no action changes auto_push: %+v", finding.Actions)
	}

	needs, expected := report.CountNeedsAttention()
	if needs != 0 || expected != 1 {
		t.Errorf("CountNeedsAttention = %d needing, %d expected; want 0, 1", needs, expected)
	}
}
