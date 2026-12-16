package commands

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"

	"peterw.io/dingles/internal/store"
	"peterw.io/dingles/internal/types"
)

func newTestCLI(t *testing.T) *CLI {
	t.Helper()
	tmpDir := t.TempDir()
	s, err := store.New(tmpDir, types.ModeBranch, nil)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	return New(s)
}

func captureStdout(fn func()) string {
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	fn()
	w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	return string(out)
}

// captureStderr mirrors captureStdout for the warnings show sends to stderr.
func captureStderr(fn func()) string {
	old := os.Stderr
	r, w, _ := os.Pipe()
	os.Stderr = w
	fn()
	w.Close()
	os.Stderr = old
	out, _ := io.ReadAll(r)
	return string(out)
}

func TestCLI_Create(t *testing.T) {
	cli := newTestCLI(t)

	issue, err := cli.Create("Test Issue", "A description", string(types.TypeTask), "alice", "", 1, nil, nil, false, false)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if issue.Title != "Test Issue" {
		t.Errorf("title: got %q, want %q", issue.Title, "Test Issue")
	}
	if issue.Description != "A description" {
		t.Errorf("description: got %q, want %q", issue.Description, "A description")
	}
	if issue.Type != types.TypeTask {
		t.Errorf("type: got %s, want %s", issue.Type, types.TypeTask)
	}
	if issue.Priority != types.PriorityP1 {
		t.Errorf("priority: got %d, want %d", issue.Priority, types.PriorityP1)
	}
	if issue.Assignee != "alice" {
		t.Errorf("assignee: got %q, want %q", issue.Assignee, "alice")
	}
	if issue.Status != types.StatusOpen {
		t.Errorf("status: got %s, want %s", issue.Status, types.StatusOpen)
	}
	if issue.Version != 1 {
		t.Errorf("version: got %d, want 1", issue.Version)
	}
	if issue.Hash == "" {
		t.Error("hash should not be empty")
	}
}

func TestCLI_Create_InvalidPriority(t *testing.T) {
	cli := newTestCLI(t)
	if _, err := cli.Create("Bad", "", string(types.TypeTask), "", "", 5, nil, nil, false, false); err == nil {
		t.Error("expected error for priority 5")
	}
	if _, err := cli.Create("Bad", "", string(types.TypeTask), "", "", -1, nil, nil, false, false); err == nil {
		t.Error("expected error for priority -1")
	}
}

func TestCLI_Create_EmptyTitle(t *testing.T) {
	cli := newTestCLI(t)
	if _, err := cli.Create("", "", string(types.TypeTask), "", "", 1, nil, nil, false, false); err == nil {
		t.Error("expected error for empty title")
	}
}

func TestCLI_GetIssue(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Get Me", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)

	got, err := cli.GetIssue(created.ID)
	if err != nil {
		t.Fatalf("get failed: %v", err)
	}
	if got.ID != created.ID {
		t.Errorf("id mismatch: got %s, want %s", got.ID, created.ID)
	}

	if _, err := cli.GetIssue("nonexistent"); err == nil {
		t.Error("expected error for nonexistent issue")
	}
}

func TestCLI_Update_AllFields(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Original", "desc", string(types.TypeTask), "", "", 1, nil, nil, false, false)
	// A parent must name a ticket this clone holds (decision 17).
	parent, _ := cli.Create("Parent", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)

	priority := 2
	updated, err := cli.Update(created.ID, "New Title", "New desc", "bob", parent.ID, string(types.TypeBug), &priority, nil, nil, "", "", "", "", false, false)
	if err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if updated.Title != "New Title" {
		t.Errorf("title: got %q, want %q", updated.Title, "New Title")
	}
	if updated.Description != "New desc" {
		t.Errorf("description: got %q, want %q", updated.Description, "New desc")
	}
	if updated.Assignee != "bob" {
		t.Errorf("assignee: got %q, want %q", updated.Assignee, "bob")
	}
	if updated.Parent != parent.ID {
		t.Errorf("parent: got %q, want %q", updated.Parent, parent.ID)
	}
	if updated.Type != types.TypeBug {
		t.Errorf("type: got %s, want %s", updated.Type, types.TypeBug)
	}
	if updated.Priority != types.PriorityP2 {
		t.Errorf("priority: got %d, want %d", updated.Priority, types.PriorityP2)
	}
	if updated.Version != 2 {
		t.Errorf("version: got %d, want 2", updated.Version)
	}
}

// TestCLI_Update_ClosedIssueIsNotLocked verifies decision 21: closed is a state,
// not a lock. Editing a closed ticket lands without --force and leaves the
// status alone, so a fix or a lesson learned can still be recorded on it.
func TestCLI_Update_ClosedIssueIsNotLocked(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Close Me", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)
	closeNow(t, cli, created.ID, "done")

	updated, err := cli.Update(created.ID, "New Title", "", "", "", "", nil, nil, nil, "", "", "post-close note", "bob", false, false)
	if err != nil {
		t.Fatalf("editing a closed issue should work: %v", err)
	}
	if updated.Status != types.StatusClosed {
		t.Errorf("status: got %s, want it to stay closed", updated.Status)
	}
	if updated.Title != "New Title" {
		t.Errorf("title: got %q, want New Title", updated.Title)
	}
	if len(updated.Comments) != 1 || updated.Comments[0].Body != "post-close note" {
		t.Errorf("the comment did not land: %+v", updated.Comments)
	}
}

