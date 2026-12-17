package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// statsDoc is the published `dingles stats --format json` contract (decisions
// 28 and 39): five counts, one object.
type statsDoc struct {
	Total      int `json:"total"`
	Open       int `json:"open"`
	InProgress int `json:"in_progress"`
	Blocked    int `json:"blocked"`
	Closed     int `json:"closed"`
}

// TestDinglesE2E_StatsFiveCounts verifies the table reports every lifecycle
// state, including blocked, and that the counts add up to the total.
func TestDinglesE2E_StatsFiveCounts(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "Stays open")
	claimed := extractCreateID(t, r.mustRun("create", "Work in flight"))
	r.mustRun("claim", claimed)
	blocked := extractCreateID(t, r.mustRun("create", "Waiting"))
	r.mustRun("update", "--status", "blocked", blocked)
	done := extractCreateID(t, r.mustRun("create", "Finished"))
	r.mustRun("close", done)

	stdout := r.mustRun("stats")
	for _, want := range []string{
		"Total Issues:  4",
		"Open:          1",
		"In Progress:   1",
		"Blocked:       1",
		"Closed:        1",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stats table missing %q, got:\n%s", want, stdout)
		}
	}
}

// TestDinglesE2E_StatsJSON verifies --format json emits the same five numbers
// under documented keys, and that the states sum to the total.
func TestDinglesE2E_StatsJSON(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.mustRun("create", "Stays open")
	claimed := extractCreateID(t, r.mustRun("create", "Work in flight"))
	r.mustRun("claim", claimed)
	blocked := extractCreateID(t, r.mustRun("create", "Waiting"))
	r.mustRun("update", "--status", "blocked", blocked)
	done := extractCreateID(t, r.mustRun("create", "Finished"))
	r.mustRun("close", done)

	stdout, stderr, code := r.runSplit("stats", "--format", "json")
	if code != 0 {
		t.Fatalf("stats --format json failed (%d): %s", code, stderr)
	}

	var doc statsDoc
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stats --format json is not valid JSON: %v\n%s", err, stdout)
	}
	if doc.Total != 4 || doc.Open != 1 || doc.InProgress != 1 || doc.Blocked != 1 || doc.Closed != 1 {
		t.Errorf("unexpected counts: %+v\n%s", doc, stdout)
	}
	if doc.Open+doc.InProgress+doc.Blocked+doc.Closed != doc.Total {
		t.Errorf("state counts must add up to the total: %+v", doc)
	}
}

// TestDinglesE2E_StatsRejectsUnknownFormat keeps the format contract honest:
// a format nothing supports is an error, not a silent fallback to the table.
func TestDinglesE2E_StatsRejectsUnknownFormat(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	_, stderr, code := r.runSplit("stats", "--format", "yaml")
	if code == 0 {
		t.Fatalf("stats --format yaml should fail")
	}
	if !strings.Contains(stderr, "yaml") {
		t.Errorf("the error should name the unsupported format: %s", stderr)
	}
}
