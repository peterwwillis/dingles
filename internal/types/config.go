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
// current format. It still loads — the pre-2.1 keys keep working — but only
// `dingles init` rewrites it. Reads never write the file, so no command can
// silently change the user's configuration.
const CurrentSchemaVersion = 2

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

// NeedsRewrite reports whether the config file this value was read from
// predates the current schema, and so should be rewritten by `dingles init`.
//
// Normalize deliberately leaves SchemaVersion alone: only this method may turn
// "the file on disk is old" into a decision, and only init acts on it.
func (c *Config) NeedsRewrite() bool {
	if c == nil {
		return true
	}
	return c.SchemaVersion < CurrentSchemaVersion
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
	// auto_sync only ever drove automatic commits, so a legacy "true" enables
	// commits but never surprise pushes.
	if raw.AutoSync != nil && *raw.AutoSync {
		cfg.AutoCommit = true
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
		`the current format: dingles still reads it, and only "dingles init" rewrites it.`,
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
}

type documentedConfig struct {
	Documentation map[string]string `json:"_documentation"`
	SchemaVersion int               `json:"schema_version"`
	StorageMode   Mode              `json:"storage_mode"`
	IssuesBranch  string            `json:"issues_branch"`
	AutoCommit    bool              `json:"auto_commit"`
	AutoFetch     bool              `json:"auto_fetch"`
	AutoPush      bool              `json:"auto_push"`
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
		// Writing always produces the current format, which is what makes
		// `dingles init` the upgrade path for an old file.
		SchemaVersion: CurrentSchemaVersion,
		StorageMode:   cfg.StorageMode,
		IssuesBranch:  cfg.IssuesBranch,
		AutoCommit:    cfg.AutoCommit,
		AutoFetch:     cfg.AutoFetch,
		AutoPush:      cfg.AutoPush,
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to marshal config: %w", err)
	}
	return append(data, '\n'), nil
}
