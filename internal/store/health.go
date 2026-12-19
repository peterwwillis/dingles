package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"peterw.io/dingles/internal/types"
)

// Severity says how much a finding matters.
type Severity string

const (
	// SeverityWarning marks drift that can pollute the repository: the working
	// copy of the issues is being committed to the branch the user works on.
	// The per-command warning prints these.
	SeverityWarning Severity = "warning"

	// SeverityInfo marks a condition worth reporting that damages nothing on
	// its own (an uncommitted change, a remote that is behind, a storage
	// branch an older version created). status and doctor show these; the
	// per-command warning stays quiet about them.
	SeverityInfo Severity = "info"
)

// FindingCode names one storage-health condition. Codes are stable so the
// renderers and the repairs can key on them.
type FindingCode string

const (
	// FindingTrackedIssueCache: the issue working copy is tracked on the
	// branch the user works on, so a commit can store issue JSON in code
	// history.
	FindingTrackedIssueCache FindingCode = "tracked-issue-cache"
	// FindingMissingIgnoreEntries: no ignore rule covers the issue working
	// copy or the sync state, so `git add -A` stages them.
	FindingMissingIgnoreEntries FindingCode = "missing-ignore-entries"
	// FindingLegacyConfig: config.json predates the current schema.
	FindingLegacyConfig FindingCode = "legacy-config"
	// FindingSchemaAhead: config.json was written by a newer dingles, so it may
	// carry options this build ignores. It is never rewritten.
	FindingSchemaAhead FindingCode = "schema-ahead"
	// FindingMissingStorageBranch: branch mode is configured but the storage
	// branch does not exist, so issues are only in the working copy.
	FindingMissingStorageBranch FindingCode = "missing-storage-branch"
	// FindingStorageBranchHasCode: the storage branch tip carries files that
	// are not issue files, which only a pre-2.1 version produced.
	FindingStorageBranchHasCode FindingCode = "storage-branch-has-code"
	// FindingStrayEventLog: branch mode does not use the issue event log, but
	// one is present (left over from current mode).
	FindingStrayEventLog FindingCode = "stray-event-log"
	// FindingOtherModeTickets: tickets exist in the storage layout the
	// configured mode does not use, so this store cannot show them until
	// `doctor --fix` moves them across (decision 32).
	FindingOtherModeTickets FindingCode = "other-mode-tickets"
	// FindingPendingChanges: the working copy differs from the storage branch.
	FindingPendingChanges FindingCode = "pending-issue-changes"
	// FindingIncompleteWorkingCopy: the storage branch holds issues the working
	// copy does not. This is the dangerous direction of FindingPendingChanges:
	// a commit made from such a working copy deletes those issues from the
	// branch unless they are restored first, and nothing about a missing file
	// distinguishes a cleanup from a deliberate delete.
	FindingIncompleteWorkingCopy FindingCode = "incomplete-issue-working-copy"
	// FindingRemoteDivergence: the storage branch and its remote disagree.
	FindingRemoteDivergence FindingCode = "remote-divergence"
	// FindingLegacyAutoSync: the config carries the pre-2.1 `auto_sync` key,
	// which this build maps onto commits only. The key's name promises a push
	// that never happens, so the difference is reported rather than assumed.
	FindingLegacyAutoSync FindingCode = "legacy-auto-sync"
)

