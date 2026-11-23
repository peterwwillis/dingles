package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The package's job is wiring: parse argv, hand it to internal/commands, map the
// result to an exit status. The command bodies are exercised end to end (every
// e2e test execs this binary, and scripts/cover.sh instruments it), so these
// tests cover the pure wiring that no subprocess test can pin down cheaply:
// argument splitting, alias rewriting, the editor form contract, and generated
// documentation. Without them the package reported 0.0% and a regression in
// these helpers could only be found through a full CLI run.

func TestSplitPositionals(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	var title, count string
	var force bool
	fs.StringVar(&title, "title", "", "title")
	fs.StringVar(&count, "count", "", "count")
	fs.BoolVar(&force, "force", false, "force")

	tests := []struct {
		name     string
		args     []string
		wantPos  []string
		wantRest []string
	}{
		{
			name:     "positionals only",
			args:     []string{"ding-1", "ding-2"},
			wantPos:  []string{"ding-1", "ding-2"},
			wantRest: nil,
		},
		{
			name:     "value flag consumes its value",
			args:     []string{"--title", "some title", "ding-1"},
			wantPos:  []string{"ding-1"},
			wantRest: []string{"--title", "some title"},
		},
		{
			name:     "bool flag consumes nothing",
			args:     []string{"--force", "ding-1"},
			wantPos:  []string{"ding-1"},
			wantRest: []string{"--force"},
		},
		{
			name:     "equals form stays one argument",
			args:     []string{"--title=some title", "ding-1"},
			wantPos:  []string{"ding-1"},
			wantRest: []string{"--title=some title"},
		},
		{
			name:     "single dash is a positional",
			args:     []string{"-"},
			wantPos:  []string{"-"},
			wantRest: nil,
		},
		{
			name:     "unknown flag is passed through for Parse to reject",
			args:     []string{"--nope", "ding-1"},
			wantPos:  []string{"ding-1"},
			wantRest: []string{"--nope"},
		},
		{
			name:     "double dash ends flag parsing",
			args:     []string{"ding-1", "--", "--title"},
			wantPos:  []string{"ding-1"},
			wantRest: []string{"--", "--title"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pos, rest := splitPositionals(fs, test.args)
			if strings.Join(pos, "\x00") != strings.Join(test.wantPos, "\x00") {
				t.Errorf("positionals = %q, want %q", pos, test.wantPos)
			}
			if strings.Join(rest, "\x00") != strings.Join(test.wantRest, "\x00") {
				t.Errorf("flag arguments = %q, want %q", rest, test.wantRest)
			}
		})
	}
}

func TestFlagNeedsValue(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	var s string
	var b bool
	var n int
	fs.StringVar(&s, "string", "", "")
	fs.BoolVar(&b, "bool", false, "")
	fs.IntVar(&n, "int", 0, "")

	for name, want := range map[string]bool{"string": true, "bool": false, "int": true} {
		if got := flagNeedsValue(fs.Lookup(name)); got != want {
			t.Errorf("flagNeedsValue(%s) = %v, want %v", name, got, want)
		}
	}
}

func TestParseStatusFlag(t *testing.T) {
	tests := []struct {
		arg      string
		name     string
		value    string
		hasValue bool
		ok       bool
	}{
		{arg: "--status=closed", name: "--status", value: "closed", hasValue: true, ok: true},
		{arg: "-status=closed", name: "-status", value: "closed", hasValue: true, ok: true},
		{arg: "--status", name: "--status", ok: true},
		{arg: "--statuses", ok: false},
		{arg: "status", ok: false},
		{arg: "--force", ok: false},
	}
	for _, test := range tests {
		name, value, hasValue, ok := parseStatusFlag(test.arg)
		if name != test.name || value != test.value || hasValue != test.hasValue || ok != test.ok {
			t.Errorf("parseStatusFlag(%q) = %q, %q, %v, %v; want %q, %q, %v, %v",
				test.arg, name, value, hasValue, ok, test.name, test.value, test.hasValue, test.ok)
		}
	}
}

