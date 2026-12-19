package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"peterw.io/dingles/internal/store"
	"peterw.io/dingles/internal/types"
)

// ErrReasonWithoutClosedStatus is the single spelling of the close-reason
// requirement: the command layer checks it before doing any work so the flag is
// never silently dropped, and Update enforces it for callers that do not go
// through the command line.
var ErrReasonWithoutClosedStatus = errors.New("--reason requires --status closed: only a closing ticket has a close reason to record")

type CLI struct {
	store store.Store
	quiet bool
	guard store.OwnershipGuard

	// syncRequested is true when the command was asked to push its changes
	// (--sync). A ticket write then fetches the remote first even when
	// auto_fetch is off, so the commit lands on the current tip and the push
	// that follows can be a fast-forward.
	syncRequested bool
}

func New(s store.Store) *CLI {
	return &CLI{store: s}
}

func (c *CLI) SetQuiet(q bool) {
	c.quiet = q
}

// SetOwnershipGuard declares who is acting, and which ownership conditions the
// command asked for. Commands set it from their flags; leaving it at the zero
// value keeps the store permissive for library callers.
func (c *CLI) SetOwnershipGuard(guard store.OwnershipGuard) {
	c.guard = guard
}

// SetSyncRequested tells the CLI that the command will push its changes
// (--sync), so a ticket write fetches the remote before it writes.
func (c *CLI) SetSyncRequested(sync bool) {
	c.syncRequested = sync
}

// prepareWrite is the first step of every ticket-changing method. It lets the
// store refresh with the fetch allowed (auto_fetch, or --sync's fetchNow) so
// the ownership and version checks that follow read fresh tickets, and a
// failed fetch stays a warning instead of failing the local write.
func (c *CLI) prepareWrite() error {
	return c.store.PrepareWrite(c.syncRequested)
}

// checkGuard applies the ownership and version conditions before a mutation
// writes anything, so a refusal can never leave a half-applied change behind.
//
// Decision 13 makes it unconditional: every operation on a ticket is restricted
// to its holder, comments included, and "an ordinary field edit is not a
// takeover" is not an exemption either. The only operations that hand a ticket
// over are the ones that change ownership (assign, claim), and even they refuse
// a foreign holder unless --force says otherwise. A caller that declares no
// identity at all — a library user, or `create`, where the ticket does not
// exist yet — gets store.CheckOwnership's permissive default, which is decision
// 13's second exception: what cannot be attributed is not refused.
//
// force comes from the command's own --force flag, which is the single source
// of truth for taking a ticket over: the guard only carries who is acting and
// which conditions were asked for.
func (c *CLI) checkGuard(id string, force bool) error {
	guard := c.guard
	guard.Force = force
	issue, err := c.store.GetIssue(id)
	if err != nil {
		return err
	}
	return store.CheckOwnership(issue, guard)
}

func (c *CLI) GetIssue(id string) (*types.Issue, error) {
	return c.store.GetIssue(id)
}

// Health reports the storage-health findings of the backing store.
func (c *CLI) Health() (store.HealthReport, error) {
	return c.store.Health()
}

func (c *CLI) Create(title, description, issueType, assignee, parent string, priority int, dependsOn, tags []string, autoCommit, force bool) (*types.Issue, error) {
	if title == "" {
		return nil, fmt.Errorf("title is required")
	}

	it := types.IssueType(issueType)
	if it == "" {
		it = types.TypeTask
	}

	p := types.Priority(priority)
	if p < 0 || p > 4 {
		return nil, fmt.Errorf("priority must be between 0 and 4")
	}

	if err := c.prepareWrite(); err != nil {
		return nil, err
	}

	issue, err := c.store.CreateIssue(title, description, it, p, assignee, parent, dependsOn, tags, force)
	if err != nil {
		return nil, err
	}

	return issue, c.persist("dingles: create issue "+issue.ID, autoCommit)
}

func (c *CLI) List(status, issueType, format string, all bool) error {
	format, err := parseFormat(format)
	if err != nil {
		return err
	}

	issues, err := c.store.ListIssues()
	if err != nil {
		return err
	}

	var filtered []*types.Issue
	for _, issue := range issues {
		if status != "" && string(issue.Status) != status {
			continue
		}
		if status == "" && !all && issue.Status == types.StatusClosed {
			continue
		}
		if issueType != "" && string(issue.Type) != issueType {
			continue
		}
		filtered = append(filtered, issue)
	}

	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].Priority != filtered[j].Priority {
			return filtered[i].Priority < filtered[j].Priority
		}
		return filtered[i].CreatedAt.Before(filtered[j].CreatedAt)
	})

	if format == FormatJSON {
		return c.printJSON(filtered)
	}
	return c.printTable(filtered)
}

