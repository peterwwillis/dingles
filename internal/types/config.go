package types

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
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
	// DisableAuditLog turns off the branch-mode command log written to
	// $(git dir)/dingles-audit.jsonl. The default keeps every store write
	// logged, so the command that changed the store can always be traced.
	DisableAuditLog bool `json:"disable_audit_log"`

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

	DisableAuditLog *bool `json:"disable_audit_log"`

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
	if raw.DisableAuditLog != nil {
		cfg.DisableAuditLog = *raw.DisableAuditLog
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
		`issue files before each command that changes an issue (create, update, claim, assign, ` +
		`dep, delete, compact, merge). Read-only commands never touch the network; run ` +
		`'dingles fetch' to refresh the local files on demand. false (default) works locally ` +
		`only, so nothing touches the network.`,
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
	"disable_audit_log": `true turns off the branch-mode command log ` +
		`($(git dir)/dingles-audit.jsonl), which appends one JSON line for every store write so ` +
		`the command that changed a ticket can always be traced. false (default) keeps the log on. ` +
		`It is local only, never pushed, and never affects ticket storage.`,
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

	DisableAuditLog bool `json:"disable_audit_log"`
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

		DisableAuditLog: cfg.DisableAuditLog,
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

// ConfigKeyDoc describes one configuration key for the running build: its type,
// the values it accepts, its default, and the documentation text that is also
// embedded in the file itself.
//
// It is generated from the same constants and the same configDocumentation map
// that write config.json, so a schema command cannot drift from the file it is
// describing.
type ConfigKeyDoc struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Allowed []string `json:"allowed,omitempty"`
	Default string   `json:"default"`
	Meaning string   `json:"meaning"`
}

// ConfigSchema returns every key this build writes, in the order config.json
// documents them.
func ConfigSchema() []ConfigKeyDoc {
	return []ConfigKeyDoc{
		{Name: "schema_version", Type: "int", Default: fmt.Sprint(CurrentSchemaVersion), Meaning: configDocumentation["schema_version"]},
		{Name: "storage_mode", Type: "string", Allowed: []string{string(ModeCurrent), string(ModeBranch)}, Default: string(DefaultConfig().StorageMode), Meaning: configDocumentation["storage_mode"]},
		{Name: "issues_branch", Type: "string", Default: DefaultIssuesBranch, Meaning: configDocumentation["issues_branch"]},
		{Name: "auto_commit", Type: "bool", Default: "false", Meaning: configDocumentation["auto_commit"]},
		{Name: "auto_fetch", Type: "bool", Default: "false", Meaning: configDocumentation["auto_fetch"]},
		{Name: "auto_push", Type: "bool", Default: "false", Meaning: configDocumentation["auto_push"]},
		{Name: "allow_dangling_refs", Type: "bool", Default: "false", Meaning: configDocumentation["allow_dangling_refs"]},
		{Name: "fail_on_newer_schema", Type: "bool", Default: "false", Meaning: configDocumentation["fail_on_newer_schema"]},
		{Name: "disable_audit_log", Type: "bool", Default: "false", Meaning: configDocumentation["disable_audit_log"]},
	}
}

