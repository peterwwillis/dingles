package types

import (
	"encoding/json"
	"fmt"
	"strings"
)

// DefaultIssuesBranch is the branch name used for issue storage when the
// config does not name one.
const DefaultIssuesBranch = "issues"

// CurrentSchemaVersion is the config schema version written by DocumentedJSON.
//
// A config file with no schema_version, or with an older one, predates the
// current format. A file with a *newer* one was written by a newer dingles: it
// may carry options this build has never heard of, so this build reports it and
// leaves it alone. No command rewrites an existing config.json, so no command
// can silently change or downgrade the user's configuration.
const CurrentSchemaVersion = 2

// SchemaPosition says how a config file's schema_version compares with the
// format this build writes.
type SchemaPosition int

const (
	// SchemaOlder means the file predates this build's format. A file with no
	// schema_version at all (zero) counts as older: it is a pre-2.1 config.
	SchemaOlder SchemaPosition = iota

	// SchemaCurrent means the file declares exactly this build's format.
	SchemaCurrent

	// SchemaNewer means the file was written by a newer dingles. This build may
	// ignore options it does not understand, and must never rewrite the file:
	// doing so would drop those options and downgrade the declared version.
	SchemaNewer
)

// Mode is the storage mode: where issue files live in git.
type Mode string

const (
	// ModeCurrent keeps issue files on the branch the user is working on
	// (the default).
	ModeCurrent Mode = "current"

	// ModeJSONL is the pre-2.1 spelling of ModeCurrent. It is kept as an
	// alias so old config files and `--mode jsonl` keep working: the two
	// constants compare equal by design.
	ModeJSONL Mode = ModeCurrent

	// ModeBranch keeps issue files on a dedicated branch (IssuesBranch),
	// leaving the working branch clean.
	ModeBranch Mode = "branch"
)

// ParseMode normalises a storage-mode string. The legacy "jsonl" spelling is
// accepted as an alias for "current".
func ParseMode(s string) (Mode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", string(ModeCurrent), "jsonl":
		return ModeCurrent, nil
	case string(ModeBranch):
		return ModeBranch, nil
	default:
		return "", fmt.Errorf("invalid storage mode %q (valid values: current, branch)", s)
	}
}

// Config is the on-disk dingles configuration (.dingles/config.json).
//
// The config file doubles as its own documentation: DocumentedJSON writes the
// live values next to a "_documentation" map that explains what each option
// does and which alternative values exist.
type Config struct {
	// SchemaVersion is the format version this file was written with. Zero
	// means the file predates the field: it is a pre-2.1 config.
	SchemaVersion int `json:"schema_version"`
	// StorageMode selects where issue files are stored: "current" (the
	// branch you work on) or "branch" (the dedicated IssuesBranch).
	StorageMode Mode `json:"storage_mode"`
	// IssuesBranch is the branch used when StorageMode is "branch".
	IssuesBranch string `json:"issues_branch"`
	// AutoCommit commits issue changes to their git home after every
	// mutating command.
	AutoCommit bool `json:"auto_commit"`
	// AutoFetch fetches the storage branch from the remote and refreshes the
	// local issue files before a command runs.
	AutoFetch bool `json:"auto_fetch"`
	// AutoPush pushes after AutoCommit, when a remote exists.
	AutoPush bool `json:"auto_push"`
	// AllowDanglingRefs turns off write-time validation of references to other
	// tickets: a dependency (or, later, a parent) may name a ticket this
	// repository does not know. It exists for workflows that keep tickets on
	// separate branches or remotes, where a reference the current checkout
	// cannot resolve is expected rather than a mistake.
	AllowDanglingRefs bool `json:"allow_dangling_refs"`
	// FailOnNewerSchema turns a config file whose schema_version is newer than
	// this build into a fatal error instead of a warning. It is off by default
	// so a downgrade still works; turn it on to make a repository refuse to run
	// under a build older than the one that wrote its config.
	FailOnNewerSchema bool `json:"fail_on_newer_schema"`

	// LegacyAutoSync records that the file carried the pre-2.1 `auto_sync` key
	// with value true. It is never written back (hence the "-" tag): it is the
	// evidence status and doctor need to report that the old key no longer
	// pushes, instead of letting the name promise a sync that never happens.
	LegacyAutoSync bool `json:"-"`
}

// DefaultConfig returns the configuration used when a key is missing: the
// current branch, issue storage on "issues", and no automatic git work.
func DefaultConfig() *Config {
	return &Config{
		SchemaVersion: CurrentSchemaVersion,
		StorageMode:   ModeCurrent,
		IssuesBranch:  DefaultIssuesBranch,
	}
}