// showWarning is one warning entry printed by `show`. It deliberately reuses
// doctor's entry shape (severity, code, message) so storage problems read the
// same in both commands (decision 26).
type showWarning struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// Show prints everything the ticket holds (decision 26): every field, including
// the version, the content hash and comment IDs, plus a warning entry for each
// dependency that does not exist. Missing dependencies are a warning, not a
// failure: the ticket did print, so show still succeeds.
//
// Warnings always go to stderr, in both formats, mirrored from doctor's
// warnings-as-stderr rule: stdout must stay exactly what the format promises,
// so `show --format json` remains parseable no matter what the store holds.
func (c *CLI) Show(id, format string) error {
	format, err := parseFormat(format)
	if err != nil {
		return err
	}

	issue, err := c.store.GetIssue(id)
	if err != nil {
		return err
	}

	warnings, err := c.missingDependencyWarnings(issue)
	if err != nil {
		return err
	}

	if format == FormatJSON {
		// The JSON body already carries comment IDs and every field through
		// types.Issue's tags, so the array shape stays as published.
		if err := c.printJSON([]*types.Issue{issue}); err != nil {
			return err
		}
		printShowWarnings(warnings)
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "ID:\t%s\n", issue.ID)
	fmt.Fprintf(w, "Title:\t%s\n", issue.Title)
	fmt.Fprintf(w, "Type:\t%s\n", issue.Type)
	fmt.Fprintf(w, "Priority:\tP%d\n", issue.Priority)
	fmt.Fprintf(w, "Status:\t%s\n", issue.Status)
	fmt.Fprintf(w, "Assignee:\t%s\n", issue.Assignee)
	// Parent, dependencies and tags render even when empty: show is the
	// complete view of a ticket, so a missing relation reads as "none", not as
	// a fact the reader has to infer from an absent line.
	fmt.Fprintf(w, "Parent:\t%s\n", issue.Parent)
	fmt.Fprintf(w, "Depends On:\t%s\n", strings.Join(issue.DependsOn, ", "))
	fmt.Fprintf(w, "Tags:\t%s\n", strings.Join(issue.Tags, ", "))
	fmt.Fprintf(w, "Created:\t%s\n", formatTime(issue.CreatedAt))
	fmt.Fprintf(w, "Updated:\t%s\n", formatTime(issue.UpdatedAt))
	if issue.ClosedAt != nil {
		fmt.Fprintf(w, "Closed:\t%s\n", formatTime(*issue.ClosedAt))
		fmt.Fprintf(w, "Closed Reason:\t%s\n", issue.ClosedReason)
	}
	fmt.Fprintf(w, "Version:\t%d\n", issue.Version)
	fmt.Fprintf(w, "Hash:\t%s\n", issue.Hash)
	if issue.Description != "" {
		fmt.Fprintf(w, "\nDescription:\n%s\n", issue.Description)
	}
	if len(issue.Comments) > 0 {
		fmt.Fprintf(w, "\nComments:\n")
		for _, cmt := range issue.Comments {
			// Comments written before IDs existed have none; don't print a
			// double space where the ID would be.
			if cmt.ID != "" {
				fmt.Fprintf(w, "  [%s] %s %s: %s\n", formatTime(cmt.CreatedAt), cmt.ID, cmt.Author, cmt.Body)
				continue
			}
			fmt.Fprintf(w, "  [%s] %s: %s\n", formatTime(cmt.CreatedAt), cmt.Author, cmt.Body)
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}

	printShowWarnings(warnings)
	return nil
}

// missingDependencyWarnings reports one warning per dependency that does not
// exist in the store. A dependency is missing only when no issue holds that ID;
// a closed dependency is present and fine.
func (c *CLI) missingDependencyWarnings(issue *types.Issue) ([]showWarning, error) {
	if len(issue.DependsOn) == 0 {
		return nil, nil
	}

	issues, err := c.store.ListIssues()
	if err != nil {
		return nil, err
	}
	known := make(map[string]struct{}, len(issues))
	for _, other := range issues {
		known[other.ID] = struct{}{}
	}

	var warnings []showWarning
	for _, depID := range issue.DependsOn {
		if _, ok := known[depID]; ok {
			continue
		}
		warnings = append(warnings, showWarning{
			Severity: "warning",
			Code:     "missing-dependency",
			Message:  fmt.Sprintf("%s depends on missing issue %s", issue.ID, depID),
		})
	}
	return warnings, nil
}

// printShowWarnings renders show's warnings on stderr, in doctor's shape.
func printShowWarnings(warnings []showWarning) {
	for _, warning := range warnings {
		fmt.Fprintf(os.Stderr, "%s: %s\n", warning.Severity, warning.Message)
		fmt.Fprintf(os.Stderr, "  code: %s\n", warning.Code)
	}
}

// AddComment records a comment on a ticket the caller holds. Decision 13 is
// explicit that a comment is not an exemption: writing on somebody else's
// ticket needs --force like any other change.
func (c *CLI) AddComment(id, author, body string, autoCommit, force bool) (*types.Issue, error) {
	if err := c.prepareWrite(); err != nil {
		return nil, err
	}
	if err := c.checkGuard(id, force); err != nil {
		return nil, err
	}

	issue, err := c.store.AddComment(id, author, body, force)
	if err != nil {
		return nil, err
	}

	return issue, c.persist("dingles: comment issue "+issue.ID, autoCommit)
}

// Update applies an edit. clears names the fields the caller asked to empty:
// an empty description or parent means "unchanged" otherwise, so the command
// line tells us which it has (decision 15).
func (c *CLI) Update(id, title, description, assignee, parent, issueType string, priority *int, dependsOn, tags []string, status, reason, comment, author string, autoCommit, force bool, clears ...store.ClearField) (*types.Issue, error) {
	hasChanges := title != "" || description != "" || assignee != "" || parent != "" || issueType != "" || priority != nil || dependsOn != nil || tags != nil || status != "" || len(clears) > 0
	if !hasChanges && comment == "" {
		return nil, fmt.Errorf("no changes provided")
	}

	// Validate everything before any store call so a failing command can
	// never leave a partially applied update behind.
	if priority != nil && (*priority < 0 || *priority > 4) {
		return nil, fmt.Errorf("invalid priority: %d (valid range: 0-4)", *priority)
	}

	// A close reason belongs to the closed state: recording one while the
	// ticket stays open would be a note the model has nowhere to put, and the
	// next reopen would clear it anyway (decision 11).
	if reason != "" && status != string(types.StatusClosed) {
		return nil, ErrReasonWithoutClosedStatus
	}

	var p *types.Priority
	if priority != nil {
		pr := types.Priority(*priority)
		p = &pr
	}

	var st *types.Status
	if status != "" {
		s := types.Status(status)
		if !s.IsValid() {
			return nil, fmt.Errorf("invalid status: %q (valid values: %s)", status, strings.Join(validStatuses(), ", "))
		}
		st = &s
	}

	it := types.IssueType(issueType)

	// Every edit is restricted to the holder, comment-only updates included:
	// decision 13 has no "ordinary field edit" exemption.
	if err := c.prepareWrite(); err != nil {
		return nil, err
	}
	if err := c.checkGuard(id, force); err != nil {
		return nil, err
	}

	var issue *types.Issue
	var err error

	if hasChanges {
		// Fields and comment (if any) land in a single store write so the
		// update is all-or-nothing.
		issue, err = c.store.UpdateIssueWithComment(id, title, description, assignee, parent, it, p, dependsOn, tags, st, reason, comment, author, force, clears...)
		if err != nil {
			return nil, err
		}
	} else {
		issue, err = c.store.AddComment(id, author, comment, force)
		if err != nil {
			return nil, err
		}
	}

	// The commit message names the transition, not just the command: closing
	// through `update --status closed` (or the close alias, which is the same
	// write) should read like a close in the log.
	action := "update"
	switch {
	case comment != "":
		action = "comment"
	case status == string(types.StatusClosed):
		action = "close"
	case status == string(types.StatusOpen):
		action = "reopen"
	}
	return issue, c.persist("dingles: "+action+" issue "+issue.ID, autoCommit)
}

// Assign hands the issue to assignee, or unassigns it when assignee is empty.
//
// Decision 14 makes this the one ownership write: claim is assignment to the
// caller plus the in_progress transition, and unassign is assignment to
// nobody. The ownership guard still applies, so taking a ticket away from its
// holder needs --force.
func (c *CLI) Assign(id, assignee string, autoCommit, force bool) (*types.Issue, error) {
	if err := c.prepareWrite(); err != nil {
		return nil, err
	}
	if err := c.checkGuard(id, force); err != nil {
		return nil, err
	}

	issue, err := c.store.AssignIssue(id, assignee, force)
	if err != nil {
		return nil, err
	}

	action := "assign"
	if assignee == "" {
		action = "unassign"
	}
	return issue, c.persist("dingles: "+action+" issue "+issue.ID, autoCommit)
}

func (c *CLI) Claim(id, assignee, comment, author string, autoCommit, force bool) (*types.Issue, error) {
	if err := c.prepareWrite(); err != nil {
		return nil, err
	}
	if err := c.checkGuard(id, force); err != nil {
		return nil, err
	}

	issue, err := c.store.ClaimIssueWithComment(id, assignee, comment, author, force)
	if err != nil {
		return nil, err
	}

	return issue, c.persist("dingles: claim issue "+issue.ID, autoCommit)
}

// Ready lists the work the caller can start now.
//
// assignee is who is asking: a ticket held by somebody else is not ready for
// them (decision 20). An empty assignee keeps the store's "anybody" reading,
// which is what a library caller with no identity gets.
func (c *CLI) Ready(format, assignee string) error {
	format, err := parseFormat(format)
	if err != nil {
		return err
	}

	report, err := c.store.GetReadyIssues(store.ReadyFilter{Assignee: assignee})
	if err != nil {
		return err
	}

	// Broken references go to stderr in both formats, like show's warnings, so
	// `ready --format json` on stdout stays a plain array (decision 29). They are
	// diagnostics, not output: --quiet silences the listing, not the problem.
	printReadyWarnings(report.MissingDependencies)

	if len(report.Ready) == 0 {
		if !c.quiet {
			fmt.Println("No ready issues")
		}
		return nil
	}

	if format == FormatJSON {
		return c.printJSON(report.Ready)
	}
	return c.printTable(report.Ready)
}

// printReadyWarnings reports the tickets ready had to hide because a reference
// they carry does not resolve, naming both the command that shows them and the
// one that repairs them: a hidden ticket is undiagnosable otherwise.
func printReadyWarnings(hidden []store.MissingDependency) {
	if len(hidden) == 0 {
		return
	}

	fmt.Fprintf(os.Stderr, "warning: %d ticket(s) are not ready: they depend on tickets that do not exist\n", len(hidden))
	fmt.Fprintf(os.Stderr, "  code: missing-dependency\n")
	for _, entry := range hidden {
		fmt.Fprintf(os.Stderr, "  %s depends on %s\n", entry.IssueID, strings.Join(entry.Missing, ", "))
		fmt.Fprintf(os.Stderr, "  fix: dingles list shows %s; dingles dep remove %s <missing-id> drops the dangling dependency\n", entry.IssueID, entry.IssueID)
	}
}

// statusAction is the machine-readable form of one remedy.
type statusAction struct {
	Label      string `json:"label"`
	Command    string `json:"command,omitempty"`
	ConfigEdit string `json:"config_edit,omitempty"`
	Scope      string `json:"scope"`
}

// statusFinding is the machine-readable form of one storage-health finding.
// The field names are the contract `dingles status --format json` promises.
//
// Everything an agent needs to act is here: what was observed (message), what it
// means in user terms (meaning), what it costs (consequence), whether it is
// expected for this configuration (expected), what caused it (caused_by), and
// the exact remedies (actions). An agent should not have to parse prose out of a
// "fix" string to decide what to run.
type statusFinding struct {
	Code        string         `json:"code"`
	Severity    string         `json:"severity"`
	Message     string         `json:"message"`
	Repair      string         `json:"repair,omitempty"`
	Meaning     string         `json:"meaning,omitempty"`
	Consequence string         `json:"consequence,omitempty"`
	Expected    bool           `json:"expected"`
	CausedBy    string         `json:"caused_by,omitempty"`
	Actions     []statusAction `json:"actions,omitempty"`
	DocsRef     string         `json:"docs_ref,omitempty"`
}

// statusDocument is the machine-readable shape of `dingles status`.
type statusDocument struct {
	Healthy       bool            `json:"healthy"`
	Mode          string          `json:"mode"`
	StorageBranch string          `json:"storage_branch,omitempty"`
	Findings      []statusFinding `json:"findings"`
}

// newStatusDocument converts a health report into its published shape.
func newStatusDocument(report store.HealthReport) statusDocument {
	doc := statusDocument{
		Healthy:       report.Healthy(),
		Mode:          string(report.Mode),
		StorageBranch: report.StorageBranch,
		Findings:      make([]statusFinding, 0, len(report.Findings)),
	}
	for _, finding := range report.Findings {
		entry := statusFinding{
			Code:        string(finding.Code),
			Severity:    string(finding.Severity),
			Message:     finding.Message,
			Repair:      finding.Repair,
			Meaning:     finding.Meaning,
			Consequence: finding.Consequence,
			Expected:    finding.Expected,
			CausedBy:    finding.CausedBy,
			DocsRef:     finding.DocsRef,
		}
		for _, action := range finding.Actions {
			entry.Actions = append(entry.Actions, statusAction{
				Label:      action.Label,
				Command:    action.Command,
				ConfigEdit: action.ConfigEdit,
				Scope:      string(action.Scope),
			})
		}
		doc.Findings = append(doc.Findings, entry)
	}
	return doc
}

// Status reports the storage health of the repository: the storage mode and
// branch, and every problem found with its repair.
//
// It is read-only, and it reports rather than judges: a repository with
// findings still exits successfully, because the command did its job. Only a
// failure to produce the report is an error. Repairs are `dingles doctor`'s job.
//
// strict is the one opt-in exception (--strict): it turns findings into a
// non-zero exit for CI, after the full report has been printed. It is opt-in
// because exit codes are otherwise uniform across commands (decision 1).
func (c *CLI) Status(format string, strict bool) error {
	format, err := parseFormat(format)
	if err != nil {
		return err
	}

	report, err := c.store.Health()
	if err != nil {
		return err
	}

	if format != FormatJSON {
		if err := c.printStatus(report); err != nil {
			return err
		}
	} else {
		data, err := json.MarshalIndent(newStatusDocument(report), "", "  ")
		if err != nil {
			return fmt.Errorf("failed to marshal JSON: %w", err)
		}
		fmt.Println(string(data))
	}

	if !strict || report.Healthy() {
		return nil
	}
	return fmt.Errorf("storage is unhealthy: %d finding(s); run 'dingles doctor' for the repairs", len(report.Findings))
}

// printStatus renders the human-readable report.
func (c *CLI) printStatus(report store.HealthReport) error {
	if err := printStorageHeader(report); err != nil {
		return err
	}

	if report.Healthy() {
		fmt.Println("\nNo problems found.")
		return nil
	}

	fmt.Println()
	for _, finding := range report.Findings {
		printFindingBlock(finding, "")
	}
	return nil
}

// printFindingBlock renders one finding with the context needed to decide what
// to do: what happened, what it means, what it costs, whether this configuration
// expects it, what caused it, and the exact remedies.
func printFindingBlock(finding store.Finding, indent string) {
	// Labels are not column-aligned on purpose: "code: <code>" and
	// "fix: <command>" stay greppable, which is how these blocks are checked in
	// scripts and tests. The JSON form is the machine interface.
	fmt.Printf("%s%s: %s\n", indent, finding.Severity, finding.Message)
	fmt.Printf("%s  code: %s\n", indent, finding.Code)
	if finding.Meaning != "" && finding.Meaning != finding.Message {
		fmt.Printf("%s  meaning: %s\n", indent, finding.Meaning)
	}
	if finding.Consequence != "" {
		fmt.Printf("%s  cost: %s\n", indent, finding.Consequence)
	}
	if finding.Expected {
		fmt.Printf("%s  expected: yes, for this configuration\n", indent)
	}
	if finding.CausedBy != "" {
		fmt.Printf("%s  caused by: %s\n", indent, finding.CausedBy)
	}
	if finding.Repair != "" {
		fmt.Printf("%s  fix: %s\n", indent, finding.Repair)
	}
	for _, action := range finding.Actions {
		detail := action.Label
		switch {
		case action.Command != "":
			detail = action.Command + "  (" + action.Label + ")"
		case action.ConfigEdit != "":
			detail = action.ConfigEdit + "  (" + action.Label + ")"
		}
		fmt.Printf("%s  action: %s [%s]\n", indent, detail, action.Scope)
	}
	if finding.DocsRef != "" {
		fmt.Printf("%s  docs: %s\n", indent, finding.DocsRef)
	}
}

// Doctor is the repair entry point. Without --fix it prints the findings and
// the repair each one needs; with --fix it applies the routine repairs, and
// with --fix-branches it also moves the storage branch (keeping a backup ref).
//
// Finding a problem and successfully repairing it is a success; a repair that
// fails is the only reason this returns an error. Doctor never pushes.
func (c *CLI) Doctor(fix, fixBranches bool) error {
	report, err := c.store.Health()
	if err != nil {
		return err
	}

	if !fix && !fixBranches {
		return printDoctorPlan(report)
	}

	repairs, err := c.store.Repair(store.RepairOptions{Branches: fixBranches})
	if err != nil {
		return err
	}
	printRepairReport(repairs)

	after, err := c.store.Health()
	if err != nil {
		return err
	}
	printRepairLeftovers(after)

	return repairs.Failed()
}

// printStorageHeader prints the mode and branch lines shared by status and
// doctor, so the two commands never describe the store differently.
func printStorageHeader(report store.HealthReport) error {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "Storage mode:\t%s\n", report.Mode)
	if report.StorageBranch != "" {
		fmt.Fprintf(w, "Storage branch:\t%s\n", report.StorageBranch)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	printCacheNote(report)
	return nil
}

// printCacheNote says what the issue working copy is not: a backup.
//
// In branch mode the files are gitignored, so the routine cleanup everybody
// runs — `git clean -xdf` — deletes them, and afterwards no git command can
// even say what was there. This is the likeliest trigger of the 2026-11-11
// incident, and it stayed silent; the note appears wherever status or doctor
// describe the store, which is when someone is deciding what to do about it.
func printCacheNote(report store.HealthReport) {
	if report.Mode != types.ModeBranch {
		return
	}
	fmt.Printf("\nNote: .dingles/issues holds only a cache of the %q branch and is gitignored:\n", report.StorageBranch)
	fmt.Println("      `git clean -xdf` deletes it, and only the branch can restore it.")
}

// printDoctorPlan renders what doctor would do, without touching anything.
func printDoctorPlan(report store.HealthReport) error {
	if err := printStorageHeader(report); err != nil {
		return err
	}
	if report.Healthy() {
		fmt.Println("\nNothing to repair.")
		return nil
	}

	fmt.Println("\nRepair plan:")
	for _, finding := range report.Findings {
		printFindingBlock(finding, "")
	}
	fmt.Println("\nRun 'dingles doctor --fix' to apply the repairs. Add --fix-branches to let it move")
	fmt.Println("the storage branch too; the previous tip is kept as refs/dingles/backup/...")
	return nil
}

// printRepairReport renders what a repair pass did.
//
// "Nothing to repair" is deliberately absent: a pass with no automatic repairs
// can still leave findings that need a human decision, and this line used to
// appear directly above a non-empty Remaining list.
func printRepairReport(report store.RepairReport) {
	if report.Empty() {
		fmt.Println("No automatic repair available.")
		return
	}

	fmt.Println("Repairs:")
	for _, result := range report.Results {
		switch {
		case result.Err != nil:
			fmt.Printf("  %s: failed: %v\n", result.Code, result.Err)
		case result.Skipped:
			fmt.Printf("  %s: skipped: %s\n", result.Code, result.Action)
		default:
			fmt.Printf("  %s: %s\n", result.Code, result.Action)
		}
	}
}

// printRepairLeftovers renders the findings that survive a repair pass, so the
// operator can tell "fixed" from "partly fixed".
func printRepairLeftovers(report store.HealthReport) {
	if report.Healthy() {
		fmt.Println("\nNothing left to repair.")
		return
	}
	needs, expected := report.CountNeedsAttention()
	fmt.Printf("\nRemaining: %d item(s) need your decision", needs)
	if expected > 0 {
		fmt.Printf(", %d expected for this configuration", expected)
	}
	fmt.Println()
	for _, finding := range report.Findings {
		printFindingBlock(finding, "  ")
	}
}

// Stats reports the lifecycle counts — total, open, in progress, blocked and
// closed (decisions 28 and 39). The JSON form is the same object the store
// counts, so the published keys are total, open, in_progress, blocked and
// closed.
func (c *CLI) Stats(format string) error {
	format, err := parseFormat(format)
	if err != nil {
		return err
	}

	stats, err := c.store.GetStats()
	if err != nil {
		return err
	}

	if format == FormatJSON {
		data, err := json.MarshalIndent(stats, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to marshal JSON: %w", err)
		}
		fmt.Println(string(data))
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "Total Issues:\t%d\n", stats.Total)
	fmt.Fprintf(w, "Open:\t%d\n", stats.Open)
	fmt.Fprintf(w, "In Progress:\t%d\n", stats.InProgress)
	fmt.Fprintf(w, "Blocked:\t%d\n", stats.Blocked)
	fmt.Fprintf(w, "Closed:\t%d\n", stats.Closed)
	return w.Flush()
}

func (c *CLI) DepAdd(childID, parentID string, autoCommit, force bool) error {
	if err := c.prepareWrite(); err != nil {
		return err
	}
	if err := c.checkGuard(childID, force); err != nil {
		return err
	}

	if err := c.store.AddDependency(childID, parentID, force); err != nil {
		return err
	}

	return c.persist("dingles: dep-add issue "+childID, autoCommit)
}

func (c *CLI) DepRemove(childID, parentID string, autoCommit, force bool) error {
	if err := c.prepareWrite(); err != nil {
		return err
	}
	if err := c.checkGuard(childID, force); err != nil {
		return err
	}

	if err := c.store.RemoveDependency(childID, parentID, force); err != nil {
		return err
	}

	return c.persist("dingles: dep-remove issue "+childID, autoCommit)
}

// DepTree draws the ticket forest, drawing B of decision 27: containment (a
// ticket's Parent) and dependencies (what a ticket is blocked by) are both
// drawn as nesting, an issue is drawn once at its first position and every
// later reference becomes `→ ding-x (see above)`. Nothing is excluded except
// closed tickets, which `--closed` (or its old alias `--all`) brings back.
//
// Naming follows `dep add <child> <parent>`: the parent is the ticket others
// are blocked by, so open parents appear with their dependents nested beneath
// them. Children nest first, then dependents; both are ordered by creation so
// the drawing is stable.
func (c *CLI) DepTree(id string, includeClosed bool) error {
	issues, err := c.store.ListIssues()
	if err != nil {
		return err
	}

	issueMap := make(map[string]*types.Issue, len(issues))
	for _, issue := range issues {
		issueMap[issue.ID] = issue
	}

	if id != "" {
		if _, ok := issueMap[id]; !ok {
			return fmt.Errorf("%w: %s", store.ErrIssueNotFound, id)
		}
	}

	// included reports whether a ticket appears in the drawing. The ticket
	// named on the command line always appears, so `tree ding-x` on a closed
	// ticket still answers what was asked.
	included := func(issue *types.Issue) bool {
		return includeClosed || issue.Status != types.StatusClosed || issue.ID == id
	}

	children := make(map[string][]*types.Issue)
	dependents := make(map[string][]*types.Issue)
	nested := make(map[string]bool)
	for _, issue := range issues {
		if !included(issue) {
			continue
		}
		if parent, ok := issueMap[issue.Parent]; ok && issue.Parent != "" && included(parent) {
			children[issue.Parent] = append(children[issue.Parent], issue)
			nested[issue.ID] = true
		}
		for _, depID := range issue.DependsOn {
			if dep, ok := issueMap[depID]; ok && included(dep) {
				dependents[depID] = append(dependents[depID], issue)
				nested[issue.ID] = true
			}
		}
	}

	statusChar := func(s types.Status) string {
		switch s {
		case types.StatusClosed:
			return "x"
		case types.StatusInProgress:
			return "~"
		case types.StatusBlocked:
			return "!"
		default:
			return " "
		}
	}

	indent := "  "
	drawn := make(map[string]bool, len(issues))
	var printTree func(issue *types.Issue, depth int)
	printTree = func(issue *types.Issue, depth int) {
		if drawn[issue.ID] {
			fmt.Printf("%s→ %s (see above)\n", strings.Repeat(indent, depth), issue.ID)
			return
		}
		drawn[issue.ID] = true

		fmt.Printf("%s[%s] %s  %s (%s, P%d)\n",
			strings.Repeat(indent, depth),
			statusChar(issue.Status),
			issue.ID,
			issue.Title,
			issue.Status,
			issue.Priority,
		)

		kids := append([]*types.Issue(nil), children[issue.ID]...)
		sort.Slice(kids, func(i, j int) bool {
			return kids[i].CreatedAt.Before(kids[j].CreatedAt)
		})
		for _, child := range kids {
			printTree(child, depth+1)
		}

		blocked := append([]*types.Issue(nil), dependents[issue.ID]...)
		sort.Slice(blocked, func(i, j int) bool {
			return blocked[i].CreatedAt.Before(blocked[j].CreatedAt)
		})
		for _, dependent := range blocked {
			printTree(dependent, depth+1)
		}
	}

	if id != "" {
		printTree(issueMap[id], 0)
	} else {
		for _, issue := range issues {
			if !included(issue) || nested[issue.ID] {
				continue
			}
			printTree(issue, 0)
		}
	}

	total := 0
	open := 0
	inProgress := 0
	blocked := 0
	closed := 0
	for _, issue := range issues {
		total++
		switch issue.Status {
		case types.StatusOpen:
			open++
		case types.StatusInProgress:
			inProgress++
		case types.StatusBlocked:
			blocked++
		case types.StatusClosed:
			closed++
		}
	}
	fmt.Printf("Total: %d | Open: %d | In Progress: %d | Blocked: %d | Closed: %d\n", total, open, inProgress, blocked, closed)
	return nil
}

// DeleteWithOptions removes a ticket after the caller declares what happens to
// the tickets pointing at it (decision 22). force settles the ownership
// question only: it never overrides the reference check.
func (c *CLI) DeleteWithOptions(id string, autoCommit, force bool, opts store.ReferenceOptions) (store.RemovalOutcome, error) {
	if err := c.prepareWrite(); err != nil {
		return store.RemovalOutcome{}, err
	}
	if err := c.checkGuard(id, force); err != nil {
		return store.RemovalOutcome{}, err
	}

	outcome, err := c.store.RemoveIssues([]string{id}, opts)
	if err != nil {
		return outcome, err
	}

	return outcome, c.persist("dingles: delete issue "+id, autoCommit)
}

// Delete removes a ticket without declaring any intent about the references
// pointing at it, so a referenced ticket is refused.
func (c *CLI) Delete(id string, autoCommit, force bool) error {
	_, err := c.DeleteWithOptions(id, autoCommit, force, store.ReferenceOptions{})
	return err
}

// CompactWithOptions removes closed tickets with the reference discipline delete
// has (decision 23). A dry run changes nothing, so it persists nothing either
// and never fetches.
func (c *CLI) CompactWithOptions(autoCommit bool, opts store.RemovalOptions) (store.RemovalOutcome, error) {
	if !opts.DryRun {
		if err := c.prepareWrite(); err != nil {
			return store.RemovalOutcome{}, err
		}
	}
	outcome, err := c.store.CompactIssues(opts)
	if err != nil {
		return outcome, err
	}
	if opts.DryRun {
		return outcome, nil
	}

	return outcome, c.persist("dingles: compact issues", autoCommit)
}

// Compact compacts without declaring any intent about the references pointing
// at the closed tickets, so a referenced one is refused.
func (c *CLI) Compact(autoCommit bool) error {
	_, err := c.CompactWithOptions(autoCommit, store.RemovalOptions{})
	return err
}

// persist stores issue changes in git when the command asked for it with
// --commit, or when the repository config enables auto_commit/auto_push.
//
// The issue change itself is already stored, so a git failure is reported as a
// warning: it must not turn a successful command into a failure.
func (c *CLI) persist(message string, explicitCommit bool) error {
	cfg, err := c.store.Config()
	if err != nil {
		return fmt.Errorf("issue change saved, but its git settings could not be read: %w", err)
	}

	commit := explicitCommit || cfg.AutoCommit
	if !commit && !cfg.AutoPush {
		return nil
	}

	if commit {
		if err := c.store.Commit(message); err != nil {
			return fmt.Errorf("issue change saved locally but not committed: %w", err)
		}
	}
	if cfg.AutoPush {
		// The commit it would have sent already landed locally, so a failed
		// push stays a warning — and says so: the ticket is not lost, only
		// unshared.
		if err := c.store.Push(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: %v\n", err)
			fmt.Fprintf(os.Stderr, "warning: it is stored on this machine; run any mutating command with --sync (or push the branch) to share it\n")
		}
	}
	return nil
}

// SyncIssues commits pending issue changes and pushes them to the remote. It
// backs the --sync flag, independently of the configured auto_push.
func (c *CLI) SyncIssues(message string) error {
	// Bring the branch up to date before committing: a commit made on an old
	// tip cannot be pushed as a fast-forward once the remote has moved.
	if err := c.store.PrepareSync(); err != nil {
		return err
	}
	if err := c.store.Commit(message); err != nil {
		return err
	}
	return c.store.Push()
}

// Fetch brings the issue store up to date with its remote on demand, whatever
// auto_fetch says. It is the explicit form of the fetch a ticket write does
// automatically when auto_fetch is enabled.
func (c *CLI) Fetch() (store.FetchOutcome, error) {
	return c.store.Fetch()
}

// HasPendingChanges reports issue changes that are not committed to git yet.
func (c *CLI) HasPendingChanges() (bool, error) {
	return c.store.HasPendingChanges()
}

// SyncNotes returns the non-fatal messages automatic fetch/push work produced,
// so the caller can print them once after the command's own output.
func (c *CLI) SyncNotes() []string {
	return c.store.SyncNotes()
}

// TakePendingFindings drains findings about the events of the latest writes, so
// the caller can print them as usual warnings after the command's own output.
func (c *CLI) TakePendingFindings() []store.Finding {
	return c.store.TakePendingFindings()
}

// StorageMode reports the configured storage mode so callers can phrase
// sync advice correctly.
func (c *CLI) StorageMode() (types.Mode, error) {
	cfg, err := c.store.Config()
	if err != nil {
		return "", err
	}
	return cfg.StorageMode, nil
}

func (c *CLI) printJSON(issues []*types.Issue) error {
	data, err := json.MarshalIndent(issues, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}
	fmt.Println(string(data))
	return nil
}

func (c *CLI) printTable(issues []*types.Issue) error {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "ID\tTITLE\tTYPE\tPRIORITY\tSTATUS\n")
	for _, issue := range issues {
		fmt.Fprintf(w, "%s\t%s\t%s\tP%d\t%s\n",
			issue.ID,
			truncate(issue.Title, 40),
			issue.Type,
			issue.Priority,
			issue.Status,
		)
	}
	return w.Flush()
}