func TestCLI_CloseAndReopen(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Lifecycle", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)

	closed := closeNow(t, cli, created.ID, "fixed")
	if closed.Status != types.StatusClosed {
		t.Errorf("status: got %s, want closed", closed.Status)
	}
	if closed.ClosedReason != "fixed" {
		t.Errorf("reason: got %q, want fixed", closed.ClosedReason)
	}
	if closed.ClosedAt == nil {
		t.Error("closed_at should be set")
	}

	reopened, err := cli.Update(created.ID, "", "", "", "", "", nil, nil, nil, string(types.StatusOpen), "", "", "", false, false)
	if err != nil {
		t.Fatalf("reopen via update --status failed: %v", err)
	}
	if reopened.Status != types.StatusOpen {
		t.Errorf("status after reopen: got %s, want open", reopened.Status)
	}
	if reopened.ClosedAt != nil || reopened.ClosedReason != "" {
		t.Errorf("close metadata should be cleared, got closed_at=%v reason=%q", reopened.ClosedAt, reopened.ClosedReason)
	}
}

func TestCLI_UpdateStatusTransitions(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Transitions", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)

	// in_progress -> open was impossible before --status existed: reopen
	// only accepted closed issues (ding-dc18dec7).
	if _, err := cli.Claim(created.ID, "alice", "", "", false, false); err != nil {
		t.Fatalf("claim failed: %v", err)
	}
	backToOpen, err := cli.Update(created.ID, "", "", "", "", "", nil, nil, nil, string(types.StatusOpen), "", "", "", false, false)
	if err != nil {
		t.Fatalf("in_progress -> open failed: %v", err)
	}
	if backToOpen.Status != types.StatusOpen {
		t.Errorf("status: got %s, want open", backToOpen.Status)
	}

	closed, err := cli.Update(created.ID, "", "", "", "", "", nil, nil, nil, string(types.StatusClosed), "", "", "", false, false)
	if err != nil {
		t.Fatalf("open -> closed failed: %v", err)
	}
	if closed.Status != types.StatusClosed {
		t.Errorf("status: got %s, want closed", closed.Status)
	}
	if closed.ClosedAt == nil {
		t.Error("closed_at should be stamped when entering closed")
	}

	// A status change and a comment land in one write.
	inProgress, err := cli.Update(created.ID, "", "", "", "", "", nil, nil, nil, string(types.StatusInProgress), "", "restarting", "bob", false, false)
	if err != nil {
		t.Fatalf("closed -> in_progress failed: %v", err)
	}
	if inProgress.Status != types.StatusInProgress {
		t.Errorf("status: got %s, want in_progress", inProgress.Status)
	}
	if inProgress.ClosedAt != nil || inProgress.ClosedReason != "" {
		t.Errorf("close metadata should be cleared when leaving closed")
	}
	if len(inProgress.Comments) != 1 || inProgress.Comments[0].Body != "restarting" {
		t.Errorf("comment should land with the status change, got %+v", inProgress.Comments)
	}
}

// TestCLI_UpdateWithReason verifies `update --status closed --reason ...`
// records the reason, and that a reason without the closed status is refused
// rather than stored in a field the reopen would clear (ding-dfee227c).
func TestCLI_UpdateWithReason(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Reasoned", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)

	if _, err := cli.Update(created.ID, "", "", "", "", "", nil, nil, nil, "", "because", "", "", false, false); err == nil {
		t.Fatal("a reason without --status closed should be refused")
	}
	if _, err := cli.Update(created.ID, "", "", "", "", "", nil, nil, nil, string(types.StatusInProgress), "because", "", "", false, false); err == nil {
		t.Fatal("a reason must not be accepted for a non-closed status")
	}

	closed, err := cli.Update(created.ID, "", "", "", "", "", nil, nil, nil, string(types.StatusClosed), "shipped in v2", "done", "alice", false, false)
	if err != nil {
		t.Fatalf("update --status closed --reason failed: %v", err)
	}
	if closed.Status != types.StatusClosed || closed.ClosedReason != "shipped in v2" {
		t.Errorf("got status=%s reason=%q", closed.Status, closed.ClosedReason)
	}
	if closed.ClosedAt == nil {
		t.Error("closed_at should be stamped")
	}

	// Leaving closed drops the reason, so it cannot come back attached to an
	// open ticket.
	reopened, err := cli.Update(created.ID, "", "", "", "", "", nil, nil, nil, string(types.StatusOpen), "", "", "", false, false)
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	if reopened.ClosedReason != "" || reopened.ClosedAt != nil {
		t.Errorf("reopen should clear the close metadata, got reason=%q", reopened.ClosedReason)
	}
}

// TestCLI_UpdateBlockedStatus verifies decision 39: blocked is a valid status
// on the normal update path and carries no close metadata.
func TestCLI_UpdateBlockedStatus(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Blockable", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)
	closeNow(t, cli, created.ID, "done")

	blocked, err := cli.Update(created.ID, "", "", "", "", "", nil, nil, nil, string(types.StatusBlocked), "", "", "", false, false)
	if err != nil {
		t.Fatalf("closed -> blocked failed: %v", err)
	}
	if blocked.Status != types.StatusBlocked {
		t.Errorf("status: got %s, want blocked", blocked.Status)
	}
	if blocked.ClosedAt != nil || blocked.ClosedReason != "" {
		t.Errorf("blocked must clear close metadata, got closed_at=%v reason=%q", blocked.ClosedAt, blocked.ClosedReason)
	}
}