// TestAliasUpdateArgs pins the alias rewrite: `dingles close` becomes `dingles
// update` with the status preset, a contradicting --status is refused, and an
// argument that merely looks like the flag is not touched.
func TestAliasUpdateArgs(t *testing.T) {
	t.Run("presets the status", func(t *testing.T) {
		got, err := aliasUpdateArgs([]string{"ding-abc", "--reason", "done"}, "close", "closed")
		if err != nil {
			t.Fatalf("aliasUpdateArgs failed: %v", err)
		}
		if strings.Join(got, " ") != "--status closed ding-abc --reason done" {
			t.Errorf("args = %q, want the alias to put the preset status first", got)
		}
	})

	t.Run("redundant matching status is dropped", func(t *testing.T) {
		got, err := aliasUpdateArgs([]string{"--status", "closed", "ding-abc"}, "close", "closed")
		if err != nil {
			t.Fatalf("aliasUpdateArgs failed: %v", err)
		}
		// The user's redundant --status is dropped, the preset stands alone.
		if strings.Join(got, " ") != "--status closed ding-abc" {
			t.Errorf("args = %q, want the redundant --status removed", got)
		}
	})

	t.Run("contradicting status is refused", func(t *testing.T) {
		_, err := aliasUpdateArgs([]string{"--status=open", "ding-abc"}, "close", "closed")
		if err == nil {
			t.Fatal("a contradicting --status must be refused")
		}
		if !strings.Contains(err.Error(), "dingles update --status open") {
			t.Errorf("the error should name the escape hatch: %v", err)
		}
	})

	t.Run("missing value is refused", func(t *testing.T) {
		if _, err := aliasUpdateArgs([]string{"ding-abc", "--status"}, "close", "closed"); err == nil {
			t.Fatal("a bare --status must be refused")
		}
	})

	t.Run("double dash ends flag handling", func(t *testing.T) {
		got, err := aliasUpdateArgs([]string{"--", "--status"}, "close", "closed")
		if err != nil {
			t.Fatalf("aliasUpdateArgs failed: %v", err)
		}
		if strings.Join(got, " ") != "--status closed -- --status" {
			t.Errorf("args = %q, want everything after -- untouched", got)
		}
	})
}

func TestSplitCSV(t *testing.T) {
	tests := map[string][]string{
		"":              {},
		"   ":           {},
		"a":             {"a"},
		" a , b ,, c ":  {"a", "b", "c"},
		"one,two,three": {"one", "two", "three"},
		"trailing,":     {"trailing"},
		",leading":      {"leading"},
	}
	for input, want := range tests {
		got := splitCSV(input)
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("splitCSV(%q) = %q, want %q", input, got, want)
		}
		if got == nil {
			t.Errorf("splitCSV(%q) returned nil: callers rely on non-nil to mean \"clear\"", input)
		}
	}
}

// TestEditorFormRoundTrip pins the contract between the rendered form and the
// parser that reads it back: every section survives, and an edited body is what
// the parser returns.
func TestEditorFormRoundTrip(t *testing.T) {
	const seed = "abc123"
	form := renderEditorForm("Title", "Description", "bug", "alice", "ding-parent", 2,
		[]string{"ding-a", "ding-b"}, []string{"infra"}, seed)

	sections := parseEditorSections(form, seed)
	want := map[string]string{
		"title":       "Title",
		"type":        "bug",
		"priority":    "2",
		"assignee":    "alice",
		"parent":      "ding-parent",
		"depends_on":  "ding-a, ding-b",
		"tags":        "infra",
		"description": "Description",
		"comment":     "",
	}
	for name, value := range want {
		if got, ok := sections[name]; !ok || got != value {
			t.Errorf("section %q = %q (present %v), want %q", name, got, ok, value)
		}
	}

	// Clearing a body keeps the section present and empty, which is how the
	// CLI distinguishes "clear" from "unchanged".
	cleared := strings.Replace(form, "Description", "", 1)
	if got := parseEditorSections(cleared, seed)["description"]; got != "" {
		t.Errorf("a cleared section should parse as empty, got %q", got)
	}

	// A form from a different session is not mistaken for this one, so a stale
	// editor buffer cannot silently rewrite an issue.
	if got := parseEditorSections(form, "otherseed"); len(got) != 0 {
		t.Errorf("sections from a foreign seed were accepted: %v", got)
	}

	// Text before the first marker is commentary, not content.
	preamble := "# notes\n" + form
	if got := parseEditorSections(preamble, seed)["title"]; got != "Title" {
		t.Errorf("preamble changed the title: %q", got)
	}
}