// validStatuses lists the accepted issue statuses in lifecycle order, so
// error messages and help text cannot drift from types.Status.IsValid.
func validStatuses() []string {
	return []string{
		string(types.StatusOpen),
		string(types.StatusInProgress),
		string(types.StatusBlocked),
		string(types.StatusClosed),
	}
}

// formatTime renders a timestamp in UTC so output does not depend on the
// timezone of the machine that wrote the issue.
func formatTime(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05 UTC")
}

// truncate shortens s to at most max characters. It counts runes, not bytes:
// slicing a UTF-8 string at a byte offset splits multi-byte characters and
// produces mojibake.
func truncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max <= 3 {
		return string(runes[:max])
	}
	return string(runes[:max-3]) + "..."
}

func (c *CLI) Init(path string) error {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.MkdirAll(path, 0755); err != nil {
			return fmt.Errorf("failed to create directory: %w", err)
		}
	}
	return nil
}

func (c *CLI) EventsPath() string {
	return c.store.EventsPath()
}

func (c *CLI) BasePath() string {
	return c.store.BasePath()
}

// Merge consolidates issues into the configured store from the other storage
// layout — the working tree when ref is empty, one branch's .dingles tree
// otherwise — and commits what it added.
func (c *CLI) Merge(ref string, dryRun, autoCommit bool) (store.MergeOutcome, error) {
	if !dryRun {
		if err := c.prepareWrite(); err != nil {
			return store.MergeOutcome{}, err
		}
	}
	outcome, err := c.store.MergeIssues(ref, dryRun)
	if err != nil {
		return outcome, err
	}
	if !dryRun {
		if err := c.persist("dingles: merge issues from "+outcome.Where, autoCommit); err != nil {
			return outcome, err
		}
	}
	return outcome, nil
}