func TestCLI_UpdateInvalidStatus(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Invalid status", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)

	_, err := cli.Update(created.ID, "", "", "", "", "", nil, nil, nil, "bogus", "", "", "", false, false)
	if err == nil {
		t.Fatal("expected invalid status to be rejected")
	}
	if !strings.Contains(err.Error(), "valid values: open, in_progress, blocked, closed") {
		t.Errorf("error should list valid values, got %v", err)
	}

	unchanged, err := cli.GetIssue(created.ID)
	if err != nil {
		t.Fatalf("failed to read issue: %v", err)
	}
	if unchanged.Status != types.StatusOpen {
		t.Errorf("rejected update must not touch the issue, status=%s", unchanged.Status)
	}
}

func TestCLI_Claim(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Claim Me", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)

	claimed, err := cli.Claim(created.ID, "charlie", "", "", false, false)
	if err != nil {
		t.Fatalf("claim failed: %v", err)
	}
	if claimed.Assignee != "charlie" {
		t.Errorf("assignee: got %q, want charlie", claimed.Assignee)
	}
	if claimed.Status != types.StatusInProgress {
		t.Errorf("status: got %s, want in_progress", claimed.Status)
	}
}

func TestCLI_Claim_WithComment(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Claim With Comment", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)

	claimed, err := cli.Claim(created.ID, "charlie", "Starting implementation", "alice", false, false)
	if err != nil {
		t.Fatalf("claim with comment failed: %v", err)
	}
	if claimed.Assignee != "charlie" || claimed.Status != types.StatusInProgress {
		t.Fatalf("claim state wrong: assignee=%q status=%s", claimed.Assignee, claimed.Status)
	}
	if len(claimed.Comments) != 1 {
		t.Fatalf("expected 1 comment, got %d", len(claimed.Comments))
	}
	if claimed.Comments[0].Body != "Starting implementation" || claimed.Comments[0].Author != "alice" {
		t.Errorf("comment wrong: %+v", claimed.Comments[0])
	}

	fresh, err := cli.GetIssue(created.ID)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if len(fresh.Comments) != 1 {
		t.Errorf("comment not persisted, got %d", len(fresh.Comments))
	}
}

func TestCLI_Claim_WithComment_ClosedIssue(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Claim Closed Comment", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)
	closeNow(t, cli, created.ID, "done")

	claimed, err := cli.Claim(created.ID, "charlie", "picking it back up", "alice", false, false)
	if err != nil {
		t.Fatalf("claiming a closed issue should succeed (decision 21): %v", err)
	}
	if claimed.Status != types.StatusInProgress || claimed.Assignee != "charlie" {
		t.Fatalf("claim state wrong: assignee=%q status=%s", claimed.Assignee, claimed.Status)
	}
	if claimed.ClosedAt != nil || claimed.ClosedReason != "" {
		t.Errorf("claim must clear close metadata: closed_at=%v closed_reason=%q", claimed.ClosedAt, claimed.ClosedReason)
	}

	fresh, err := cli.GetIssue(created.ID)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if len(fresh.Comments) != 1 || fresh.Comments[0].Body != "picking it back up" {
		t.Errorf("claim comment was not persisted: %+v", fresh.Comments)
	}
	if fresh.Status != types.StatusInProgress {
		t.Errorf("status = %s, want in_progress", fresh.Status)
	}
}