// Finding is one storage-health problem, with what it means, what it costs,
// whether it is expected for this configuration, and how to repair it. Every
// renderer (the per-command warning, status, doctor) shows these, so they cannot
// disagree about what is wrong.
//
// Code, Severity, Message and Repair are produced where the condition is
// detected. Meaning, Consequence, Expected, Actions, CausedBy and DocsRef are
// filled in from findingMetaTable (see findingmeta.go): one place explains what
// each code means, and a code without an explanation fails a test.
type Finding struct {
	Code     FindingCode
	Severity Severity
	Message  string
	Repair   string

	// Meaning says what the tool observed, in user terms rather than
	// branch-speak ("14 ticket changes exist only on this machine").
	Meaning string
	// Consequence says what is lost or impossible while the finding is true.
	Consequence string
	// Expected reports that this is a normal consequence of the current
	// configuration, not a fault. It is deliberately separate from Severity: a
	// documented default is not an error.
	Expected bool
	// ExpectedSet records that Expected was decided, so a legitimate "false"
	// is not overwritten by the table's default.
	ExpectedSet bool
	// Actions are the concrete remedies, one-off and permanent.
	Actions []Action
	// CausedBy names the configuration key/value responsible, when there is
	// one.
	CausedBy string
	// DocsRef names the document that explains the condition.
	DocsRef string
}

// HealthReport is the result of checking a store's invariants.
type HealthReport struct {
	Mode          types.Mode
	StorageBranch string
	Findings      []Finding
}

// Warnings returns the findings that can damage the repository, which is what
// the per-command warning prints.
func (r HealthReport) Warnings() []Finding {
	var warnings []Finding
	for _, f := range r.Findings {
		if f.Severity == SeverityWarning {
			warnings = append(warnings, f)
		}
	}
	return warnings
}

// Healthy reports whether the check found nothing at all.
func (r HealthReport) Healthy() bool {
	return len(r.Findings) == 0
}

// Health checks the store's invariants and reports every problem it finds.
//
// It is read-only for the issue storage: it never refreshes the working copy,
// commits, or rewrites issues (a cache miss can rebuild the derived parsed
// index outside the working copy). A caller must treat an error as "the check
// could not run", never as "the store is unhealthy".
func (s *BranchStore) Health() (HealthReport, error) {
	cfg, err := s.Config()
	if err != nil {
		return HealthReport{}, err
	}

	report := HealthReport{Mode: types.ModeBranch, StorageBranch: cfg.IssuesBranch}
	report.Findings = append(report.Findings, configFindings(cfg, s.configPath)...)
	if s.git == nil || !s.git.IsRepo() {
		report.decorate(cfg)
		return report, nil
	}

	if err := s.appendWorkingCopyFindings(&report, cfg); err != nil {
		return report, err
	}
	if err := s.appendStorageBranchFindings(&report, cfg); err != nil {
		return report, err
	}
	report.Findings = append(report.Findings, s.remoteFindings(cfg)...)
	report.Findings = append(report.Findings, identityFindings(s.git)...)

	issues, err := s.listIssuesNoRefresh()
	if err != nil {
		return report, err
	}
	report.Findings = append(report.Findings, dataFindings(s.Problems())...)
	report.Findings = append(report.Findings, issueFindings(issues)...)
	report.Findings = append(report.Findings, s.otherModeFindings(issues)...)
	report.decorate(cfg)
	return report, nil
}

