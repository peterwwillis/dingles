package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeConfig replaces the repository's config.json with data, as a hand edit or
// an older dingles would have left it.
func (r *storageRepo) writeRawConfig(data string) {
	r.t.Helper()
	if err := os.WriteFile(r.configPath(), []byte(data), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *storageRepo) rawConfig() string {
	r.t.Helper()
	data, err := os.ReadFile(r.configPath())
	if err != nil {
		r.t.Fatalf("failed to read config: %v", err)
	}
	return string(data)
}

// legacyConfig is a pre-2.1 file carrying one key this build does not know, so
// every migration assertion can check it survived.
const legacyConfig = `{
  "mode": "branch",
  "issues_branch": "issues",
  "auto_sync": true,
  "future_key": {"nested": true}
}`

// TestDinglesE2E_ConfigSchemaAndCheck verifies the two questions `dingles config`
// answers: what this build writes, and how the repository's file compares with
// it. Without this, the `legacy-config` repair advice pointed at no description
// of the target format.
func TestDinglesE2E_ConfigSchemaAndCheck(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	schema := r.mustRun("config", "--schema")
	for _, key := range []string{
		"schema_version", "storage_mode", "issues_branch", "auto_commit",
		"auto_fetch", "auto_push", "allow_dangling_refs", "disable_audit_log",
		"fail_on_newer_schema",
	} {
		if !strings.Contains(schema, key) {
			t.Errorf("schema does not document %q:\n%s", key, schema)
		}
	}
	for _, want := range []string{"allowed: current, branch", "default 2"} {
		if !strings.Contains(schema, want) {
			t.Errorf("schema is missing %q:\n%s", want, schema)
		}
	}

	// The JSON form is machine-readable and carries the same keys.
	res := r.run("config", "--schema", "--format", "json")
	if res.code != 0 {
		t.Fatalf("config --schema --format json failed: %s", res.out)
	}
	var schemaDoc struct {
		Keys []struct {
			Name    string `json:"name"`
			Type    string `json:"type"`
			Default string `json:"default"`
			Meaning string `json:"meaning"`
		} `json:"keys"`
	}
	if err := json.Unmarshal([]byte(res.out), &schemaDoc); err != nil {
		t.Fatalf("schema JSON is invalid: %v\n%s", err, res.out)
	}
	if len(schemaDoc.Keys) != 9 {
		t.Errorf("schema has %d keys, want 9", len(schemaDoc.Keys))
	}

	// A current file matches.
	check := r.mustRun("config", "--check")
	if !strings.Contains(check, "matches the format this build writes") {
		t.Errorf("a current config was reported as mismatched:\n%s", check)
	}

	// A legacy file with an unknown key is reported key by key.
	r.writeRawConfig(legacyConfig)
	check = r.mustRun("config", "--check")
	for _, want := range []string{
		"missing:", "schema_version", "legacy:", "mode", "auto_sync",
		"unknown:", "future_key", "dingles doctor --upgrade --fix",
	} {
		if !strings.Contains(check, want) {
			t.Errorf("config --check is missing %q:\n%s", want, check)
		}
	}
}

// TestDinglesE2E_DoctorUpgrade verifies the explicit migration: a plan that
// changes nothing, an additive apply that preserves unknown keys and effective
// values, a backup of the previous file, and idempotency.
func TestDinglesE2E_DoctorUpgrade(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")
	r.writeRawConfig(legacyConfig)

	before := r.rawConfig()

	plan := r.mustRun("doctor", "--upgrade")
	if !strings.Contains(plan, "Upgrade plan") || !strings.Contains(plan, "+schema_version") {
		t.Fatalf("upgrade plan does not describe the migration:\n%s", plan)
	}
	if !strings.Contains(plan, "-mode") || !strings.Contains(plan, "-auto_sync") {
		t.Errorf("upgrade plan does not name the legacy keys it drops:\n%s", plan)
	}
	if got := r.rawConfig(); got != before {
		t.Fatalf("a plan rewrote the config:\nbefore:\n%s\nafter:\n%s", before, got)
	}

	applied := r.mustRun("doctor", "--upgrade", "--fix")
	if !strings.Contains(applied, "Upgraded") {
		t.Fatalf("apply did not report what it did:\n%s", applied)
	}

	cfg := r.readConfig()
	if cfg["schema_version"] != float64(2) {
		t.Errorf("schema_version = %v, want 2", cfg["schema_version"])
	}
	if _, ok := cfg["mode"]; ok {
		t.Error("legacy mode key survived")
	}
	if _, ok := cfg["auto_sync"]; ok {
		t.Error("legacy auto_sync key survived")
	}
	if cfg["auto_commit"] != true {
		t.Errorf("auto_sync: true should still map onto auto_commit, got %v", cfg["auto_commit"])
	}
	if cfg["auto_push"] != false {
		t.Errorf("auto_sync must never start pushing, got auto_push=%v", cfg["auto_push"])
	}
	if _, ok := cfg["future_key"]; !ok {
		t.Error("an unknown key was dropped by the migration")
	}
	if _, ok := cfg["_documentation"]; !ok {
		t.Error("the documentation block is missing after the migration")
	}

	backup, err := os.ReadFile(r.configPath() + ".bak")
	if err != nil {
		t.Fatalf("the previous config was not kept: %v", err)
	}
	if string(backup) != before {
		t.Errorf("the backup is not the previous file:\nwant:\n%s\ngot:\n%s", before, backup)
	}

	// Idempotent: a second run has nothing to do.
	again := r.mustRun("doctor", "--upgrade")
	if !strings.Contains(again, "Already current") {
		t.Errorf("a second upgrade should be a no-op:\n%s", again)
	}
	if got := r.rawConfig(); got == "" {
		t.Fatal("config disappeared")
	}
}

// TestDinglesE2E_DoctorUpgradeSkipsEditedDocs verifies that only generated
// documentation is regenerated: a hand-edited README is reported and left alone,
// because there is no way to tell an edit from an old template otherwise.
func TestDinglesE2E_DoctorUpgradeSkipsEditedDocs(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch", "--agents")

	readmePath := filepath.Join(r.dir, ".dingles", "README.md")
	edited := "# My own notes\n\nDo not overwrite this.\n"
	if err := os.WriteFile(readmePath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	out := r.mustRun("doctor", "--upgrade", "--fix")
	if !strings.Contains(out, "no version stamp") {
		t.Errorf("an edited README should be reported as skipped:\n%s", out)
	}
	data, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != edited {
		t.Errorf("doctor --upgrade overwrote a hand-edited README:\n%s", data)
	}
}

// TestDinglesE2E_DoctorUpgradeRefusesNewerSchema verifies a file written by a
// newer dingles is never downgraded, and that nothing is written when it is
// refused.
func TestDinglesE2E_DoctorUpgradeRefusesNewerSchema(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	ahead := `{"schema_version": 99, "storage_mode": "branch", "future_key": true}`
	r.writeRawConfig(ahead)

	res := r.run("doctor", "--upgrade", "--fix")
	if res.code == 0 {
		t.Fatalf("a newer schema must be refused:\n%s", res.out)
	}
	if !strings.Contains(res.out, "upgrade dingles") {
		t.Errorf("the refusal should name the remedy:\n%s", res.out)
	}
	if got := r.rawConfig(); got != ahead {
		t.Errorf("the refusal still rewrote the file:\n%s", got)
	}
}