func TestCLI_Dependencies(t *testing.T) {
	cli := newTestCLI(t)
	parent, _ := cli.Create("Parent", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	child, _ := cli.Create("Child", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)

	if err := cli.DepAdd(child.ID, parent.ID, false, false); err != nil {
		t.Fatalf("add dep failed: %v", err)
	}

	got, _ := cli.GetIssue(child.ID)
	if len(got.DependsOn) != 1 || got.DependsOn[0] != parent.ID {
		t.Errorf("depends_on: got %v, want [%s]", got.DependsOn, parent.ID)
	}

	if err := cli.DepRemove(child.ID, parent.ID, false, false); err != nil {
		t.Fatalf("remove dep failed: %v", err)
	}

	got, _ = cli.GetIssue(child.ID)
	if len(got.DependsOn) != 0 {
		t.Errorf("depends_on after remove: got %v, want []", got.DependsOn)
	}
}

func TestCLI_CircularDependency(t *testing.T) {
	cli := newTestCLI(t)
	a, _ := cli.Create("A", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	b, _ := cli.Create("B", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	c, _ := cli.Create("C", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)

	cli.DepAdd(b.ID, a.ID, false, false)
	cli.DepAdd(c.ID, b.ID, false, false)

	if err := cli.DepAdd(a.ID, c.ID, false, false); err == nil {
		t.Error("expected circular dependency error")
	}
}

func TestCLI_Ready(t *testing.T) {
	cli := newTestCLI(t)
	a, _ := cli.Create("Blocked", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	b, _ := cli.Create("Blocker", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	c, _ := cli.Create("Free", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)

	cli.DepAdd(a.ID, b.ID, false, false)
	closeNow(t, cli, b.ID, "done")

	out := captureStdout(func() { _ = cli.Ready("table", "") })
	if !strings.Contains(out, a.ID) {
		t.Error("unblocked issue should be ready")
	}
	if !strings.Contains(out, c.ID) {
		t.Error("free issue should be ready")
	}
	if strings.Contains(out, b.ID) {
		t.Error("closed blocker should not be ready")
	}
}

// TestCLI_ReadyHidesOtherPeoplesWork verifies decision 20's second half: a
// ticket held by somebody else is not ready for this caller, and the assignee
// option asks the same question for a named person.
func TestCLI_ReadyHidesOtherPeoplesWork(t *testing.T) {
	cli := newTestCLI(t)
	// Assigned but not started: open, and held by somebody.
	mine, _ := cli.Create("Mine", "", string(types.TypeTask), "alice", "", 0, nil, nil, false, false)
	theirs, _ := cli.Create("Theirs", "", string(types.TypeTask), "bob", "", 0, nil, nil, false, false)
	free, _ := cli.Create("Free", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)

	out := captureStdout(func() { _ = cli.Ready("table", "alice") })
	if !strings.Contains(out, mine.ID) {
		t.Error("a ticket I hold should be ready for me")
	}
	if !strings.Contains(out, free.ID) {
		t.Error("an unclaimed ticket should be ready for anybody")
	}
	if strings.Contains(out, theirs.ID) {
		t.Error("a ticket bob holds is not ready for alice")
	}

	// Bob's own view is the mirror image: exactly what he can pick up.
	out = captureStdout(func() { _ = cli.Ready("table", "bob") })
	if !strings.Contains(out, theirs.ID) {
		t.Error("bob's ticket should be ready for bob")
	}
	if strings.Contains(out, mine.ID) {
		t.Error("alice's ticket is not ready for bob")
	}
}

// TestCLI_Stats verifies decisions 28 and 39: every lifecycle number,
// including blocked and in progress, and that the states always add up to the
// total.
func TestCLI_Stats(t *testing.T) {
	cli := newTestCLI(t)
	cli.Create("Open1", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	claimed, _ := cli.Create("Claimed1", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	_, _ = cli.Claim(claimed.ID, "alice", "", "", false, false)
	blocked, _ := cli.Create("Blocked1", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	mustUpdateStatus(t, cli, blocked.ID, types.StatusBlocked)
	closed, _ := cli.Create("Closed1", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	closeNow(t, cli, closed.ID, "done")

	out := captureStdout(func() { _ = cli.Stats("table") })
	for _, want := range []string{
		"Total Issues:  4",
		"Open:          1",
		"In Progress:   1",
		"Blocked:       1",
		"Closed:        1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stats table missing %q, got:\n%s", want, out)
		}
	}
}

// TestCLI_StatsJSON verifies the published JSON shape: the five counts under
// their documented keys, as one object.
func TestCLI_StatsJSON(t *testing.T) {
	cli := newTestCLI(t)
	cli.Create("Open1", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	claimed, _ := cli.Create("Claimed1", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	_, _ = cli.Claim(claimed.ID, "alice", "", "", false, false)
	blocked, _ := cli.Create("Blocked1", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	mustUpdateStatus(t, cli, blocked.ID, types.StatusBlocked)
	closed, _ := cli.Create("Closed1", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	closeNow(t, cli, closed.ID, "done")

	out := captureStdout(func() { _ = cli.Stats("json") })

	var doc struct {
		Total      int `json:"total"`
		Open       int `json:"open"`
		InProgress int `json:"in_progress"`
		Blocked    int `json:"blocked"`
		Closed     int `json:"closed"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("stats --format json is not valid JSON: %v\n%s", err, out)
	}
	if doc.Total != 4 || doc.Open != 1 || doc.InProgress != 1 || doc.Blocked != 1 || doc.Closed != 1 {
		t.Errorf("unexpected counts: %+v (raw: %s)", doc, out)
	}
	if doc.Open+doc.InProgress+doc.Blocked+doc.Closed != doc.Total {
		t.Errorf("state counts must add up to the total: %+v", doc)
	}
}

func TestCLI_DepTree(t *testing.T) {
	cli := newTestCLI(t)
	parent, _ := cli.Create("Parent", "", string(types.TypeEpic), "", "", 0, nil, nil, false, false)
	child, _ := cli.Create("Child", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	cli.DepAdd(child.ID, parent.ID, false, false)

	out := captureStdout(func() { _ = cli.DepTree(parent.ID, false) })
	if !strings.Contains(out, parent.ID) {
		t.Errorf("tree output missing parent %s", parent.ID)
	}
	if !strings.Contains(out, child.ID) {
		t.Errorf("tree output missing child %s", child.ID)
	}
}

// TestCLI_DepTreeDrawingB covers decision 27's drawing: children nested beneath
// their parent, blocked tickets nested beneath their blocker, an issue drawn
// once and later references pointing at it, and only closed tickets excluded.
func TestCLI_DepTreeDrawingB(t *testing.T) {
	cli := newTestCLI(t)

	epic, _ := cli.Create("Epic", "", string(types.TypeEpic), "", "", 0, nil, nil, false, false)
	first, _ := cli.Create("First child", "", string(types.TypeTask), "", epic.ID, 0, nil, nil, false, false)
	second, _ := cli.Create("Second child", "", string(types.TypeTask), "", epic.ID, 0, nil, nil, false, false)
	blocker, _ := cli.Create("Blocker", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	finished, _ := cli.Create("Finished", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)

	for _, child := range []string{first.ID, second.ID} {
		if err := cli.DepAdd(child, blocker.ID, false, false); err != nil {
			t.Fatalf("dep add %s -> %s failed: %v", child, blocker.ID, err)
		}
	}
	closeNow(t, cli, finished.ID, "done")

	out := captureStdout(func() { _ = cli.DepTree("", false) })
	for _, id := range []string{epic.ID, first.ID, second.ID, blocker.ID} {
		if !strings.Contains(out, id) {
			t.Errorf("tree should draw %s:\n%s", id, out)
		}
	}
	if strings.Contains(out, finished.ID) {
		t.Errorf("tree should leave closed tickets out:\n%s", out)
	}
	if !strings.Contains(out, "→ "+second.ID+" (see above)") {
		t.Errorf("a repeated reference should point at the first drawing:\n%s", out)
	}
	if drawn := strings.Count(out, second.ID+"  Second child"); drawn != 1 {
		t.Errorf("second child should be drawn once, got %d:\n%s", drawn, out)
	}

	withClosed := captureStdout(func() { _ = cli.DepTree("", true) })
	if !strings.Contains(withClosed, finished.ID) {
		t.Errorf("--closed should include closed tickets:\n%s", withClosed)
	}

	// A closed ticket can still be asked about explicitly.
	explicit := captureStdout(func() { _ = cli.DepTree(finished.ID, false) })
	if !strings.Contains(explicit, finished.ID) {
		t.Errorf("tree <closed-id> should draw the ticket asked about:\n%s", explicit)
	}
}

// TestCLI_DepTreeMissingIssue verifies decision 27's fatal case: asking for the
// tree of a ticket that does not exist fails instead of printing nothing.
func TestCLI_DepTreeMissingIssue(t *testing.T) {
	cli := newTestCLI(t)

	err := cli.DepTree("ding-00000000", false)
	if err == nil {
		t.Fatal("expected an error for a non-existent ticket")
	}
	if !strings.Contains(err.Error(), "ding-00000000") {
		t.Errorf("the error should name the ticket: %v", err)
	}
}

func TestCLI_ListAndShow(t *testing.T) {
	cli := newTestCLI(t)
	issue, _ := cli.Create("Issue One", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)
	cli.Create("Issue Two", "", string(types.TypeBug), "", "", 2, nil, nil, false, false)

	if err := cli.List("", "", "table", false); err != nil {
		t.Errorf("list failed: %v", err)
	}
	if err := cli.List("", "", "json", false); err != nil {
		t.Errorf("list json failed: %v", err)
	}

	if err := cli.Show(issue.ID, "table"); err != nil {
		t.Errorf("show failed: %v", err)
	}
	if err := cli.Show(issue.ID, "json"); err != nil {
		t.Errorf("show json failed: %v", err)
	}
}

// TestCLI_ShowRendersEveryField verifies decision 26: show prints the fields it
// used to omit (version, content hash) and identifies comments by ID.
func TestCLI_ShowRendersEveryField(t *testing.T) {
	cli := newTestCLI(t)
	parent, _ := cli.Create("Blocker", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)
	issue, err := cli.Create("Everything", "the body", string(types.TypeBug), "alice", "", 2, []string{parent.ID}, []string{"ui", "api"}, false, false)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	commented, err := cli.AddComment(issue.ID, "bob", "needs a test", false, false)
	if err != nil {
		t.Fatalf("AddComment failed: %v", err)
	}
	commentID := commented.Comments[0].ID

	out := captureStdout(func() { _ = cli.Show(issue.ID, "table") })
	for _, want := range []string{
		"ID:", "Title:", "Type:", "Priority:", "Status:", "Assignee:",
		"Parent:", "Depends On:", "Tags:", "Created:", "Updated:",
		"Version:", "Hash:",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("show should render %q, got:\n%s", want, out)
		}
	}
	if !regexp.MustCompile(`Version:\s+2`).MatchString(out) {
		t.Errorf("show should print the version, got:\n%s", out)
	}
	if !strings.Contains(out, commentID) {
		t.Errorf("show should identify the comment by ID %q, got:\n%s", commentID, out)
	}
}

// TestCLI_ShowWarnsOnMissingDependency verifies decision 26's dependency check:
// a dangling dependency shows up as a warning entry naming the missing ID, on
// stderr, and show still succeeds.
func TestCLI_ShowWarnsOnMissingDependency(t *testing.T) {
	cli := newTestCLI(t)
	blocker, err := cli.Create("Blocker", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)
	if err != nil {
		t.Fatalf("create blocker failed: %v", err)
	}
	dependent, err := cli.Create("Dependent", "", string(types.TypeTask), "", "", 1, []string{blocker.ID}, nil, false, false)
	if err != nil {
		t.Fatalf("create dependent failed: %v", err)
	}
	// A missing dependency is a store defect; declare the broken reference
	// deliberately to leave one behind (decision 22: --force does not do this).
	if _, err := cli.DeleteWithOptions(blocker.ID, false, true, store.ReferenceOptions{AllowDanglingRefs: true}); err != nil {
		t.Fatalf("delete blocker failed: %v", err)
	}

	var showErr error
	stderr := captureStderr(func() { showErr = cli.Show(dependent.ID, "table") })
	if showErr != nil {
		t.Fatalf("showing a ticket with a missing dependency must succeed: %v", showErr)
	}
	if !strings.Contains(stderr, "missing issue "+blocker.ID) {
		t.Errorf("warning should name the missing dependency, got: %s", stderr)
	}
	if !strings.Contains(stderr, "missing-dependency") {
		t.Errorf("warning should carry its code, got: %s", stderr)
	}
}

func TestCLI_AddComment(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Commentable", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)

	issue, err := cli.AddComment(created.ID, "alice", "Found the issue", false, false)
	if err != nil {
		t.Fatalf("AddComment failed: %v", err)
	}
	if len(issue.Comments) != 1 {
		t.Fatalf("expected 1 comment, got %d", len(issue.Comments))
	}
	if issue.Comments[0].Author != "alice" {
		t.Errorf("author: got %q, want %q", issue.Comments[0].Author, "alice")
	}
	if issue.Comments[0].Body != "Found the issue" {
		t.Errorf("body: got %q, want %q", issue.Comments[0].Body, "Found the issue")
	}
}

func TestCLI_AddComment_ClosedIssue(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Closed for comments", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)
	closeNow(t, cli, created.ID, "done")

	issue, err := cli.AddComment(created.ID, "alice", "Lessons learned after close", false, false)
	if err != nil {
		t.Fatalf("expected comment on closed issue to succeed: %v", err)
	}
	if issue.Status != types.StatusClosed {
		t.Errorf("status should remain closed, got %q", issue.Status)
	}
	if len(issue.Comments) != 1 {
		t.Fatalf("expected 1 comment, got %d", len(issue.Comments))
	}
	if issue.Comments[0].Body != "Lessons learned after close" {
		t.Errorf("body: got %q", issue.Comments[0].Body)
	}
}

func TestCLI_UpdateWithComment(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Update + Comment", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)

	issue, err := cli.Update(created.ID, "New Title", "", "", "", "", nil, nil, nil, "", "", "Started work", "alice", false, false)
	if err != nil {
		t.Fatalf("Update with comment failed: %v", err)
	}
	if issue.Title != "New Title" {
		t.Errorf("title: got %q, want %q", issue.Title, "New Title")
	}
	if len(issue.Comments) != 1 {
		t.Fatalf("expected 1 comment, got %d", len(issue.Comments))
	}
	if issue.Comments[0].Body != "Started work" {
		t.Errorf("comment body: got %q, want %q", issue.Comments[0].Body, "Started work")
	}
	if issue.Comments[0].Author != "alice" {
		t.Errorf("comment author: got %q, want %q", issue.Comments[0].Author, "alice")
	}
}

func TestCLI_AddComment_Only(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Comment Only", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)

	issue, err := cli.Update(created.ID, "", "", "", "", "", nil, nil, nil, "", "", "Just a comment", "bob", false, false)
	if err != nil {
		t.Fatalf("Update with only comment failed: %v", err)
	}
	if len(issue.Comments) != 1 {
		t.Fatalf("expected 1 comment, got %d", len(issue.Comments))
	}
	if issue.Comments[0].Body != "Just a comment" {
		t.Errorf("comment body: got %q, want %q", issue.Comments[0].Body, "Just a comment")
	}
	if issue.Comments[0].Author != "bob" {
		t.Errorf("comment author: got %q, want %q", issue.Comments[0].Author, "bob")
	}
}

func TestCLI_Delete(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Delete Me", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)

	if err := cli.Delete(created.ID, false, false); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	if _, err := cli.GetIssue(created.ID); err == nil {
		t.Error("expected error after delete")
	}
}

func TestCLI_Compact(t *testing.T) {
	cli := newTestCLI(t)
	openIssue, _ := cli.Create("Open", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	closedIssue, _ := cli.Create("Closed", "", string(types.TypeTask), "", "", 0, nil, nil, false, false)
	closeNow(t, cli, closedIssue.ID, "done")

	if err := cli.Compact(false); err != nil {
		t.Fatalf("compact failed: %v", err)
	}

	issues, _ := cli.store.ListIssues()
	foundOpen := false
	for _, issue := range issues {
		if issue.ID == openIssue.ID {
			foundOpen = true
		}
		if issue.ID == closedIssue.ID {
			t.Error("closed issue should have been removed by compact")
		}
	}
	if !foundOpen {
		t.Error("open issue should remain after compact")
	}
}

func TestCLI_Update_AllOrNothing(t *testing.T) {
	cli := newTestCLI(t)
	created, _ := cli.Create("Atomic", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)

	// A rejected field change + comment must apply nothing: the write is one
	// atomic update, not a field write followed by a comment.
	if _, err := cli.Update(created.ID, "New Title", "", "", "", "", ptrInt(99), nil, nil, "", "", "should not land", "bob", false, true); err == nil {
		t.Fatal("expected error for invalid priority")
	}
	issue, err := cli.GetIssue(created.ID)
	if err != nil {
		t.Fatalf("get failed: %v", err)
	}
	if len(issue.Comments) != 0 {
		t.Errorf("comment applied despite invalid priority: %d comments", len(issue.Comments))
	}
	if issue.Title != "Atomic" {
		t.Errorf("title changed despite invalid priority: %q", issue.Title)
	}
}

func ptrInt(i int) *int { return &i }

// TestCLI_StatusHealthy verifies a clean store reports so, without inventing
// problems (ding-ab9ffdb9).
func TestCLI_StatusHealthy(t *testing.T) {
	cli := newTestCLI(t)

	var err error
	out := captureStdout(func() { err = cli.Status("table", false) })
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if !strings.Contains(out, "Storage mode:") || !strings.Contains(out, string(types.ModeBranch)) {
		t.Errorf("status should report the storage mode: %s", out)
	}
	if !strings.Contains(out, "No problems found.") {
		t.Errorf("status should say the store is clean: %s", out)
	}
}

// TestCLI_StatusJSON verifies the published JSON shape: stable keys, an array
// of findings (never null) and a healthy flag.
func TestCLI_StatusJSON(t *testing.T) {
	cli := newTestCLI(t)

	var err error
	out := captureStdout(func() { err = cli.Status("json", false) })
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}

	var doc statusDocument
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("status --format json is not valid JSON: %v\n%s", err, out)
	}
	if !doc.Healthy {
		t.Errorf("clean store reported unhealthy: %+v", doc)
	}
	if doc.Mode != string(types.ModeBranch) {
		t.Errorf("mode = %q, want branch", doc.Mode)
	}
	if doc.Findings == nil {
		t.Error("findings must be an empty array, not null")
	}
	if !strings.Contains(out, `"findings": []`) {
		t.Errorf("findings should serialise as an empty array: %s", out)
	}
}

// TestNewStatusDocument verifies findings survive the trip to the JSON shape
// with their code, severity, message and repair.
func TestNewStatusDocument(t *testing.T) {
	report := store.HealthReport{
		Mode:          types.ModeBranch,
		StorageBranch: "issues",
		Findings: []store.Finding{{
			Code:     store.FindingTrackedIssueCache,
			Severity: store.SeverityWarning,
			Message:  "the issue working copy is tracked on this branch",
			Repair:   "git rm -r --cached -- .dingles/issues",
		}},
	}

	doc := newStatusDocument(report)
	if doc.Healthy {
		t.Error("a report with findings is not healthy")
	}
	if doc.StorageBranch != "issues" {
		t.Errorf("storage branch = %q, want issues", doc.StorageBranch)
	}
	if len(doc.Findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(doc.Findings))
	}
	got := doc.Findings[0]
	if got.Code != string(store.FindingTrackedIssueCache) ||
		got.Severity != string(store.SeverityWarning) ||
		got.Message != report.Findings[0].Message ||
		got.Repair != report.Findings[0].Repair {
		t.Errorf("finding did not survive the conversion: %+v", got)
	}
}

// TestCLI_StatusRejectsUnknownFormat verifies a bad --format is an error, not a
// silent table.
func TestCLI_StatusRejectsUnknownFormat(t *testing.T) {
	cli := newTestCLI(t)

	var err error
	captureStdout(func() { err = cli.Status("yaml", false) })
	if err == nil || !strings.Contains(err.Error(), "unknown format") {
		t.Errorf("expected an unknown-format error, got %v", err)
	}
}

// TestCLI_ClaimRefusesForeignHolder verifies the command default: a ticket held
// by another assignee cannot be claimed without --force (ding-ede2988b).
func TestCLI_ClaimRefusesForeignHolder(t *testing.T) {
	cli := newTestCLI(t)
	created, err := cli.Create("Guarded", "", string(types.TypeTask), "alice", "", 1, nil, nil, false, false)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}

	cli.SetOwnershipGuard(store.OwnershipGuard{Assignee: "bob"})
	_, err = cli.Claim(created.ID, "bob", "", "", false, false)
	if err == nil {
		t.Fatal("bob must not be able to claim alice's ticket")
	}
	for _, want := range []string{"held by alice", "--force"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal should mention %q: %v", want, err)
		}
	}

	claimed, err := cli.Claim(created.ID, "bob", "", "", false, true)
	if err != nil {
		t.Fatalf("--force should take the ticket over: %v", err)
	}
	if claimed.Assignee != "bob" {
		t.Errorf("assignee = %q, want bob", claimed.Assignee)
	}
}

// TestCLI_ClaimGuardCoversUpdateAndClose verifies starting a ticket and closing
// it are guarded the same way as claim, while an ordinary field edit is not.
func TestCLI_ClaimGuardCoversUpdateAndClose(t *testing.T) {
	newClaimed := func(t *testing.T) (*CLI, string) {
		t.Helper()
		cli := newTestCLI(t)
		created, err := cli.Create("Guarded", "", string(types.TypeTask), "alice", "", 1, nil, nil, false, false)
		if err != nil {
			t.Fatalf("create failed: %v", err)
		}
		cli.SetOwnershipGuard(store.OwnershipGuard{Assignee: "alice"})
		if _, err := cli.Claim(created.ID, "alice", "", "", false, false); err != nil {
			t.Fatalf("the holder must be able to claim: %v", err)
		}
		cli.SetOwnershipGuard(store.OwnershipGuard{Assignee: "bob"})
		return cli, created.ID
	}

	t.Run("StartingIsGuarded", func(t *testing.T) {
		cli, id := newClaimed(t)
		if _, err := cli.Update(id, "", "", "", "", "", nil, nil, nil, string(types.StatusInProgress), "", "", "", false, false); err == nil {
			t.Fatal("bob must not be able to start alice's ticket")
		}
		// An ordinary field edit is guarded too: decision 13 has no "field
		// edits are not a takeover" exemption (ding-f08d45b1).
		if _, err := cli.Update(id, "New title", "", "", "", "", nil, nil, nil, "", "", "", "", false, false); err == nil {
			t.Fatal("bob must not be able to edit alice's ticket")
		}
		if _, err := cli.Update(id, "New title", "", "", "", "", nil, nil, nil, "", "", "", "", false, true); err != nil {
			t.Fatalf("--force should allow the edit: %v", err)
		}
	})

	t.Run("ClosingIsGuarded", func(t *testing.T) {
		cli, id := newClaimed(t)
		if err := tryClose(cli, id, "done", false); err == nil {
			t.Fatal("bob must not be able to close alice's ticket")
		}
		if err := tryClose(cli, id, "done", true); err != nil {
			t.Fatalf("--force should close it: %v", err)
		}
	})
}

// TestCLI_GuardCoversCommentDepAndDelete verifies decision 13's "enforced almost
// everywhere": the operations that used to slip through unguarded — commenting,
// dependency edits and delete — now refuse a foreign holder (ding-f08d45b1).
func TestCLI_GuardCoversCommentDepAndDelete(t *testing.T) {
	// heldBy returns a CLI acting as bob, a ticket alice holds, and a second
	// ticket nothing points at yet.
	heldBy := func(t *testing.T) (*CLI, string, string) {
		t.Helper()
		cli := newTestCLI(t)
		held, err := cli.Create("Held", "", string(types.TypeTask), "alice", "", 1, nil, nil, false, false)
		if err != nil {
			t.Fatalf("create failed: %v", err)
		}
		other, err := cli.Create("Other", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)
		if err != nil {
			t.Fatalf("create failed: %v", err)
		}
		cli.SetOwnershipGuard(store.OwnershipGuard{Assignee: "bob"})
		return cli, held.ID, other.ID
	}

	refusal := func(t *testing.T, err error, what string) {
		t.Helper()
		if err == nil {
			t.Fatalf("bob must not be able to %s alice's ticket", what)
		}
		for _, want := range []string{"held by alice", "--force"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s refusal should mention %q: %v", what, want, err)
			}
		}
	}

	t.Run("Comment", func(t *testing.T) {
		cli, held, _ := heldBy(t)
		_, err := cli.AddComment(held, "bob", "a note", false, false)
		refusal(t, err, "comment on")
		// --if-unassigned and --expect-version do not relax the identity check.
		if _, err := cli.AddComment(held, "bob", "a note", false, true); err != nil {
			t.Fatalf("--force should allow the comment: %v", err)
		}
	})

	t.Run("UpdateComment", func(t *testing.T) {
		cli, held, _ := heldBy(t)
		// A comment-only update carries no field changes, so it takes the
		// AddComment path; it must be refused the same way.
		_, err := cli.Update(held, "", "", "", "", "", nil, nil, nil, "", "", "a note", "bob", false, false)
		refusal(t, err, "comment on")
	})

	t.Run("DepAdd", func(t *testing.T) {
		cli, held, other := heldBy(t)
		refusal(t, cli.DepAdd(held, other, false, false), "change dependencies of")
		if err := cli.DepAdd(held, other, false, true); err != nil {
			t.Fatalf("--force should allow the dependency: %v", err)
		}
	})

	t.Run("DepRemove", func(t *testing.T) {
		cli, held, other := heldBy(t)
		cli.SetOwnershipGuard(store.OwnershipGuard{})
		if err := cli.DepAdd(held, other, false, false); err != nil {
			t.Fatalf("the dependency fixture failed: %v", err)
		}
		cli.SetOwnershipGuard(store.OwnershipGuard{Assignee: "bob"})
		refusal(t, cli.DepRemove(held, other, false, false), "change dependencies of")
	})

	t.Run("Delete", func(t *testing.T) {
		cli, held, _ := heldBy(t)
		refusal(t, cli.Delete(held, false, false), "delete")
	})
}

// TestCLI_IfUnassigned verifies the flag refuses an already-assigned ticket even
// for its holder, which is what a "only grab free work" loop needs.
func TestCLI_IfUnassigned(t *testing.T) {
	cli := newTestCLI(t)
	created, err := cli.Create("Assigned", "", string(types.TypeTask), "alice", "", 1, nil, nil, false, false)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}

	cli.SetOwnershipGuard(store.OwnershipGuard{Assignee: "alice", IfUnassigned: true})
	_, err = cli.Claim(created.ID, "alice", "", "", false, false)
	if err == nil || !strings.Contains(err.Error(), "--if-unassigned") {
		t.Fatalf("expected an --if-unassigned refusal: %v", err)
	}

	if _, err := cli.Claim(created.ID, "alice", "", "", false, true); err != nil {
		t.Fatalf("--force should override --if-unassigned: %v", err)
	}
}

// TestCLI_ExpectVersion verifies the strict compare-and-swap on an update.
func TestCLI_ExpectVersion(t *testing.T) {
	cli := newTestCLI(t)
	created, err := cli.Create("Versioned", "", string(types.TypeTask), "", "", 2, nil, nil, false, false)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}

	cli.SetOwnershipGuard(store.OwnershipGuard{ExpectVersion: created.Version + 1})
	_, err = cli.Update(created.ID, "New title", "", "", "", "", nil, nil, nil, "", "", "", "", false, false)
	if err == nil || !strings.Contains(err.Error(), "version mismatch") {
		t.Fatalf("expected a version mismatch: %v", err)
	}

	cli.SetOwnershipGuard(store.OwnershipGuard{ExpectVersion: created.Version})
	if _, err := cli.Update(created.ID, "New title", "", "", "", "", nil, nil, nil, "", "", "", "", false, false); err != nil {
		t.Fatalf("the matching version should be accepted: %v", err)
	}
}

// TestCLI_RequestedCommitFailureIsAnError verifies the command no longer
// downgrades a requested commit to a warning: it exits with an error and says
// the change is stored locally only (ding-70efd32d).
func TestCLI_RequestedCommitFailureIsAnError(t *testing.T) {
	cli := newTestCLI(t) // branch store without git: committing cannot work

	_, err := cli.Create("Uncommittable", "", string(types.TypeTask), "", "", 2, nil, nil, true, false)
	if err == nil {
		t.Fatal("a requested commit that failed must be an error")
	}
	if !strings.Contains(err.Error(), "not committed") {
		t.Errorf("error should say the change was not committed: %v", err)
	}

	// The issue itself was still written: the failure is about its git home.
	var listErr error
	out := captureStdout(func() { listErr = cli.List("", "", "json", false) })
	if listErr != nil {
		t.Fatalf("list failed: %v", listErr)
	}
	if !strings.Contains(out, "Uncommittable") {
		t.Errorf("the issue should have been stored locally:\n%s", out)
	}
}

// TestCLI_NoCommitMeansNoGitWork verifies the default path stays quiet when
// nothing asked for a commit.
func TestCLI_NoCommitMeansNoGitWork(t *testing.T) {
	cli := newTestCLI(t)

	if _, err := cli.Create("Local only", "", string(types.TypeTask), "", "", 2, nil, nil, false, false); err != nil {
		t.Fatalf("a create without --commit must not touch git: %v", err)
	}
}