// Normalize fills in defaults for unset fields and validates the mode.
func (c *Config) Normalize() error {
	if c == nil {
		return fmt.Errorf("config is nil")
	}
	m, err := ParseMode(string(c.StorageMode))
	if err != nil {
		return err
	}
	c.StorageMode = m
	if strings.TrimSpace(c.IssuesBranch) == "" {
		c.IssuesBranch = DefaultIssuesBranch
	}
	return nil
}

// SchemaPosition reports how the config file this value was read from compares
// with the format this build writes.
// AutoSyncDowngraded reports that the file asked for auto_sync (commit *and*
// push) and this build only commits. It is the condition status and doctor
// explain, so the difference between the key's name and its effect is never
// silent.
func (c *Config) AutoSyncDowngraded() bool {
	return c != nil && c.LegacyAutoSync && !c.AutoPush
}

func (c *Config) SchemaPosition() SchemaPosition {
	if c == nil {
		return SchemaOlder
	}
	switch {
	case c.SchemaVersion < CurrentSchemaVersion:
		return SchemaOlder
	case c.SchemaVersion > CurrentSchemaVersion:
		return SchemaNewer
	default:
		return SchemaCurrent
	}
}

// NeedsRewrite reports whether the config file this value was read from
// predates the current schema.
//
// It is only a report: no command rewrites an existing config any more, because
// regenerating the file from the keys this build knows would drop everything it
// does not. `dingles status` and `dingles doctor` surface the finding instead.
//
// Normalize deliberately leaves SchemaVersion alone, so this stays a statement
// about the file on disk rather than about the value in memory.
func (c *Config) NeedsRewrite() bool {
	if c == nil {
		return true
	}
	return c.SchemaPosition() == SchemaOlder
}

// SchemaAhead reports whether the file was written by a newer dingles than this
// build. Such a file may hold options this build ignores, so it is reported as a
// warning and never rewritten.
func (c *Config) SchemaAhead() bool {
	return c != nil && c.SchemaPosition() == SchemaNewer
}

// rawConfig mirrors config.json, including the pre-2.1 keys ("mode" and
// "auto_sync") that older repositories still have on disk.
type rawConfig struct {
	SchemaVersion int    `json:"schema_version"`
	StorageMode   string `json:"storage_mode"`
	IssuesBranch  string `json:"issues_branch"`
	AutoCommit    *bool  `json:"auto_commit"`
	AutoFetch     *bool  `json:"auto_fetch"`
	AutoPush      *bool  `json:"auto_push"`

	AllowDanglingRefs *bool `json:"allow_dangling_refs"`

	FailOnNewerSchema *bool `json:"fail_on_newer_schema"`

	Mode     string `json:"mode"`
	AutoSync *bool  `json:"auto_sync"`
}

// UnmarshalJSON reads both the current schema and the pre-2.1 schema, so an
// existing .dingles/config.json keeps working without a manual migration.
func (c *Config) UnmarshalJSON(data []byte) error {
	var raw rawConfig
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	cfg := DefaultConfig()

	mode := raw.StorageMode
	if strings.TrimSpace(mode) == "" {
		mode = raw.Mode
	}
	if strings.TrimSpace(mode) != "" {
		m, err := ParseMode(mode)
		if err != nil {
			return err
		}
		cfg.StorageMode = m
	}

	if strings.TrimSpace(raw.IssuesBranch) != "" {
		cfg.IssuesBranch = raw.IssuesBranch
	}
	if raw.AutoCommit != nil {
		cfg.AutoCommit = *raw.AutoCommit
	}
	if raw.AutoFetch != nil {
		cfg.AutoFetch = *raw.AutoFetch
	}
	if raw.AutoPush != nil {
		cfg.AutoPush = *raw.AutoPush
	}
	if raw.AllowDanglingRefs != nil {
		cfg.AllowDanglingRefs = *raw.AllowDanglingRefs
	}
	if raw.FailOnNewerSchema != nil {
		cfg.FailOnNewerSchema = *raw.FailOnNewerSchema
	}
	// `auto_sync: true` meant "commit and push" when the key was documented, and
	// `--sync` still means exactly that. This build keeps the narrower mapping
	// (commits only, never a surprise push) but records that the file asked for
	// the wider one, so status/doctor can report the difference and name the key
	// that restores it. A silent downgrade is what made this a bug.
	if raw.AutoSync != nil && *raw.AutoSync {
		cfg.AutoCommit = true
		cfg.LegacyAutoSync = true
	}

	// Record the version the file actually declared. An absent key stays 0 so
	// callers can tell the file is old; Normalize never fills it in, and reads
	// never rewrite the file.
	cfg.SchemaVersion = raw.SchemaVersion

	*c = *cfg
	return nil
}

