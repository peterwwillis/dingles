package types

import (
	"encoding/json"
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
	for _, key := range []string{"storage_mode", "issues_branch", "auto_commit", "auto_fetch", "auto_push"} {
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