// appendWorkingCopyFindings reports problems with the local working copy of the
// issues: it is a cache, but nothing stops git from committing it.
func (s *BranchStore) appendWorkingCopyFindings(report *HealthReport, cfg *types.Config) error {
	cachePaths := s.cachePaths()
	if len(cachePaths) == 0 {
		return nil
	}

	tracked, err := s.git.TrackedPaths(cachePaths...)
	if err != nil {
		return err
	}
	if len(tracked) > 0 {
		report.Findings = append(report.Findings, Finding{
			Code:     FindingTrackedIssueCache,
			Severity: SeverityWarning,
			Message: fmt.Sprintf(
				"the issue working copy is tracked on this branch (%s); it is a cache of the %q branch and belongs there, not in code history",
				pluralCount(len(tracked), "file"), cfg.IssuesBranch),
			// Name the tracked roots rather than every file: the repair is
			// one command, and git rm fails on paths that are not tracked.
			Repair: "dingles doctor --fix",
		})
	}

	missing, err := s.git.NotIgnoredPaths(cachePaths...)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		report.Findings = append(report.Findings, Finding{
			Code:     FindingMissingIgnoreEntries,
			Severity: SeverityWarning,
			Message: fmt.Sprintf(
				"nothing in .gitignore covers %s, so `git add -A` will stage the issue working copy",
				strings.Join(missing, " and ")),
			Repair: "dingles doctor --fix",
		})
	}

	if _, err := os.Stat(s.eventsPath()); err == nil {
		report.Findings = append(report.Findings, Finding{
			Code:     FindingStrayEventLog,
			Severity: SeverityWarning,
			Message:  "branch storage does not use .dingles/events.jsonl, but one exists here (left over from current mode)",
			Repair:   "dingles doctor --fix",
		})
	}

	// The dangerous direction comes first: a working copy missing branch files
	// is a data-loss risk, while an uncommitted change is ordinary workflow.
	// The order is also the repair order, and restoring the missing files
	// before committing the working copy is what keeps `doctor --fix` from
	// turning a lost file into a deletion.
	missingIssues, err := s.missingFromWorkingCopy()
	if err != nil {
		return err
	}
	if len(missingIssues) > 0 {
		report.Findings = append(report.Findings, Finding{
			Code:     FindingIncompleteWorkingCopy,
			Severity: SeverityWarning,
			Message: fmt.Sprintf(
				"%s on the %q branch %s missing from the issue working copy (for example %s); they are restored before the next commit, and committing without that repair would delete them from the branch",
				pluralCount(len(missingIssues), "issue"), cfg.IssuesBranch, verbIs(missingIssues), missingExample(missingIssues)),
			Repair: "dingles doctor --fix restores them from the storage branch, and the next commit restores them automatically",
		})
	}

	pending, err := s.HasPendingChanges()
	if err != nil {
		return err
	}
	if pending {
		report.Findings = append(report.Findings, Finding{
			Code:     FindingPendingChanges,
			Severity: SeverityInfo,
			Message:  fmt.Sprintf("issue changes are not on the %q branch yet", cfg.IssuesBranch),
			Repair:   fmt.Sprintf("dingles sync commits and pushes them; `dingles doctor --fix` commits them locally (or set auto_commit in %s)", configName(s.configPath)),
		})
	}
	return nil
}

// verbIs keeps the finding's grammar honest for the one-issue case.
func verbIs(missing []string) string {
	if len(missing) == 1 {
		return "is"
	}
	return "are"
}

// missingExample names one or two of the missing files, so the report is
// actionable without printing a hundred paths.
func missingExample(missing []string) string {
	shown := missing
	if len(shown) > 2 {
		shown = shown[:2]
	}
	ids := make([]string, 0, len(shown))
	for _, relPath := range shown {
		base := filepath.Base(relPath)
		ids = append(ids, strings.TrimSuffix(base, ".json"))
	}
	if len(missing) > len(shown) {
		return strings.Join(ids, ", ") + fmt.Sprintf(" and %d more", len(missing)-len(shown))
	}
	return strings.Join(ids, ", ")
}

// appendStorageBranchFindings reports problems with the storage branch itself.
func (s *BranchStore) appendStorageBranchFindings(report *HealthReport, cfg *types.Config) error {
	ref := "refs/heads/" + cfg.IssuesBranch
	if _, err := s.git.ResolveCommit(ref); err != nil {
		report.Findings = append(report.Findings, Finding{
			Code:     FindingMissingStorageBranch,
			Severity: SeverityWarning,
			Message: fmt.Sprintf(
				"storage branch %q does not exist, so issues live only in the working copy",
				cfg.IssuesBranch),
			Repair: "dingles doctor --fix --fix-branches",
		})
		return nil
	}

	paths, err := s.git.TreePaths(ref)
	if err != nil {
		return err
	}
	issuesDir := s.storageDir()
	var foreign []string
	for _, path := range paths {
		if issuesDir != "" && (path == issuesDir || strings.HasPrefix(path, issuesDir+"/")) {
			continue
		}
		foreign = append(foreign, path)
	}
	if len(foreign) > 0 {
		report.Findings = append(report.Findings, Finding{
			Code:     FindingStorageBranchHasCode,
			Severity: SeverityInfo,
			Message: fmt.Sprintf(
				"storage branch %q still carries %s that are not issue files; the next commit to it keeps only the issue files",
				cfg.IssuesBranch, pluralCount(len(foreign), "file")),
			Repair: "dingles doctor --fix-branches",
		})
	}
	return nil
}

