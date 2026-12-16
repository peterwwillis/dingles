package store

import (
	"peterw.io/dingles/internal/types"
)

// This file gives every finding code the explanation a report needs to be
// actionable: what was observed in user terms, what it costs, whether it is
// expected for this configuration, what caused it, and the exact remedies.
//
// The code alone used to carry only a message and a "fix:" line, which was
// enough to name a problem and not enough to decide what to do about it. The
// two findings a branch-mode repository produces most often —
// remote-divergence and pending-issue-changes — are also the two where the
// answer depends on the configuration: benign for a solo repository, serious
// for a shared one. Nothing in the old output could tell them apart.
//
// A code with no entry here fails the metadata test, so a new finding cannot be
// added without saying what it means and what the reader should do.

// ActionScope says whether a remedy fixes this occurrence or changes the
// configuration so the condition stops recurring.
type ActionScope string

const (
	// ActionOneOff fixes what is wrong now.
	ActionOneOff ActionScope = "one-off"
	// ActionPermanent changes the configuration or the repository so the
	// condition does not come back.
	ActionPermanent ActionScope = "permanent"
)

// Action is one concrete remedy. Command is copy-pasteable; ConfigEdit names
// the key to change when the remedy is a configuration decision rather than a
// command. Advice that has no command (upgrading a binary, inspecting a file by
// hand) carries only a Label, so it is still listed rather than dropped.
type Action struct {
	Label      string      `json:"label"`
	Command    string      `json:"command,omitempty"`
	ConfigEdit string      `json:"config_edit,omitempty"`
	Scope      ActionScope `json:"scope"`
}

// findingMeta is the per-code explanation. Functions receive the live config so
// a finding can say "this is expected because auto_push is false" instead of
// guessing, and a zero-valued function means "nothing to add".
type findingMeta struct {
	Meaning     string
	Consequence string
	// Expected reports whether this state is a normal consequence of the
	// current configuration rather than something to fix.
	Expected func(cfg *types.Config) bool
	// CausedBy names the configuration key/value responsible, when there is
	// one.
	CausedBy func(cfg *types.Config) string
	Actions  func(cfg *types.Config) []Action
	DocsRef  string
}

