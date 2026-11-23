package types

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestParseMode(t *testing.T) {
	cases := map[string]Mode{
		"":          ModeCurrent,
		"current":   ModeCurrent,
		"CURRENT":   ModeCurrent,
		" current ": ModeCurrent,
		"jsonl":     ModeCurrent, // pre-2.1 spelling
		"branch":    ModeBranch,
		"Branch":    ModeBranch,
	}
	for in, want := range cases {
		got, err := ParseMode(in)
		if err != nil {
			t.Errorf("ParseMode(%q) returned error: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("ParseMode(%q) = %q, want %q", in, got, want)
		}
	}

	if _, err := ParseMode("database"); err == nil {
		t.Error("ParseMode accepted an invalid mode")
	}
}

func TestConfigDefaults(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.StorageMode != ModeCurrent {
		t.Errorf("default storage mode = %q, want %q", cfg.StorageMode, ModeCurrent)
	}
	if cfg.IssuesBranch != DefaultIssuesBranch {
		t.Errorf("default issues branch = %q, want %q", cfg.IssuesBranch, DefaultIssuesBranch)
	}
	if cfg.AutoCommit || cfg.AutoFetch || cfg.AutoPush {
		t.Errorf("auto flags must default to false: %+v", cfg)
	}
}

// TestConfigUnmarshalLegacy verifies pre-2.1 config files still load: the
// single "mode" key maps onto storage_mode and "auto_sync" onto auto_commit.
func TestConfigUnmarshalLegacy(t *testing.T) {
	t.Run("BranchMode", func(t *testing.T) {
		var cfg Config
		if err := json.Unmarshal([]byte(`{"mode":"branch","issues_branch":"tickets","auto_sync":false}`), &cfg); err != nil {
			t.Fatalf("legacy config failed to load: %v", err)
		}
		if cfg.StorageMode != ModeBranch {
			t.Errorf("storage mode = %q, want branch", cfg.StorageMode)
		}
		if cfg.IssuesBranch != "tickets" {
			t.Errorf("issues branch = %q, want tickets", cfg.IssuesBranch)
		}
		if cfg.AutoCommit || cfg.AutoPush {
			t.Errorf("auto_sync=false must leave all auto flags off: %+v", cfg)
		}
	})

	t.Run("JSONLMode", func(t *testing.T) {
		var cfg Config
		if err := json.Unmarshal([]byte(`{"mode":"jsonl"}`), &cfg); err != nil {
			t.Fatalf("legacy config failed to load: %v", err)
		}
		if cfg.StorageMode != ModeCurrent {
			t.Errorf("jsonl must normalise to current, got %q", cfg.StorageMode)
		}
	})

	t.Run("AutoSyncEnablesCommit", func(t *testing.T) {
		var cfg Config
		if err := json.Unmarshal([]byte(`{"mode":"branch","auto_sync":true}`), &cfg); err != nil {
			t.Fatalf("legacy config failed to load: %v", err)
		}
		if !cfg.AutoCommit {
			t.Error("auto_sync=true must enable auto_commit")
		}
		if cfg.AutoPush {
			t.Error("auto_sync=true must not enable surprise pushes")
		}
	})

	t.Run("EmptyObjectUsesDefaults", func(t *testing.T) {
		var cfg Config
		if err := json.Unmarshal([]byte(`{}`), &cfg); err != nil {
			t.Fatalf("empty config failed to load: %v", err)
		}
		if cfg.StorageMode != ModeCurrent || cfg.IssuesBranch != DefaultIssuesBranch {
			t.Errorf("empty config must use defaults: %+v", cfg)
		}
	})

	t.Run("InvalidModeIsAnError", func(t *testing.T) {
		var cfg Config
		err := json.Unmarshal([]byte(`{"mode":"sqlite"}`), &cfg)
		if err == nil {
			t.Fatal("invalid mode must be rejected")
		}
		if !strings.Contains(err.Error(), "invalid storage mode") {
			t.Errorf("error should name the problem: %v", err)
		}
	})
}

// TestConfigDocumentedJSON verifies the config file is both machine-readable
// and self-documenting: every option appears with its live value and an
// explanation of the alternatives (ding-39d77a20).
func TestConfigDocumentedJSON(t *testing.T) {
	cfg := &Config{
		StorageMode:  ModeBranch,
		IssuesBranch: "tickets",
		AutoCommit:   true,
		AutoFetch:    true,
		AutoPush:     true,
	}

	data, err := cfg.DocumentedJSON()
	if err != nil {
		t.Fatalf("DocumentedJSON failed: %v", err)
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Error("config file should end with a newline")
	}

	// Valid JSON, so jq and friends keep working.
	var generic map[string]any
	if err := json.Unmarshal(data, &generic); err != nil {
		t.Fatalf("documented config is not valid JSON: %v\n%s", err, data)
	}

	// Live values round-trip through the normal schema.
	var round Config
	if err := json.Unmarshal(data, &round); err != nil {
		t.Fatalf("documented config failed to load: %v", err)
	}
	if round.StorageMode != ModeBranch || round.IssuesBranch != "tickets" ||
		!round.AutoCommit || !round.AutoFetch || !round.AutoPush {
		t.Errorf("documented config lost values: %+v", round)
	}

	// Every option is documented, and the docs name the alternatives.
	docs, ok := generic["_documentation"].(map[string]any)
	if !ok {
		t.Fatalf("missing _documentation block: %s", data)
	}
	for _, key := range []string{"schema_version", "storage_mode", "issues_branch", "auto_commit", "auto_fetch", "auto_push"} {
		text, ok := docs[key].(string)
		if !ok || strings.TrimSpace(text) == "" {
			t.Errorf("option %q is not documented", key)
			continue
		}
		if _, present := generic[key]; !present {
			t.Errorf("option %q has documentation but no live value", key)
		}
	}
	if text, _ := docs["storage_mode"].(string); !strings.Contains(text, `"current"`) || !strings.Contains(text, `"branch"`) {
		t.Errorf("storage_mode docs should explain both values: %q", text)
	}
}

// TestConfigDocumentedJSONNormalizes verifies unset fields are filled in
// before the file is written, so users see real defaults rather than empty
// strings.
func TestConfigDocumentedJSONNormalizes(t *testing.T) {
	data, err := (&Config{}).DocumentedJSON()
	if err != nil {
		t.Fatalf("DocumentedJSON failed: %v", err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("failed to load: %v", err)
	}
	if cfg.StorageMode != ModeCurrent || cfg.IssuesBranch != DefaultIssuesBranch {
		t.Errorf("defaults not written: %+v", cfg)
	}
}

// TestConfigSchemaVersion verifies the config file records the format version
// it was written with, that a file without one is recognised as old, and that
// nothing but DocumentedJSON (the init path) upgrades it (ding-98ba97c9).
func TestConfigSchemaVersion(t *testing.T) {
	t.Run("DefaultIsCurrentAndClean", func(t *testing.T) {
		cfg := DefaultConfig()
		if cfg.SchemaVersion != CurrentSchemaVersion {
			t.Errorf("default schema_version = %d, want %d", cfg.SchemaVersion, CurrentSchemaVersion)
		}
		if cfg.NeedsRewrite() {
			t.Error("a fresh config should not need a rewrite")
		}
	})

	t.Run("AbsentVersionIsLegacy", func(t *testing.T) {
		var cfg Config
		if err := json.Unmarshal([]byte(`{"storage_mode":"branch","issues_branch":"issues"}`), &cfg); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if cfg.SchemaVersion != 0 {
			t.Errorf("absent schema_version = %d, want 0", cfg.SchemaVersion)
		}
		if !cfg.NeedsRewrite() {
			t.Error("a config without schema_version should need a rewrite")
		}
		if cfg.StorageMode != ModeBranch || cfg.IssuesBranch != "issues" {
			t.Errorf("current keys lost while reading a legacy file: %+v", cfg)
		}
	})

	t.Run("PreLegacyKeysAreStillLegacy", func(t *testing.T) {
		var cfg Config
		if err := json.Unmarshal([]byte(`{"mode":"branch","auto_sync":true}`), &cfg); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if !cfg.NeedsRewrite() {
			t.Error("a pre-2.1 config should need a rewrite")
		}
		if cfg.StorageMode != ModeBranch || !cfg.AutoCommit {
			t.Errorf("legacy keys not mapped: %+v", cfg)
		}
	})

	t.Run("OlderVersionNeedsRewrite", func(t *testing.T) {
		var cfg Config
		if err := json.Unmarshal([]byte(`{"schema_version":1}`), &cfg); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if !cfg.NeedsRewrite() {
			t.Error("an older schema_version should need a rewrite")
		}
	})

	t.Run("CurrentVersionDoesNot", func(t *testing.T) {
		var cfg Config
		if err := json.Unmarshal([]byte(`{"schema_version":2}`), &cfg); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if cfg.NeedsRewrite() {
			t.Error("the current schema_version must not need a rewrite")
		}
	})

	t.Run("NormalizeLeavesTheVersionAlone", func(t *testing.T) {
		cfg := &Config{}
		if err := cfg.Normalize(); err != nil {
			t.Fatalf("Normalize failed: %v", err)
		}
		if cfg.SchemaVersion != 0 {
			t.Errorf("Normalize upgraded the version in memory to %d; only a rewrite may do that", cfg.SchemaVersion)
		}
		if !cfg.NeedsRewrite() {
			t.Error("Normalize must not hide that the file is old")
		}
	})

	t.Run("DocumentedJSONWritesCurrentVersion", func(t *testing.T) {
		legacy := &Config{StorageMode: ModeBranch, IssuesBranch: "issues"}
		data, err := legacy.DocumentedJSON()
		if err != nil {
			t.Fatalf("DocumentedJSON failed: %v", err)
		}

		var written map[string]any
		if err := json.Unmarshal(data, &written); err != nil {
			t.Fatalf("documented config is not valid JSON: %v", err)
		}
		if got := written["schema_version"]; got != float64(CurrentSchemaVersion) {
			t.Errorf("written schema_version = %v, want %d", got, CurrentSchemaVersion)
		}

		var round Config
		if err := json.Unmarshal(data, &round); err != nil {
			t.Fatalf("written config failed to load: %v", err)
		}
		if round.NeedsRewrite() {
			t.Error("a config just written by DocumentedJSON must not need a rewrite")
		}
	})
}

// TestConfigSchemaPosition verifies the three-way comparison, which is what
// keeps "the file is older than me" and "the file is newer than me" from being
// confused: the first is only a report, the second is a warning that the file
// must never be rewritten (ding-ed914abe).
func TestConfigSchemaPosition(t *testing.T) {
	cases := []struct {
		name    string
		json    string
		want    SchemaPosition
		rewrite bool
		ahead   bool
	}{
		{"absent", `{"storage_mode":"current"}`, SchemaOlder, true, false},
		{"older", `{"schema_version":1}`, SchemaOlder, true, false},
		{"current", `{"schema_version":2}`, SchemaCurrent, false, false},
		{"newer", `{"schema_version":3}`, SchemaNewer, false, true},
		{"farNewer", `{"schema_version":99}`, SchemaNewer, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var cfg Config
			if err := json.Unmarshal([]byte(tc.json), &cfg); err != nil {
				t.Fatalf("unmarshal failed: %v", err)
			}
			if got := cfg.SchemaPosition(); got != tc.want {
				t.Errorf("SchemaPosition() = %v, want %v", got, tc.want)
			}
			if got := cfg.NeedsRewrite(); got != tc.rewrite {
				t.Errorf("NeedsRewrite() = %v, want %v", got, tc.rewrite)
			}
			if got := cfg.SchemaAhead(); got != tc.ahead {
				t.Errorf("SchemaAhead() = %v, want %v", got, tc.ahead)
			}
			if cfg.NeedsRewrite() && cfg.SchemaAhead() {
				t.Error("a file cannot be both older and newer than this build")
			}
		})
	}

	t.Run("NilIsOlderNotAhead", func(t *testing.T) {
		var cfg *Config
		if !cfg.NeedsRewrite() {
			t.Error("a nil config should need a rewrite")
		}
		if cfg.SchemaAhead() {
			t.Error("a nil config is not ahead of this build")
		}
	})
}

// TestConfigFailOnNewerSchema verifies the opt-in option that turns a newer
// config into a fatal error: it is off by default, survives a round trip
// through the file, and is documented in the file itself.
func TestConfigFailOnNewerSchema(t *testing.T) {
	t.Run("DefaultIsOff", func(t *testing.T) {
		if DefaultConfig().FailOnNewerSchema {
			t.Error("fail_on_newer_schema must default to false: an older binary should still work")
		}
	})

	t.Run("RoundTrip", func(t *testing.T) {
		cfg := DefaultConfig()
		cfg.FailOnNewerSchema = true
		data, err := cfg.DocumentedJSON()
		if err != nil {
			t.Fatalf("DocumentedJSON failed: %v", err)
		}
		var round Config
		if err := json.Unmarshal(data, &round); err != nil {
			t.Fatalf("written config failed to load: %v", err)
		}
		if !round.FailOnNewerSchema {
			t.Errorf("fail_on_newer_schema lost across the round trip: %s", data)
		}

		var written map[string]any
		if err := json.Unmarshal(data, &written); err != nil {
			t.Fatalf("documented config is not valid JSON: %v", err)
		}
		doc, ok := written["_documentation"].(map[string]any)
		if !ok {
			t.Fatalf("no _documentation block: %v", written)
		}
		if _, ok := doc["fail_on_newer_schema"]; !ok {
			t.Error("fail_on_newer_schema is not documented in the file itself")
		}
	})
}

// TestUpdateConfigJSON verifies an existing config can be changed surgically:
// only the named keys move, and everything else — including keys this build
// does not understand — is preserved. That is what makes `init --mode` safe to
// run on a file a newer dingles wrote (ding-ed914abe).
func TestUpdateConfigJSON(t *testing.T) {
	original := `{
  "schema_version": 99,
  "storage_mode": "current",
  "future_option": {"nested": [1, 2, 3]},
  "auto_push": true
}`

	updated, err := UpdateConfigJSON([]byte(original), map[string]any{"storage_mode": "branch"})
	if err != nil {
		t.Fatalf("UpdateConfigJSON failed: %v", err)
	}

	var doc map[string]json.RawMessage
	if err := json.Unmarshal(updated, &doc); err != nil {
		t.Fatalf("updated config is not valid JSON: %v", err)
	}
	if got := string(doc["storage_mode"]); got != `"branch"` {
		t.Errorf("storage_mode = %s, want \"branch\"", got)
	}
	want := map[string]any{
		"schema_version": float64(99),
		"storage_mode":   "branch",
		"future_option":  map[string]any{"nested": []any{float64(1), float64(2), float64(3)}},
		"auto_push":      true,
	}
	var decoded map[string]any
	if err := json.Unmarshal(updated, &decoded); err != nil {
		t.Fatalf("updated config is not valid JSON: %v", err)
	}
	if len(decoded) != len(want) {
		t.Errorf("keys were added or dropped: %v", decoded)
	}
	for key, wantValue := range want {
		if got := decoded[key]; !reflect.DeepEqual(got, wantValue) {
			t.Errorf("%s = %v, want %v (an unknown option must survive)", key, got, wantValue)
		}
	}

	t.Run("RejectsNonObject", func(t *testing.T) {
		if _, err := UpdateConfigJSON([]byte(`[]`), nil); err == nil {
			t.Error("a JSON array is not a config document")
		}
	})
}

// TestAutoSyncDowngradeIsVisible verifies the pre-2.1 auto_sync key records
// that it asked for a push this build will not perform, so status and doctor
// can say so instead of the name promising a sync that never happens.
func TestAutoSyncDowngradeIsVisible(t *testing.T) {
	var cfg Config
	if err := json.Unmarshal([]byte(`{"mode":"branch","auto_sync":true}`), &cfg); err != nil {
		t.Fatalf("legacy config failed to load: %v", err)
	}
	if !cfg.LegacyAutoSync {
		t.Error("auto_sync=true must be recorded")
	}
	if !cfg.AutoSyncDowngraded() {
		t.Error("commit-only mapping of auto_sync must be reported as a downgrade")
	}

	var explicit Config
	if err := json.Unmarshal([]byte(`{"mode":"branch","auto_sync":true,"auto_push":true}`), &explicit); err != nil {
		t.Fatalf("legacy config failed to load: %v", err)
	}
	if explicit.AutoSyncDowngraded() {
		t.Error("auto_push=true restores the documented behaviour, so there is nothing to report")
	}

	// The evidence must never be written back: it describes the file, it is
	// not an option.
	encoded, err := cfg.DocumentedJSON()
	if err != nil {
		t.Fatalf("DocumentedJSON failed: %v", err)
	}
	if strings.Contains(string(encoded), "legacy_auto_sync") {
		t.Errorf("LegacyAutoSync must not be serialised: %s", encoded)
	}
	var noSync Config
	if err := json.Unmarshal([]byte(`{"mode":"branch"}`), &noSync); err != nil {
		t.Fatalf("config failed to load: %v", err)
	}
	if noSync.AutoSyncDowngraded() {
		t.Error("a config without auto_sync has nothing downgraded")
	}
}

// TestConfigSchemaCoversEveryKey enforces that the published schema, the inline
// documentation block and the struct that writes the file describe the same key
// set. A key added to one without the others is a documentation bug, and this is
// the only place that can notice it for all three at once.
func TestConfigSchemaCoversEveryKey(t *testing.T) {
	schema := ConfigSchema()
	schemaKeys := make([]string, 0, len(schema))
	seen := map[string]bool{}
	for _, key := range schema {
		if seen[key.Name] {
			t.Errorf("schema lists %q twice", key.Name)
		}
		seen[key.Name] = true
		schemaKeys = append(schemaKeys, key.Name)
		if key.Type == "" {
			t.Errorf("%q has no type", key.Name)
		}
		if key.Default == "" {
			t.Errorf("%q has no default", key.Name)
		}
		if strings.TrimSpace(key.Meaning) == "" {
			t.Errorf("%q has no meaning", key.Name)
		}
	}
	sort.Strings(schemaKeys)

	docKeys := ConfigDocumentationKeys()
	if strings.Join(schemaKeys, ",") != strings.Join(docKeys, ",") {
		t.Errorf("schema keys %v do not match documented keys %v", schemaKeys, docKeys)
	}

	// The struct that writes the file has the same keys (by JSON tag), except
	// the inline documentation block itself.
	typ := reflect.TypeOf(documentedConfig{})
	var structKeys []string
	for i := 0; i < typ.NumField(); i++ {
		tag := typ.Field(i).Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if name == "" || name == "_documentation" {
			continue
		}
		structKeys = append(structKeys, name)
	}
	sort.Strings(structKeys)
	if strings.Join(schemaKeys, ",") != strings.Join(structKeys, ",") {
		t.Errorf("schema keys %v do not match config struct keys %v", schemaKeys, structKeys)
	}
}

// TestInspectConfigFile verifies the inventory that `dingles config --check`
// publishes: present, missing, unknown and legacy keys, and the schema position.
func TestInspectConfigFile(t *testing.T) {
	t.Run("current", func(t *testing.T) {
		current, err := DefaultConfig().DocumentedJSON()
		if err != nil {
			t.Fatal(err)
		}
		inventory, err := InspectConfigFile(".dingles/config.json", current)
		if err != nil {
			t.Fatalf("InspectConfigFile failed: %v", err)
		}
		if inventory.Position != SchemaCurrent {
			t.Errorf("position = %v, want current", inventory.Position)
		}
		if len(inventory.Missing) != 0 || len(inventory.Unknown) != 0 || len(inventory.Legacy) != 0 {
			t.Errorf("a current file has nothing to report: %+v", inventory)
		}
		if !inventory.HasDocBlock {
			t.Error("the documentation block was not noticed")
		}
		if len(inventory.Present) != len(ConfigSchema()) {
			t.Errorf("present = %v, want every schema key", inventory.Present)
		}
	})

	t.Run("legacy", func(t *testing.T) {
		legacy := []byte(`{"mode":"branch","issues_branch":"tickets","auto_sync":true,"future_key":{"nested":true}}`)
		inventory, err := InspectConfigFile(".dingles/config.json", legacy)
		if err != nil {
			t.Fatalf("InspectConfigFile failed: %v", err)
		}
		if inventory.Position != SchemaOlder {
			t.Errorf("position = %v, want older", inventory.Position)
		}
		for _, want := range []string{"mode", "auto_sync"} {
			if !contains(inventory.Legacy, want) {
				t.Errorf("legacy keys %v missing %q", inventory.Legacy, want)
			}
		}
		if !contains(inventory.Unknown, "future_key") {
			t.Errorf("unknown keys %v missing future_key", inventory.Unknown)
		}
		if !contains(inventory.Missing, "schema_version") {
			t.Errorf("missing keys %v should include schema_version", inventory.Missing)
		}
		if inventory.HasDocBlock {
			t.Error("a legacy file has no documentation block")
		}
	})

	t.Run("ahead", func(t *testing.T) {
		ahead := []byte(`{"schema_version":99,"storage_mode":"branch","future":1}`)
		inventory, err := InspectConfigFile(".dingles/config.json", ahead)
		if err != nil {
			t.Fatalf("InspectConfigFile failed: %v", err)
		}
		if inventory.Position != SchemaNewer {
			t.Errorf("position = %v, want newer", inventory.Position)
		}
	})
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// TestUpgradeConfigJSONIsAdditive verifies the migration contract: missing keys
// are added at their effective values, legacy spellings are dropped after
// mapping, documentation is refreshed, and nothing else changes — every existing
// value and every key this build does not know survives byte-for-byte.
func TestUpgradeConfigJSONIsAdditive(t *testing.T) {
	legacy := []byte(`{
  "mode": "branch",
  "issues_branch": "tickets",
  "auto_sync": true,
  "future_key": {"nested": true},
  "_documentation": {"storage_mode": "old text"}
}`)

	upgraded, change, err := UpgradeConfigJSON(legacy)
	if err != nil {
		t.Fatalf("UpgradeConfigJSON failed: %v", err)
	}
	if !change.Changed {
		t.Fatal("a legacy file must be reported as changed")
	}

	var document map[string]json.RawMessage
	if err := json.Unmarshal(upgraded, &document); err != nil {
		t.Fatalf("upgraded file is not valid JSON: %v\n%s", err, upgraded)
	}
	if _, ok := document["mode"]; ok {
		t.Error("legacy mode key survived the migration")
	}
	if _, ok := document["auto_sync"]; ok {
		t.Error("legacy auto_sync key survived the migration")
	}
	if got := string(document["future_key"]); !strings.Contains(got, "nested") {
		t.Errorf("an unknown key was dropped: %s", got)
	}

	var cfg Config
	if err := json.Unmarshal(upgraded, &cfg); err != nil {
		t.Fatalf("upgraded file does not load: %v", err)
	}
	if cfg.SchemaVersion != CurrentSchemaVersion {
		t.Errorf("schema_version = %d, want %d", cfg.SchemaVersion, CurrentSchemaVersion)
	}
	if cfg.StorageMode != ModeBranch {
		t.Errorf("storage_mode = %q, want branch (from the legacy mode key)", cfg.StorageMode)
	}
	if cfg.IssuesBranch != "tickets" {
		t.Errorf("issues_branch = %q, want tickets (preserved)", cfg.IssuesBranch)
	}
	if !cfg.AutoCommit {
		t.Error("auto_sync: true must still map onto auto_commit")
	}
	if cfg.AutoPush {
		t.Error("auto_sync must never start pushing on its own")
	}

	// The documentation block is the current one.
	var docs map[string]string
	if err := json.Unmarshal(document["_documentation"], &docs); err != nil {
		t.Fatalf("documentation block is not valid: %v", err)
	}
	if !reflect.DeepEqual(docs, configDocumentation) {
		t.Error("the documentation block was not refreshed")
	}

	// Idempotent: a second migration changes nothing.
	again, secondChange, err := UpgradeConfigJSON(upgraded)
	if err != nil {
		t.Fatalf("second UpgradeConfigJSON failed: %v", err)
	}
	if secondChange.Changed {
		t.Errorf("migration is not idempotent: %v", secondChange.Summary)
	}
	if string(again) != string(upgraded) {
		t.Errorf("a second migration rewrote the file:\nbefore:\n%s\nafter:\n%s", upgraded, again)
	}
}

// TestUpgradeConfigJSONRefusesNewerSchema verifies a newer file is never
// downgraded: reporting the mismatch and stopping is the only safe answer.
func TestUpgradeConfigJSONRefusesNewerSchema(t *testing.T) {
	data := []byte(`{"schema_version":99,"storage_mode":"branch"}`)
	out, _, err := UpgradeConfigJSON(data)
	if err == nil {
		t.Fatalf("a newer schema must be refused, got %s", out)
	}
	if !strings.Contains(err.Error(), "upgrade dingles") {
		t.Errorf("the error should name the remedy: %v", err)
	}
}

// TestUpgradeConfigJSONKeepsExplicitValues verifies a present key is never
// overwritten by its default: the migration adds, it does not decide.
func TestUpgradeConfigJSONKeepsExplicitValues(t *testing.T) {
	data := []byte(`{"storage_mode":"branch","issues_branch":"tickets","auto_push":true,"auto_fetch":true}`)
	upgraded, _, err := UpgradeConfigJSON(data)
	if err != nil {
		t.Fatalf("UpgradeConfigJSON failed: %v", err)
	}
	var cfg Config
	if err := json.Unmarshal(upgraded, &cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.AutoPush || !cfg.AutoFetch {
		t.Errorf("explicit true values were reset: %+v", cfg)
	}
	if cfg.IssuesBranch != "tickets" {
		t.Errorf("issues_branch was reset to %q", cfg.IssuesBranch)
	}
}