func TestIsGeneratedHook(t *testing.T) {
	generated := []string{
		"#!/bin/bash\n# generated by dingles: \"dingles init\" refreshes this copy\n",
		"#!/bin/bash\n# pre-commit hook for dingles.\n",
	}
	for _, content := range generated {
		if !isGeneratedHook(content) {
			t.Errorf("a generated hook was not recognised:\n%s", content)
		}
	}
	if isGeneratedHook("#!/bin/bash\n# my own hook\n") {
		t.Error("a hand-written hook must not be overwritten by init")
	}
}

func TestEnsureGitignoreEntries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".gitignore")

	if err := ensureGitignoreEntries(path, ".dingles/issues", ".dingles/state.json"); err != nil {
		t.Fatalf("ensureGitignoreEntries failed: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("init should create .gitignore: %v", err)
	}
	for _, want := range []string{".dingles/issues", ".dingles/state.json"} {
		if !strings.Contains(string(data), want) {
			t.Errorf(".gitignore is missing %q:\n%s", want, data)
		}
	}

	// Idempotent: a second call adds nothing.
	before := string(data)
	if err := ensureGitignoreEntries(path, ".dingles/issues"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != before {
		t.Errorf("a second call rewrote .gitignore:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	// Existing user content survives.
	userPath := filepath.Join(dir, "user.gitignore")
	if err := os.WriteFile(userPath, []byte("node_modules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureGitignoreEntries(userPath, ".dingles/issues"); err != nil {
		t.Fatal(err)
	}
	user, err := os.ReadFile(userPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(user), "node_modules") || !strings.Contains(string(user), ".dingles/issues") {
		t.Errorf("user content was lost:\n%s", user)
	}
}

// TestGeneratedDocsNameRealCommands is the cheap guard that the generated
// documentation does not advertise a command this binary does not have. The
// parser-backed version runs the real CLI over every example
// (e2e/agents_template_test.go); this one pins the forms that broke in the
// incident and only needs the generator.
func TestGeneratedDocsNameRealCommands(t *testing.T) {
	readme := getDingablesReadme("v0.0.0-test")
	for _, want := range []string{
		"dingles ready",
		"dingles create",
		"dingles tree",
		"dingles sync",
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("generated README does not document %q", want)
		}
	}
	if strings.Contains(readme, "`dingles children") {
		t.Error("generated README documents a `children` command this binary does not have")
	}
	if !strings.Contains(readme, "Generated by dingles v0.0.0-test") {
		t.Error("generated README is not stamped with the generating version")
	}
	if !strings.Contains(readme, "Installed CLI help is authoritative") {
		t.Error("generated README must defer to the installed CLI's help")
	}

	agents := getAgentsTemplate()
	if !strings.Contains(agents, "BEGIN DINGLES INTEGRATION") || !strings.Contains(agents, "END DINGLES INTEGRATION") {
		t.Error("the managed AGENTS.md block needs both markers to be idempotent")
	}
	if !strings.Contains(agents, ".dingles/README.md") {
		t.Error("the AGENTS.md block should point agents at the generated README")
	}
}