// findingMetaTable is the registry. Its keys must cover every FindingCode.
var findingMetaTable = map[FindingCode]findingMeta{
	FindingTrackedIssueCache: {
		Meaning:     "the issue working copy is committed on the branch you work on",
		Consequence: "it is code history, so switching branches can replace or delete it and dingles then reads a different set of tickets",
		Actions: func(*types.Config) []Action {
			return []Action{{Label: "stop tracking the cache", Command: "dingles doctor --fix", Scope: ActionOneOff}}
		},
		DocsRef: "DESIGN.md",
	},
	FindingMissingIgnoreEntries: {
		Meaning:     "no ignore rule covers the issue working copy or its sync state",
		Consequence: "`git add -A` stages the cache, which is how tickets end up in code history",
		Actions: func(*types.Config) []Action {
			return []Action{{Label: "add the ignore entries", Command: "dingles doctor --fix", Scope: ActionOneOff}}
		},
		DocsRef: "DESIGN.md",
	},
	FindingLegacyConfig: {
		Meaning:     "config.json was written by an older dingles and predates the current schema",
		Consequence: "options added since then are absent, so they behave as their defaults; nothing is broken, but the file no longer shows what this build understands",
		Expected:    func(*types.Config) bool { return true },
		Actions: func(*types.Config) []Action {
			return []Action{
				{Label: "migrate the file to the current format", Command: "dingles doctor --upgrade --fix", Scope: ActionOneOff},
				{Label: "read the target format first", Command: "dingles config --schema", Scope: ActionOneOff},
			}
		},
		DocsRef: "CONFIG_REPAIRS.md",
	},
	FindingSchemaAhead: {
		Meaning:     "config.json was written by a newer dingles",
		Consequence: "this build ignores options it does not know, and it will not change the file; behaviour may differ from what the file describes",
		Actions: func(*types.Config) []Action {
			return []Action{
				{Label: "upgrade dingles to a build that understands this schema", Scope: ActionOneOff},
				{Label: "make the mismatch fatal so nothing silently ignores options", ConfigEdit: "fail_on_newer_schema: true", Scope: ActionPermanent},
			}
		},
		DocsRef: "CONFIG_REPAIRS.md",
	},
	FindingMissingStorageBranch: {
		Meaning:     "branch mode is configured but the storage branch does not exist, so every ticket lives only in .dingles/issues",
		Consequence: "the cache is gitignored: `git clean -xdf` or a fresh clone destroys every ticket, and only the branch could restore them",
		Actions: func(*types.Config) []Action {
			return []Action{
				{Label: "create the branch from the working copy", Command: "dingles doctor --fix-branches", Scope: ActionOneOff},
				{Label: "store tickets as they change", ConfigEdit: "auto_commit: true", Scope: ActionPermanent},
			}
		},
		DocsRef: "DESIGN.md",
	},
	FindingStorageBranchHasCode: {
		Meaning:     "the storage branch carries files that are not issue files (a pre-2.1 layout)",
		Consequence: "it wastes space and confuses `git log` on the branch; the next commit to it keeps only issue files, with the old tip kept as a backup ref",
		Expected:    func(*types.Config) bool { return true },
		Actions: func(*types.Config) []Action {
			return []Action{{Label: "trim the branch to issue files", Command: "dingles doctor --fix-branches", Scope: ActionOneOff}}
		},
		DocsRef: "DESIGN.md",
	},
	FindingStrayEventLog: {
		Meaning:     "branch storage does not use .dingles/events.jsonl, but one is present",
		Consequence: "nothing reads it, and it can be mistaken for the live store; it is left over from current mode",
		Expected:    func(*types.Config) bool { return true },
		Actions: func(*types.Config) []Action {
			return []Action{{Label: "remove the leftover log", Command: "dingles doctor --fix", Scope: ActionOneOff}}
		},
		DocsRef: "CONFIG_REPAIRS.md",
	},
	FindingOtherModeTickets: {
		Meaning:     "the other storage layout still holds tickets that the configured store does not have",
		Consequence: "they are hidden from every view until they are moved, and deleting the old layout would lose them",
		Actions: func(*types.Config) []Action {
			return []Action{
				{Label: "move the tickets into the configured store", Command: "dingles doctor --fix", Scope: ActionOneOff},
				{Label: "or merge a whole branch instead", Command: "dingles merge", Scope: ActionOneOff},
			}
		},
		DocsRef: "DESIGN.md",
	},
	FindingPendingChanges: {
		Meaning:     "the issue working copy has changes that are not on its git home yet",
		Consequence: "they exist only in your working tree: in branch mode that is .dingles/issues, which is gitignored and is deleted by `git clean -xdf`; in current mode they die with an abandoned checkout",
		Expected: func(cfg *types.Config) bool {
			// In current mode, uncommitted issue files are part of the working
			// tree the user commits anyway, so the documented default is fine.
			// In branch mode the same default is the data-loss case.
			return cfg.StorageMode != types.ModeBranch
		},
		CausedBy: func(cfg *types.Config) string {
			if cfg.AutoCommit {
				return ""
			}
			return "auto_commit: false"
		},
		Actions: func(*types.Config) []Action {
			return []Action{
				{Label: "commit and push everything pending", Command: "dingles sync", Scope: ActionOneOff},
				{Label: "commit the working copy locally", Command: "dingles doctor --fix", Scope: ActionOneOff},
				{Label: "commit after every change", ConfigEdit: "auto_commit: true", Scope: ActionPermanent},
			}
		},
		DocsRef: "DESIGN.md",
	},
	FindingIncompleteWorkingCopy: {
		Meaning:     "the storage branch holds issue files that the working copy does not",
		Consequence: "a commit made from this working copy deletes those tickets from the branch unless they are restored first",
		Actions: func(*types.Config) []Action {
			return []Action{
				{Label: "restore them from the storage branch", Command: "dingles doctor --fix", Scope: ActionOneOff},
				{Label: "restore them, then share the result", Command: "dingles sync", Scope: ActionOneOff},
			}
		},
		DocsRef: "DESIGN.md",
	},
	FindingRemoteDivergence: {
		Meaning:     "your issue branch and its remote disagree: some ticket changes exist only on this machine, or only on the remote",
		Consequence: "teammates cannot see changes you have not pushed, and you cannot see changes you have not fetched",
		Expected: func(cfg *types.Config) bool {
			// Never pushing is a documented default ("pushing stays
			// explicit"), so a solo repository is not misconfigured.
			return !cfg.AutoPush
		},
		CausedBy: func(cfg *types.Config) string {
			if cfg.AutoPush {
				return ""
			}
			return "auto_push: false"
		},
		Actions: func(*types.Config) []Action {
			return []Action{
				{Label: "commit and push the storage branch", Command: "dingles sync", Scope: ActionOneOff},
				{Label: "push automatically after every commit", ConfigEdit: "auto_push: true", Scope: ActionPermanent},
			}
		},
		DocsRef: "DESIGN.md",
	},
	FindingLegacyAutoSync: {
		Meaning:     "config.json sets the pre-2.1 auto_sync key, which this build maps onto auto_commit only",
		Consequence: "the key's name promises a sync, but ticket changes are committed on this machine and never pushed",
		Actions: func(*types.Config) []Action {
			return []Action{
				{Label: "restore the push the key promised", ConfigEdit: "auto_push: true", Scope: ActionPermanent},
				{Label: "migrate the legacy key away", Command: "dingles doctor --upgrade --fix", Scope: ActionOneOff},
			}
		},
		DocsRef: "CONFIG_REPAIRS.md",
	},
	FindingDanglingDependency: {
		Meaning:     "a ticket depends on an ID that does not exist (or on itself)",
		Consequence: "it can never become ready, so it never appears in `dingles ready`",
		Expected: func(cfg *types.Config) bool {
			return cfg.AllowDanglingRefs
		},
		CausedBy: func(cfg *types.Config) string {
			if cfg.AllowDanglingRefs {
				return "allow_dangling_refs: true"
			}
			return ""
		},
		Actions: func(*types.Config) []Action {
			return []Action{
				{Label: "drop the unresolvable dependency", Command: "dingles doctor --fix", Scope: ActionOneOff},
				{Label: "keep cross-remote references deliberately", ConfigEdit: "allow_dangling_refs: true", Scope: ActionPermanent},
			}
		},
		DocsRef: "CONFIG_REPAIRS.md",
	},
	FindingUnknownParent: {
		Meaning:     "a ticket names a parent that does not exist",
		Consequence: "it never appears under a tree root, so the hierarchy hides it",
		Expected: func(cfg *types.Config) bool {
			return cfg.AllowDanglingRefs
		},
		CausedBy: func(cfg *types.Config) string {
			if cfg.AllowDanglingRefs {
				return "allow_dangling_refs: true"
			}
			return ""
		},
		Actions: func(*types.Config) []Action {
			return []Action{
				{Label: "clear the pointer to nothing", Command: "dingles doctor --fix", Scope: ActionOneOff},
				{Label: "keep cross-remote references deliberately", ConfigEdit: "allow_dangling_refs: true", Scope: ActionPermanent},
			}
		},
		DocsRef: "CONFIG_REPAIRS.md",
	},
	FindingCorruptIssueData: {
		Meaning:     "part of the store could not be read back",
		Consequence: "every listing is silently missing that content until it is repaired; no dingles command will guess what it said",
		Actions: func(*types.Config) []Action {
			return []Action{
				{Label: "inspect the named file by hand and restore it from git if possible", Scope: ActionOneOff},
			}
		},
		DocsRef: "CONFIG_REPAIRS.md",
	},
	FindingMissingGitIdentity: {
		Meaning:     "git has no user.name or user.email configured",
		Consequence: "a commit dingles is about to make would fail, after the issue change has already been made",
		Actions: func(*types.Config) []Action {
			return []Action{
				{Label: "set a repository identity", Command: `git config user.name "Your Name" && git config user.email you@example.com`, Scope: ActionPermanent},
				{Label: "or set a global identity", Command: `git config --global user.name "Your Name" && git config --global user.email you@example.com`, Scope: ActionPermanent},
			}
		},
		DocsRef: "DESIGN.md",
	},
}

