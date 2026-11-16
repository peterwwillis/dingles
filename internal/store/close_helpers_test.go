package store

import (
	"testing"

	"peterw.io/dingles/internal/types"
)

// closeNow closes a ticket through the same write path the `close` alias takes
// (`update` with the closed status preset). Closing is fixture setup in these
// tests, not the thing under test, so a failure ends the test immediately.
func closeNow(t *testing.T, s Store, id, reason string) *types.Issue {
	t.Helper()

	closed := types.StatusClosed
	issue, err := s.UpdateIssueWithComment(id, "", "", "", "", "", nil, nil, nil, &closed, reason, "", "", false)
	if err != nil {
		t.Fatalf("closing %s failed: %v", id, err)
	}
	return issue
}