// ConfigDocumentationKeys returns the keys the inline _documentation block
// explains. A key in the config struct but not here (or the reverse) is a
// documentation bug, and a test enforces the two sets match.
func ConfigDocumentationKeys() []string {
	keys := make([]string, 0, len(configDocumentation))
	for key := range configDocumentation {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// legacyConfigKeys are the pre-2.1 spellings. They are read but never written.
var legacyConfigKeys = []string{"mode", "auto_sync"}

// ConfigInventory is what a real config file looks like next to this build's
// schema: which documented keys are present or missing, which keys this build
// does not know, and which legacy spellings survive.
type ConfigInventory struct {
	Path          string
	SchemaVersion int
	Position      SchemaPosition
	Present       []string
	Missing       []string
	Unknown       []string
	Legacy        []string
	HasDocBlock   bool
}

// InspectConfigFile compares a config document with this build's schema without
// changing anything.
func InspectConfigFile(path string, data []byte) (ConfigInventory, error) {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil {
		return ConfigInventory{}, fmt.Errorf("failed to parse config: %w", err)
	}
	if document == nil {
		return ConfigInventory{}, fmt.Errorf("config is not a JSON object")
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ConfigInventory{}, err
	}

	inventory := ConfigInventory{
		Path:          path,
		SchemaVersion: cfg.SchemaVersion,
		Position:      cfg.SchemaPosition(),
	}
	_, inventory.HasDocBlock = document["_documentation"]

	known := make(map[string]bool, len(ConfigSchema()))
	for _, key := range ConfigSchema() {
		known[key.Name] = true
		if _, ok := document[key.Name]; ok {
			inventory.Present = append(inventory.Present, key.Name)
			continue
		}
		inventory.Missing = append(inventory.Missing, key.Name)
	}
	for key := range document {
		switch {
		case known[key]:
		case key == "_documentation":
		case isLegacyConfigKey(key):
			inventory.Legacy = append(inventory.Legacy, key)
		default:
			inventory.Unknown = append(inventory.Unknown, key)
		}
	}
	sort.Strings(inventory.Present)
	sort.Strings(inventory.Missing)
	sort.Strings(inventory.Unknown)
	sort.Strings(inventory.Legacy)
	return inventory, nil
}

func isLegacyConfigKey(key string) bool {
	for _, legacy := range legacyConfigKeys {
		if key == legacy {
			return true
		}
	}
	return false
}

// ConfigUpgrade reports what an additive migration changed (or, when it is only
// planned, would change).
type ConfigUpgrade struct {
	Changed bool
	// Summary is the per-key diff, e.g. "+schema_version", "-auto_sync",
	// "_documentation refreshed".
	Summary []string
}

// UpgradeConfigJSON rewrites a config document into this build's format
// additively.
//
// "Additively" is the whole contract: every existing value and every key this
// build does not recognise is preserved exactly, so an option a newer dingles
// added survives a migration by an older one. The only non-additive edits are
// the ones a migration is for — dropping the pre-2.1 `mode`/`auto_sync`
// spellings after mapping them, and replacing the inline `_documentation` block,
// which is documentation rather than configuration.
//
// It refuses a document whose schema_version is newer than this build: a newer
// format must never be downgraded. It is the one function allowed to rewrite an
// existing config file, and only `dingles doctor --upgrade` calls it.
func UpgradeConfigJSON(data []byte) ([]byte, ConfigUpgrade, error) {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, ConfigUpgrade{}, fmt.Errorf("failed to parse config: %w", err)
	}
	if document == nil {
		return nil, ConfigUpgrade{}, fmt.Errorf("config is not a JSON object")
	}

	// Decoding gives the effective values, including the legacy mappings, which
	// is what an absent key has to be filled in with.
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, ConfigUpgrade{}, err
	}
	if err := cfg.Normalize(); err != nil {
		return nil, ConfigUpgrade{}, err
	}
	if cfg.SchemaVersion > CurrentSchemaVersion {
		return nil, ConfigUpgrade{}, fmt.Errorf(
			"config is on schema version %d, newer than this build (schema version %d): upgrade dingles instead of downgrading the file",
			cfg.SchemaVersion, CurrentSchemaVersion)
	}

	upgrade := ConfigUpgrade{}

	// Missing documented keys are filled in with their effective values.
	effective := map[string]any{
		"storage_mode":         cfg.StorageMode,
		"issues_branch":        cfg.IssuesBranch,
		"auto_commit":          cfg.AutoCommit,
		"auto_fetch":           cfg.AutoFetch,
		"auto_push":            cfg.AutoPush,
		"allow_dangling_refs":  cfg.AllowDanglingRefs,
		"fail_on_newer_schema": cfg.FailOnNewerSchema,
		"disable_audit_log":    cfg.DisableAuditLog,
	}
	sets := map[string]any{}
	for _, key := range ConfigSchema() {
		if _, ok := document[key.Name]; ok {
			continue
		}
		if key.Name == "schema_version" {
			sets[key.Name] = CurrentSchemaVersion
			upgrade.Changed = true
			upgrade.Summary = append(upgrade.Summary, "+schema_version")
			continue
		}
		value, ok := effective[key.Name]
		if !ok {
			continue
		}
		sets[key.Name] = value
		upgrade.Changed = true
		upgrade.Summary = append(upgrade.Summary, "+"+key.Name)
	}

	// A present schema_version that is merely old is raised to the current one.
	if _, ok := document["schema_version"]; ok && cfg.SchemaVersion != CurrentSchemaVersion {
		sets["schema_version"] = CurrentSchemaVersion
		upgrade.Changed = true
		upgrade.Summary = append(upgrade.Summary, fmt.Sprintf("schema_version: %d -> %d", cfg.SchemaVersion, CurrentSchemaVersion))
	}

	// Legacy spellings are dropped after mapping: their meaning now lives in
	// the documented keys, and leaving them would keep promising something the
	// file no longer says.
	for _, legacy := range legacyConfigKeys {
		if _, ok := document[legacy]; !ok {
			continue
		}
		delete(document, legacy)
		upgrade.Changed = true
		upgrade.Summary = append(upgrade.Summary, "-"+legacy)
	}

	// The documentation block is documentation, not configuration, so
	// refreshing it is the one non-additive edit a migration may make.
	currentDoc, err := json.Marshal(configDocumentation)
	if err != nil {
		return nil, ConfigUpgrade{}, fmt.Errorf("failed to encode documentation: %w", err)
	}
	// Compare the *decoded* block, not its raw bytes: the same documentation
	// indented by the surrounding MarshalIndent is the same documentation, and a
	// byte comparison made the migration non-idempotent.
	var existingDoc map[string]string
	if raw, ok := document["_documentation"]; ok {
		_ = json.Unmarshal(raw, &existingDoc)
	}
	if !reflect.DeepEqual(existingDoc, configDocumentation) {
		upgrade.Changed = true
		upgrade.Summary = append(upgrade.Summary, "_documentation refreshed")
	}
	document["_documentation"] = currentDoc

	for key, value := range sets {
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, ConfigUpgrade{}, fmt.Errorf("failed to encode %s: %w", key, err)
		}
		document[key] = encoded
	}

	out, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, ConfigUpgrade{}, fmt.Errorf("failed to marshal config: %w", err)
	}
	out = append(out, '\n')

	// Validate before returning: a migration that produced an unloadable file
	// must never be written.
	var check Config
	if err := json.Unmarshal(out, &check); err != nil {
		return nil, ConfigUpgrade{}, fmt.Errorf("migration produced an invalid config: %w", err)
	}
	if check.SchemaVersion != CurrentSchemaVersion {
		return nil, ConfigUpgrade{}, fmt.Errorf("migration did not set schema_version to %d", CurrentSchemaVersion)
	}
	return out, upgrade, nil
}