// remoteFindings reports storage-branch divergence from its remote. A remote
// that was never configured or fetched is not a finding.
func (s *BranchStore) remoteFindings(cfg *types.Config) []Finding {
	ahead, behind, err := s.git.RemoteDivergence(cfg.IssuesBranch)
	if err != nil || (ahead == 0 && behind == 0) {
		return nil
	}
	// The message is precise branch-speak; the meaning is the sentence that was
	// missing when this condition was mistaken for an error: how many ticket
	// changes exist in only one of the two places.
	meaning := "your issue branch and its remote disagree"
	switch {
	case ahead > 0 && behind > 0:
		meaning = fmt.Sprintf("%s exist only on this machine, and %s only on the remote",
			pluralCount(ahead, "ticket change"), pluralCount(behind, "ticket change"))
	case ahead > 0:
		meaning = fmt.Sprintf("%s exist only on this machine; the remote does not have them",
			pluralCount(ahead, "ticket change"))
	case behind > 0:
		meaning = fmt.Sprintf("%s exist only on the remote; this machine does not have them",
			pluralCount(behind, "ticket change"))
	}
	return []Finding{{
		Code:     FindingRemoteDivergence,
		Severity: SeverityInfo,
		Message: fmt.Sprintf("storage branch %q is %d ahead and %d behind its remote",
			cfg.IssuesBranch, ahead, behind),
		Meaning: meaning,
		Repair:  "push or fetch the storage branch to share issue changes",
	}}
}

// Health reports the invariants that apply to current storage mode. Issues live
// on the working branch by design there, so only the config schema is checked.
func (s *JSONLStore) Health() (HealthReport, error) {
	cfg, err := s.Config()
	if err != nil {
		return HealthReport{}, err
	}

	report := HealthReport{Mode: types.ModeCurrent}
	report.Findings = append(report.Findings, configFindings(cfg, s.configPath)...)
	if s.git != nil {
		report.Findings = append(report.Findings, identityFindings(s.git)...)
	}
	_ = cfg

	issues, err := s.ListIssues()
	if err != nil {
		return report, err
	}
	report.Findings = append(report.Findings, dataFindings(s.Problems())...)
	report.Findings = append(report.Findings, issueFindings(issues)...)
	report.Findings = append(report.Findings, s.otherModeFindings(issues)...)
	report.decorate(cfg)
	return report, nil
}

// configFindings reports a config file that was not written by this build: one
// that predates it (older or absent schema_version) or one a newer build wrote.
//
// Both are warnings. The older case means the file is in a format this build
// understands but no longer writes; the newer case means the opposite — this
// build may not understand the file at all, so it is the more serious of the
// two, and it must never be "repaired" by rewriting the file.
func configFindings(cfg *types.Config, configPath string) []Finding {
	var findings []Finding
	switch cfg.SchemaPosition() {
	case types.SchemaOlder:
		findings = append(findings, legacyConfigFinding(cfg, configPath))
	case types.SchemaNewer:
		findings = append(findings, schemaAheadFinding(cfg, configPath))
	}
	if cfg.AutoSyncDowngraded() {
		findings = append(findings, legacyAutoSyncFinding(configPath))
	}
	return findings
}