// AllFindingCodes lists every condition the store can report. It exists so a
// test can prove the metadata table covers all of them.
func AllFindingCodes() []FindingCode {
	return []FindingCode{
		FindingTrackedIssueCache,
		FindingMissingIgnoreEntries,
		FindingLegacyConfig,
		FindingSchemaAhead,
		FindingMissingStorageBranch,
		FindingStorageBranchHasCode,
		FindingStrayEventLog,
		FindingOtherModeTickets,
		FindingPendingChanges,
		FindingIncompleteWorkingCopy,
		FindingRemoteDivergence,
		FindingLegacyAutoSync,
		FindingDanglingDependency,
		FindingUnknownParent,
		FindingCorruptIssueData,
		FindingMissingGitIdentity,
	}
}

// decorate fills in the explanation for one finding. Fields a producer set
// itself are kept: some findings are more specific than the shared table (a
// dangling dependency names the two IDs involved).
func (f *Finding) decorate(cfg *types.Config) {
	meta, ok := findingMetaTable[f.Code]
	if !ok {
		return
	}
	if f.Meaning == "" {
		f.Meaning = meta.Meaning
	}
	if f.Consequence == "" {
		f.Consequence = meta.Consequence
	}
	if !f.ExpectedSet && meta.Expected != nil {
		f.Expected = meta.Expected(cfg)
		f.ExpectedSet = true
	}
	if f.CausedBy == "" && meta.CausedBy != nil {
		f.CausedBy = meta.CausedBy(cfg)
	}
	if len(f.Actions) == 0 && meta.Actions != nil {
		f.Actions = meta.Actions(cfg)
	}
	if f.DocsRef == "" {
		f.DocsRef = meta.DocsRef
	}
}

// decorate attaches the explanation to every finding in the report. A finding
// with no table entry keeps its message: an unexplained finding is better than
// a dropped one.
func (r *HealthReport) decorate(cfg *types.Config) {
	for i := range r.Findings {
		r.Findings[i].decorate(cfg)
	}
}

// NeedsAttention reports whether a finding is something the user has to decide
// about: a condition that is not expected for this configuration.
func (f Finding) NeedsAttention() bool {
	return !f.Expected
}

// CountNeedsAttention counts the findings a human has to act on, and how many
// are expected for the current configuration. doctor uses it so "Nothing to
// repair." can never appear above a non-empty Remaining list.
func (r HealthReport) CountNeedsAttention() (needs, expected int) {
	for _, finding := range r.Findings {
		if finding.NeedsAttention() {
			needs++
			continue
		}
		expected++
	}
	return needs, expected
}