// configDocumentation explains every option in the config file itself, so the
// live configuration and its documentation can never drift apart.
var configDocumentation = map[string]string{
	"schema_version": `Format version of this file (currently 2). A file without it predates ` +
		`the current format. A file with a higher number was written by a newer dingles: this ` +
		`build warns about it and never rewrites it, so you can safely run an older binary.`,
	"storage_mode": `"current" (default) keeps issue files on the branch you work on. ` +
		`"branch" keeps them on the dedicated branch named by issues_branch, leaving the ` +
		`working branch clean.`,
	"issues_branch": `Branch that stores issue files when storage_mode is "branch" ` +
		`(default "issues"). Any name works, e.g. "tickets". Never check this branch out by ` +
		`hand: dingles reads and writes it without switching branches.`,
	"auto_commit": `true commits issue changes to their git home after every command that ` +
		`changes an issue. false (default) leaves them for you to commit with --commit or ` +
		`--sync.`,
	"auto_fetch": `true fetches the storage branch from the remote and refreshes the local ` +
		`issue files before each command. false (default) works locally only, so nothing ` +
		`touches the network.`,
	"auto_push": `true pushes issue commits to the remote (requires auto_commit or --commit, ` +
		`and a remote). false (default) never pushes: pushing stays explicit.`,
	"allow_dangling_refs": `true turns off write-time validation of references to other ` +
		`tickets, so a parent or dependency may name a ticket this repository cannot ` +
		`resolve, and doctor --fix leaves those references instead of pruning them. false ` +
		`(default) rejects a missing reference target and tells you the ID, because a typo ` +
		`in a ticket ID is far more common than a deliberate cross-remote reference. Use it ` +
		`when tickets live on more than one branch or remote.`,
	"fail_on_newer_schema": `true makes a config file whose schema_version is newer than the ` +
		`running dingles a fatal error instead of a warning. false (default) warns and carries ` +
		`on, so an older binary still works on a repository a newer one set up.`,
}

type documentedConfig struct {
	Documentation map[string]string `json:"_documentation"`
	SchemaVersion int               `json:"schema_version"`
	StorageMode   Mode              `json:"storage_mode"`
	IssuesBranch  string            `json:"issues_branch"`
	AutoCommit    bool              `json:"auto_commit"`
	AutoFetch     bool              `json:"auto_fetch"`
	AutoPush      bool              `json:"auto_push"`

	AllowDanglingRefs bool `json:"allow_dangling_refs"`

	FailOnNewerSchema bool `json:"fail_on_newer_schema"`
}

// DocumentedJSON renders the config file: live values plus an inline
// "_documentation" block describing each option and its alternatives. The
// result is valid JSON, so tooling can still read it with jq.
func (c *Config) DocumentedJSON() ([]byte, error) {
	cfg := *c
	if err := cfg.Normalize(); err != nil {
		return nil, err
	}

	doc := documentedConfig{
		Documentation: configDocumentation,
		// Writing a new file always produces the current format. It is never
		// used on an existing file: `dingles init` writes config.json only when
		// it is absent, and `--mode` edits that one key in place.
		SchemaVersion: CurrentSchemaVersion,
		StorageMode:   cfg.StorageMode,
		IssuesBranch:  cfg.IssuesBranch,
		AutoCommit:    cfg.AutoCommit,
		AutoFetch:     cfg.AutoFetch,
		AutoPush:      cfg.AutoPush,

		AllowDanglingRefs: cfg.AllowDanglingRefs,

		FailOnNewerSchema: cfg.FailOnNewerSchema,
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to marshal config: %w", err)
	}
	return append(data, '\n'), nil
}

// UpdateConfigJSON sets the given top-level keys in an existing config document
// and leaves every other key exactly as it was, including keys this build does
// not recognise.
//
// It is how an existing config.json is changed surgically (the `--mode` flag is
// the only caller): dingles never regenerates a file it did not write, because a
// regeneration silently drops the options a newer version added and downgrades
// the declared schema_version.
func UpdateConfigJSON(data []byte, sets map[string]any) ([]byte, error) {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}
	if document == nil {
		return nil, fmt.Errorf("config is not a JSON object")
	}
	for key, value := range sets {
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("failed to encode %s: %w", key, err)
		}
		document[key] = encoded
	}

	out, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to marshal config: %w", err)
	}
	return append(out, '\n'), nil
}