// legacyAutoSyncFinding reports a config whose pre-2.1 `auto_sync: true` no
// longer means what it says: this build commits issue changes but never pushes
// them, so ticket changes stay on one machine.
func legacyAutoSyncFinding(configPath string) Finding {
	return Finding{
		Code:     FindingLegacyAutoSync,
		Severity: SeverityWarning,
		Message: fmt.Sprintf("%s sets the pre-2.1 `auto_sync: true`, which this build maps onto `auto_commit` only: "+
			"issue changes are committed on this machine but never pushed", configName(configPath)),
		Repair: "add \"auto_push\": true next to auto_commit in .dingles/config.json to restore the push half of the old auto_sync behaviour",
	}
}

// configName renders the config path relative to the repository root.
func configName(configPath string) string {
	name := "config.json"
	if rel, err := filepath.Rel(filepath.Dir(filepath.Dir(configPath)), configPath); err == nil {
		name = filepath.ToSlash(rel)
	}
	return name
}

// legacyConfigFinding reports a config file written by an older version of
// dingles.
func legacyConfigFinding(cfg *types.Config, configPath string) Finding {
	version := "an older format"
	if cfg.SchemaVersion > 0 {
		version = fmt.Sprintf("schema version %d", cfg.SchemaVersion)
	}
	return Finding{
		Code:     FindingLegacyConfig,
		Severity: SeverityWarning,
		Message: fmt.Sprintf("%s is on %s; dingles now writes schema version %d",
			configName(configPath), version, types.CurrentSchemaVersion),
		Repair: "dingles config --schema prints the format this build writes; " +
			"dingles doctor --upgrade --fix migrates additively (every existing value and unknown key is preserved)",
	}
}

// schemaAheadFinding reports a config file written by a newer version of
// dingles. Rewriting it would drop the options that version added and lower the
// declared schema_version, so the repair is to upgrade dingles.
func schemaAheadFinding(cfg *types.Config, configPath string) Finding {
	return Finding{
		Code:     FindingSchemaAhead,
		Severity: SeverityWarning,
		Message: fmt.Sprintf("%s is on schema version %d, which is newer than this build (schema version %d); "+
			"this build ignores options it does not know and will not change the file",
			configName(configPath), cfg.SchemaVersion, types.CurrentSchemaVersion),
		Repair: "upgrade dingles; dingles never rewrites a newer config",
	}
}

// cachePaths returns the repo-relative paths that hold the issue working copy:
// the issues directory and the sync state. They are a cache of the storage
// branch, so git must neither track them nor stage them.
func (s *BranchStore) cachePaths() []string {
	issuesDir := s.storageDir()
	if issuesDir == "" {
		return nil
	}
	return compactPaths([]string{issuesDir, s.relToRepo(s.statePath)})
}

// relToRepo turns an absolute path inside the repository into the
// repo-relative, slash-separated path git expects.
func (s *BranchStore) relToRepo(abs string) string {
	if s.git == nil {
		return ""
	}
	rel, err := filepath.Rel(s.git.RepoPath(), abs)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(rel)
}

// eventsPath is where current storage mode keeps its event log.
func (s *BranchStore) eventsPath() string {
	return filepath.Join(s.basePath, "events.jsonl")
}

// trackedRoots returns the candidates that hold something tracked, so a repair
// command names the directory ("git rm -r --cached -- .dingles/issues") instead
// of every file inside it.
func trackedRoots(candidates, tracked []string) []string {
	var roots []string
	for _, candidate := range candidates {
		for _, path := range tracked {
			if path == candidate || strings.HasPrefix(path, candidate+"/") {
				roots = append(roots, candidate)
				break
			}
		}
	}
	return roots
}

// compactPaths drops empty entries, keeping the order.
func compactPaths(paths []string) []string {
	var kept []string
	for _, path := range paths {
		if strings.TrimSpace(path) != "" {
			kept = append(kept, path)
		}
	}
	return kept
}

// pluralCount renders "1 file" / "3 files".
func pluralCount(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
