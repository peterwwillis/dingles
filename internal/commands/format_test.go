package commands

import (
	"strings"
	"testing"

	"peterw.io/dingles/internal/types"
)

func TestParseFormat(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "empty means table", value: "", want: FormatTable},
		{name: "table", value: "table", want: FormatTable},
		{name: "json", value: "json", want: FormatJSON},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseFormat(tt.value)
			if err != nil {
				t.Fatalf("parseFormat(%q) returned %v", tt.value, err)
			}
			if got != tt.want {
				t.Errorf("parseFormat(%q) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestParseFormatRejectsUnknown(t *testing.T) {
	for _, value := range []string{"yaml", "JSON", "table,json", " ", "csv"} {
		t.Run(value, func(t *testing.T) {
			got, err := parseFormat(value)
			if err == nil {
				t.Fatalf("parseFormat(%q) = %q, want an error", value, got)
			}
			for _, want := range []string{"unknown format", "table", "json"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error should mention %q: %v", want, err)
				}
			}
		})
	}
}

// TestCLI_RejectsUnknownFormat verifies decision 16: every command that takes
// --format fails on an unknown value instead of rendering a table. A CI script
// asking for json must never be handed a table it parses as empty output.
func TestCLI_RejectsUnknownFormat(t *testing.T) {
	cli := newTestCLI(t)
	issue, err := cli.Create("Formatted", "", string(types.TypeTask), "", "", 1, nil, nil, false, false)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}

	tests := []struct {
		name string
		run  func() error
	}{
		{name: "list", run: func() error { return cli.List("", "", "yaml", false) }},
		{name: "show", run: func() error { return cli.Show(issue.ID, "yaml") }},
		{name: "ready", run: func() error { return cli.Ready("yaml", "") }},
		{name: "status", run: func() error { return cli.Status("yaml", false) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var err error
			out := captureStdout(func() { err = tt.run() })
			if err == nil || !strings.Contains(err.Error(), "unknown format") {
				t.Errorf("%s: expected an unknown-format error, got %v", tt.name, err)
			}
			if out != "" {
				t.Errorf("%s: a rejected format must not render anything, got:\n%s", tt.name, out)
			}
		})
	}
}

// TestCLI_ReadyRejectsUnknownFormatBeforeCounting pins the ordering: even with
// nothing ready, a bad --format must fail rather than print "No ready issues".
func TestCLI_ReadyRejectsUnknownFormatBeforeCounting(t *testing.T) {
	cli := newTestCLI(t)

	var err error
	out := captureStdout(func() { err = cli.Ready("yaml", "") })
	if err == nil {
		t.Fatal("expected an unknown-format error on an empty ready list")
	}
	if strings.Contains(out, "No ready issues") {
		t.Errorf("a rejected format must not report readiness, got:\n%s", out)
	}
}
