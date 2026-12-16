package commands

import (
	"testing"

	"peterw.io/dingles/internal/types"
)

// tryClose closes a ticket through the same write path the `close` alias takes
// (`update` with the closed status preset), returning its error for the tests
// that assert refusals.
func tryClose(c *CLI, id, reason string, force bool) error {
	_, err := c.Update(id, "", "", "", "", "", nil, nil, nil, string(types.StatusClosed), reason, "", "", false, force)
	return err
}

// closeNow is tryClose for fixtures: a closed ticket is setup, not the thing
// under test, so a failure there ends the test immediately.
func closeNow(t *testing.T, c *CLI, id, reason string) *types.Issue {
	t.Helper()

	issue, err := c.Update(id, "", "", "", "", "", nil, nil, nil, string(types.StatusClosed), reason, "", "", false, false)
	if err != nil {
		t.Fatalf("closing %s failed: %v", id, err)
	}
	return issue
}

// mustUpdateStatus moves a fixture ticket to status through Update and ends the
// test if the transition fails.
func mustUpdateStatus(t *testing.T, c *CLI, id string, status types.Status) *types.Issue {
	t.Helper()

	issue, err := c.Update(id, "", "", "", "", "", nil, nil, nil, string(status), "", "", "", false, false)
	if err != nil {
		t.Fatalf("updating %s to %s failed: %v", id, status, err)
	}
	return issue
}
