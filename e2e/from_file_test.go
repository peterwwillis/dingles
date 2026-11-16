package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2E_FromFile verifies the --from-file option for long text
// fields (ding-575cba86). Agents pass multi-paragraph text that breaks shell
// quoting and argument-length limits, so every long field must be readable
// from a file — and from stdin via "-" — without mangling the content.
func TestDinglesE2E_FromFile(t *testing.T) {
	projectRoot := findProjectRoot(t)
	tmpDir := t.TempDir()

	dinglesBin := filepath.Join(tmpDir, "dingles")
	buildCmd := exec.Command("go", "build", "-o", dinglesBin, "./cmd/dingles")
	buildCmd.Dir = projectRoot
	if buildOut, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("Build failed: %v\n%s", err, buildOut)
	}

	type result struct {
		out  string
		code int
	}
	runWithStdin := func(stdin string, args ...string) result {
		cmd := exec.Command(dinglesBin, args...)
		cmd.Dir = tmpDir
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
		}
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			ee, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatalf("failed to run dingles %v: %v", args, err)
			}
			code = ee.ExitCode()
		}
		return result{out: string(out), code: code}
	}
	run := func(args ...string) result {
		return runWithStdin("", args...)
	}
	runGit := func(args ...string) string {
		args = append([]string{"git"}, args...)
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = tmpDir
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	runGit("init")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "Test")
	runGit("commit", "--allow-empty", "-m", "Initial")

	if r := run("init"); r.code != 0 {
		t.Fatalf("init failed: %s", r.out)
	}

	createID := func(title string) string {
		out := run("create", title).out
		id := extractCreateID(t, out)
		if id == "" {
			t.Fatalf("failed to extract ID from: %s", out)
		}
		return id
	}
	showIssue := func(id string) map[string]any {
		out := run("show", "--format", "json", id).out
		var issues []map[string]any
		if err := json.Unmarshal([]byte(out), &issues); err != nil {
			t.Fatalf("failed to parse show JSON for %s: %v\n%s", id, err, out)
		}
		if len(issues) != 1 {
			t.Fatalf("expected exactly one issue, got %d", len(issues))
		}
		return issues[0]
	}
	writeFile := func(name, content string) string {
		path := filepath.Join(tmpDir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	issueCount := func() int {
		var issues []map[string]any
		if err := json.Unmarshal([]byte(run("list", "--all", "--format", "json").out), &issues); err != nil {
			t.Fatalf("failed to parse list JSON: %v", err)
		}
		return len(issues)
	}

	// Shell-hostile text: quotes, $, backticks, backslashes, apostrophes and
	// multiple paragraphs are exactly what breaks inline arguments.
	hostile := "First paragraph with 'single' and \"double\" quotes.\n" +
		"Second paragraph: $HOME, $(whoami), `id`, and a \\ backslash.\n" +
		"Third paragraph with a trailing blank line below.\n"

	t.Run("CreateDescriptionFromFile", func(t *testing.T) {
		path := writeFile("description.md", hostile)
		r := run("create", "--from-file", path, "Long description from file")
		if r.code != 0 {
			t.Fatalf("create --from-file failed: %s", r.out)
		}
		id := extractCreateID(t, r.out)
		got, _ := showIssue(id)["description"].(string)
		want := strings.TrimRight(hostile, "\r\n")
		if got != want {
			t.Errorf("description mangled.\nwant: %q\ngot:  %q", want, got)
		}
	})

	t.Run("CreateDescriptionFromStdin", func(t *testing.T) {
		r := runWithStdin(hostile, "create", "--from-file", "-", "Long description from stdin")
		if r.code != 0 {
			t.Fatalf("create --from-file - failed: %s", r.out)
		}
		id := extractCreateID(t, r.out)
		got, _ := showIssue(id)["description"].(string)
		want := strings.TrimRight(hostile, "\r\n")
		if got != want {
			t.Errorf("stdin description mangled.\nwant: %q\ngot:  %q", want, got)
		}
	})

	t.Run("CreateMissingFileIsFatal", func(t *testing.T) {
		before := issueCount()
		r := run("create", "--from-file", filepath.Join(tmpDir, "does-not-exist.md"), "Missing file issue")
		if r.code == 0 {
			t.Fatalf("missing --from-file must be fatal: %s", r.out)
		}
		if !strings.Contains(r.out, "--from-file") {
			t.Errorf("error should name --from-file: %s", r.out)
		}
		if after := issueCount(); after != before {
			t.Errorf("issue created despite unreadable file (before=%d, after=%d)", before, after)
		}
	})

	t.Run("CreateDescriptionAndFileMutuallyExclusive", func(t *testing.T) {
		path := writeFile("mutual.md", "from file")
		before := issueCount()
		r := run("create", "--description", "inline", "--from-file", path, "Exclusive issue")
		if r.code == 0 {
			t.Fatalf("--description with --from-file must be fatal: %s", r.out)
		}
		if !strings.Contains(r.out, "mutually exclusive") {
			t.Errorf("error should explain the conflict: %s", r.out)
		}
		if after := issueCount(); after != before {
			t.Errorf("issue created despite conflicting flags (before=%d, after=%d)", before, after)
		}
	})

	t.Run("UpdateDescriptionFromFile", func(t *testing.T) {
		id := createID("Update description from file")
		path := writeFile("updated.md", hostile)
		if r := run("update", "--from-file", path, id); r.code != 0 {
			t.Fatalf("update --from-file failed: %s", r.out)
		}
		got, _ := showIssue(id)["description"].(string)
		want := strings.TrimRight(hostile, "\r\n")
		if got != want {
			t.Errorf("description mangled.\nwant: %q\ngot:  %q", want, got)
		}
	})

	t.Run("UpdateDescriptionAndFileMutuallyExclusive", func(t *testing.T) {
		id := createID("Update exclusive")
		path := writeFile("exclusive.md", "from file")
		r := run("update", "--description", "inline", "--from-file", path, id)
		if r.code == 0 {
			t.Fatalf("--description with --from-file must be fatal: %s", r.out)
		}
		if desc, _ := showIssue(id)["description"].(string); desc != "" {
			t.Errorf("description applied despite conflicting flags: %q", desc)
		}
	})

	t.Run("UpdateCommentFileFromStdin", func(t *testing.T) {
		id := createID("Update comment from stdin")
		r := runWithStdin("comment piped on stdin\n", "update", "--comment-file", "-", id)
		if r.code != 0 {
			t.Fatalf("update --comment-file - failed: %s", r.out)
		}
		comments, _ := showIssue(id)["comments"].([]any)
		if len(comments) != 1 {
			t.Fatalf("expected one comment, got %d", len(comments))
		}
		body, _ := comments[0].(map[string]any)["body"].(string)
		if body != "comment piped on stdin" {
			t.Errorf("stdin comment mangled: %q", body)
		}
	})

	t.Run("CloseAliasFromFileSetsDescription", func(t *testing.T) {
		// close is an alias of update (decision 10), so --from-file keeps
		// update's meaning: the description, not the close reason.
		id := createID("Close alias from file")
		path := writeFile("reason.md", "Superseded by ding-deadbeef\nsee \"new\" design $plan")
		if r := run("close", "--from-file", path, id); r.code != 0 {
			t.Fatalf("close --from-file failed: %s", r.out)
		}
		issue := showIssue(id)
		if status, _ := issue["status"].(string); status != "closed" {
			t.Fatalf("issue not closed: %v", status)
		}
		want := "Superseded by ding-deadbeef\nsee \"new\" design $plan"
		if got, _ := issue["description"].(string); got != want {
			t.Errorf("description from file mangled.\nwant: %q\ngot:  %q", want, got)
		}
	})

	t.Run("CloseAliasTakesUpdateFlags", func(t *testing.T) {
		// The alias accepts update's flags together: a reason and a description
		// from a file are different fields, not conflicts.
		id := createID("Close alias both")
		path := writeFile("close-both.md", "recorded body")
		r := run("close", "--reason", "inline", "--from-file", path, id)
		if r.code != 0 {
			t.Fatalf("close --reason with --from-file must succeed: %s", r.out)
		}
		issue := showIssue(id)
		if got, _ := issue["closed_reason"].(string); got != "inline" {
			t.Errorf("closed_reason = %q, want inline", got)
		}
		if got, _ := issue["description"].(string); got != "recorded body" {
			t.Errorf("description = %q, want %q", got, "recorded body")
		}
	})

	t.Run("ClaimCommentFromFile", func(t *testing.T) {
		id := createID("Claim comment from file")
		path := writeFile("claim.md", "Plan: \"step 1\", then $step2")
		if r := run("claim", "--from-file", path, id); r.code != 0 {
			t.Fatalf("claim --from-file failed: %s", r.out)
		}
		issue := showIssue(id)
		if status, _ := issue["status"].(string); status != "in_progress" {
			t.Fatalf("issue not claimed: %v", status)
		}
		comments, _ := issue["comments"].([]any)
		if len(comments) != 1 {
			t.Fatalf("expected one comment, got %d", len(comments))
		}
		body, _ := comments[0].(map[string]any)["body"].(string)
		if body != "Plan: \"step 1\", then $step2" {
			t.Errorf("claim comment mangled: %q", body)
		}
	})
}
