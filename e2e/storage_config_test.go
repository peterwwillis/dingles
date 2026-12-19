package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// storageRepo is a throwaway git repository with dingles initialized, used by
// the storage-mode tests.
type storageRepo struct {
	t   *testing.T
	dir string
	bin string
	// env holds extra KEY=VALUE entries for every command the tests run, so a
	// test can supply an EDITOR or a loader without leaving the repo.
	env []string
}

func buildDingles(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "dingles")
	cmd := exec.Command("go", dinglesBuildArgs(bin)...)
	cmd.Dir = findProjectRoot(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, out)
	}
	return bin
}

// newStorageRepo creates a repository with one commit and returns a handle.
// The dingles binary is built next to the repository, so it never shows up as
// an untracked file.
func newStorageRepo(t *testing.T) *storageRepo {
	t.Helper()
	return newStorageRepoWithBinary(t, "")
}

// newStorageRepoWithBinary is newStorageRepo with an already-built binary, so a
// suite of subtests pays for one build instead of one per repository. An empty
// bin builds one next to the repository.
func newStorageRepoWithBinary(t *testing.T, bin string) *storageRepo {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if bin == "" {
		bin = buildDingles(t, base)
	}
	r := &storageRepo{t: t, dir: dir, bin: bin}

	r.git("init", "-b", "main")
	r.git("config", "user.email", "test@test.com")
	r.git("config", "user.name", "Test")
	r.git("commit", "--allow-empty", "-m", "Initial")
	return r
}

// git runs git in the repository and returns its combined output.
func (r *storageRepo) git(args ...string) string {
	r.t.Helper()
	return string(mustCommand(r.t, "git", append([]string{"-C", r.dir}, args...)...))
}

func (r *storageRepo) mustGit(args ...string) string {
	r.t.Helper()
	return r.git(args...)
}

type storageResult struct {
	out  string
	code int
}

func (r *storageRepo) run(args ...string) storageResult {
	r.t.Helper()
	return r.runIn(r.dir, "", args...)
}

func (r *storageRepo) runIn(dir, stdin string, args ...string) storageResult {
	r.t.Helper()
	cmd := exec.Command(r.bin, args...)
	cmd.Dir = dir
	if len(r.env) > 0 {
		cmd.Env = append(os.Environ(), r.env...)
	}
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			r.t.Fatalf("failed to run dingles %v: %v", args, err)
		}
		code = ee.ExitCode()
	}
	return storageResult{out: string(out), code: code}
}

func (r *storageRepo) mustRun(args ...string) string {
	r.t.Helper()
	res := r.run(args...)
	if res.code != 0 {
		r.t.Fatalf("dingles %v failed: %s", args, res.out)
	}
	return res.out
}

func (r *storageRepo) configPath() string {
	return filepath.Join(r.dir, ".dingles", "config.json")
}

func (r *storageRepo) readConfig() map[string]any {
	r.t.Helper()
	data, err := os.ReadFile(r.configPath())
	if err != nil {
		r.t.Fatalf("failed to read config: %v", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		r.t.Fatalf("config is not valid JSON: %v\n%s", err, data)
	}
	return cfg
}

func (r *storageRepo) writeConfig(cfg map[string]any) {
	r.t.Helper()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(r.configPath(), data, 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// setConfigValue rewrites the config file, forcing a documented-config round
// trip through the map so the docs block is preserved.
func (r *storageRepo) setConfigValue(key string, value any) {
	r.t.Helper()
	cfg := r.readConfig()
	cfg[key] = value
	r.writeConfig(cfg)
}

func (r *storageRepo) status() string {
	return strings.TrimSpace(r.git("status", "--porcelain"))
}

func (r *storageRepo) currentBranch() string {
	return strings.TrimSpace(r.git("rev-parse", "--abbrev-ref", "HEAD"))
}

// tryGit runs git and returns its output even when the command fails, for
// queries where "missing" is an expected answer.
func (r *storageRepo) tryGit(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	out, _ := cmd.CombinedOutput()
	return string(out)
}

func (r *storageRepo) branchTip(branch string) string {
	return strings.TrimSpace(r.tryGit("rev-parse", "--verify", "--quiet", "refs/heads/"+branch))
}

// commitInit commits the files init created (config, hooks, .gitignore) so
// clones start with a working dingles setup.
func (r *storageRepo) commitInit() {
	r.t.Helper()
	r.mustGit("add", "-A")
	r.mustGit("commit", "-m", "dingles init")
}

// addBareOrigin creates a bare repository, wires it up as origin and pushes
// main.
func (r *storageRepo) addBareOrigin() string {
	r.t.Helper()
	origin := filepath.Join(filepath.Dir(r.dir), "origin.git")
	mustCommand(r.t, "git", "init", "--bare", "-b", "main", origin)
	r.mustGit("remote", "add", "origin", origin)
	r.mustGit("push", "-u", "origin", "main")
	return origin
}

func (r *storageRepo) clone(origin string) string {
	r.t.Helper()
	cloneDir := filepath.Join(filepath.Dir(r.dir), "clone")
	if out, err := exec.Command("git", "clone", origin, cloneDir).CombinedOutput(); err != nil {
		r.t.Fatalf("clone failed: %v\n%s", err, out)
	}
	mustCommand(r.t, "git", "-C", cloneDir, "config", "user.email", "test@test.com")
	mustCommand(r.t, "git", "-C", cloneDir, "config", "user.name", "Test")
	return cloneDir
}

// TestDinglesE2E_InitWritesDocumentedConfig verifies the config file created by
// init is machine-readable *and* documents every option with its alternatives
// (ding-39d77a20).
func TestDinglesE2E_InitWritesDocumentedConfig(t *testing.T) {
	r := newStorageRepo(t)

	out := r.mustRun("init")
	if !strings.Contains(out, "Initialized dingles") {
		t.Fatalf("init output missing confirmation: %s", out)
	}
	if !strings.Contains(out, "Storage: current") {
		t.Errorf("init should report the storage mode: %s", out)
	}

	cfg := r.readConfig()
	if got := cfg["storage_mode"]; got != "current" {
		t.Errorf("default storage_mode = %v, want current", got)
	}
	if got := cfg["issues_branch"]; got != "issues" {
		t.Errorf("default issues_branch = %v, want issues", got)
	}
	for _, key := range []string{"auto_commit", "auto_fetch", "auto_push"} {
		if got, ok := cfg[key]; !ok || got != false {
			t.Errorf("%s = %v (present=%v), want false by default", key, got, ok)
		}
	}

	docs, ok := cfg["_documentation"].(map[string]any)
	if !ok {
		t.Fatalf("config should document its options: %v", cfg)
	}
	for _, key := range []string{"schema_version", "storage_mode", "issues_branch", "auto_commit", "auto_fetch", "auto_push"} {
		text, _ := docs[key].(string)
		if strings.TrimSpace(text) == "" {
			t.Errorf("option %q has no documentation entry", key)
		}
	}
	if got := cfg["schema_version"]; got != float64(2) {
		t.Errorf("schema_version = %v, want 2", got)
	}
	if text, _ := docs["storage_mode"].(string); !strings.Contains(text, "current") || !strings.Contains(text, "branch") {
		t.Errorf("storage_mode documentation should name both modes: %q", text)
	}
}

// TestDinglesE2E_InitIdempotentKeepsConfig verifies re-running init does not
// reset user configuration, and that --mode switches the mode on request.
func TestDinglesE2E_InitIdempotentKeepsConfig(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init")

	r.setConfigValue("auto_commit", true)
	r.setConfigValue("issues_branch", "tickets")

	r.mustRun("init")
	after := r.readConfig()
	if after["auto_commit"] != true || after["issues_branch"] != "tickets" {
		t.Errorf("init reset user configuration: %v", after)
	}

	r.mustRun("init", "--mode", "branch")
	switched := r.readConfig()
	if switched["storage_mode"] != "branch" {
		t.Errorf("--mode branch did not switch storage mode: %v", switched)
	}
	if switched["issues_branch"] != "tickets" {
		t.Errorf("--mode should keep the configured branch name: %v", switched)
	}
	if r.branchTip("tickets") == "" {
		t.Errorf("init --mode branch did not create the configured storage branch")
	}
}

// TestDinglesE2E_LegacyConfigStillWorks verifies a pre-2.1 config file keeps
// working: "mode" selects the storage mode and "auto_sync" maps onto
// auto_commit.
func TestDinglesE2E_LegacyConfigStillWorks(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init")

	// Overwrite with the old schema.
	legacy := `{"mode":"branch","issues_branch":"issues","auto_sync":false}`
	if err := os.WriteFile(r.configPath(), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	out := r.mustRun("create", "Legacy config issue")
	if !strings.Contains(out, "Created issue") {
		t.Fatalf("create failed with legacy config: %s", out)
	}

	// Branch storage writes JSON files and leaves the event log alone.
	var issueFiles int
	filepath.Walk(filepath.Join(r.dir, ".dingles", "issues"), func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(path, ".json") {
			issueFiles++
		}
		return nil
	})
	if issueFiles == 0 {
		t.Errorf("legacy branch mode did not store issue files")
	}
	if events, err := os.ReadFile(filepath.Join(r.dir, ".dingles", "events.jsonl")); err == nil && len(events) > 0 {
		t.Errorf("legacy branch mode wrote the current-mode event log: %s", events)
	}

	// auto_sync=true (legacy) means automatic commits on the storage branch.
	if err := os.WriteFile(r.configPath(), []byte(`{"mode":"branch","issues_branch":"issues","auto_sync":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	before := r.branchTip("issues")
	r.mustRun("create", "Legacy auto sync issue")
	after := r.branchTip("issues")
	if before == after {
		t.Errorf("auto_sync=true did not commit to the storage branch:\n%s", r.git("log", "--oneline", "issues"))
	}
}

// TestDinglesE2E_InvalidModeIsRejected verifies a bad mode is a clear failure
// instead of a silent fallback.
func TestDinglesE2E_InvalidModeIsRejected(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init")

	if err := os.WriteFile(r.configPath(), []byte(`{"storage_mode":"sqlite"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	res := r.run("list")
	if res.code == 0 {
		t.Fatalf("invalid storage mode must fail: %s", res.out)
	}
	if !strings.Contains(res.out, "invalid storage mode") {
		t.Errorf("error should name the problem: %s", res.out)
	}

	res = r.run("init", "--mode", "sqlite")
	if res.code == 0 || !strings.Contains(res.out, "invalid storage mode") {
		t.Errorf("init --mode sqlite should fail with an explanation: code=%d out=%s", res.code, res.out)
	}

	// jsonl remains an alias for current.
	r.mustRun("init", "--mode", "jsonl")
	if got := r.readConfig()["storage_mode"]; got != "current" {
		t.Errorf("--mode jsonl should normalise to current, got %v", got)
	}
}

// TestDinglesE2E_BranchModeIsolation verifies the dedicated storage branch is
// issues-only and that the working branch never sees issue files
// (ding-39d77a20).
func TestDinglesE2E_BranchModeIsolation(t *testing.T) {
	r := newStorageRepo(t)

	r.mustRun("init", "--mode", "branch")

	// This test is about what *not* committing looks like, so turn off the
	// branch-mode default explicitly: a new branch-mode repository commits
	// issue changes, because the working copy is a gitignored cache.
	r.setConfigValue("auto_commit", false)

	gitignore, err := os.ReadFile(filepath.Join(r.dir, ".gitignore"))
	if err != nil {
		t.Fatalf("init should create .gitignore: %v", err)
	}
	if !strings.Contains(string(gitignore), ".dingles/issues") || !strings.Contains(string(gitignore), ".dingles/state.json") {
		t.Errorf(".gitignore should ignore the issue working copy: %s", gitignore)
	}
	if got := r.currentBranch(); got != "main" {
		t.Errorf("init switched the working branch to %q", got)
	}

	// The storage branch starts as an issues-only orphan branch.
	if tree := strings.TrimSpace(r.git("ls-tree", "-r", "--name-only", "issues")); tree != "" {
		t.Errorf("fresh storage branch should be empty, got:\n%s", tree)
	}

	r.commitInit()
	initTip := r.branchTip("issues")

	createOut := r.mustRun("create", "Uncommitted issue")
	if got := r.status(); got != "" {
		t.Errorf("working tree should stay clean (issues are gitignored): %s", got)
	}
	if tip := r.branchTip("issues"); tip != initTip {
		t.Errorf("issue was committed without --commit")
	}

	createOut = r.mustRun("create", "--commit", "Committed issue")
	id := extractCreateID(t, createOut)
	if id == "" {
		t.Fatalf("could not read the issue id from: %s", createOut)
	}

	if got := r.status(); got != "" {
		t.Errorf("working tree dirty after --commit in branch mode: %s", got)
	}
	if got := r.currentBranch(); got != "main" {
		t.Errorf("working branch changed to %q", got)
	}

	tree := r.git("ls-tree", "-r", "--name-only", "issues")
	if !strings.Contains(tree, id+".json") {
		t.Errorf("issue file missing from the storage branch:\n%s", tree)
	}
	for _, line := range strings.Split(strings.TrimSpace(tree), "\n") {
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, ".dingles/issues/") {
			t.Errorf("storage branch contains a non-issue file: %s", line)
		}
	}

	// The code branch must not have gained issue files.
	if codeTree := r.git("ls-tree", "-r", "--name-only", "main"); strings.Contains(codeTree, ".dingles/issues/") {
		t.Errorf("code branch tracks issue files:\n%s", codeTree)
	}

	// Reading works from the working copy, which came from the branch.
	listOut := r.mustRun("list")
	if !strings.Contains(listOut, "Committed issue") {
		t.Errorf("issue not listed after committing it to the storage branch: %s", listOut)
	}
}

// TestDinglesE2E_BranchModeFreshClone verifies a clone picks up the issues from
// the storage branch without any manual checkout and without network access
// (ding-39d77a20).
func TestDinglesE2E_BranchModeFreshClone(t *testing.T) {
	r := newStorageRepo(t)
	origin := r.addBareOrigin()
	r.mustRun("init", "--mode", "branch")
	r.commitInit()
	r.mustGit("push", "origin", "main")
	r.mustRun("create", "--commit", "--sync", "Shared issue")

	if !strings.Contains(r.git("ls-remote", "--heads", "origin"), "refs/heads/issues") {
		t.Fatalf("--sync did not push the storage branch:\n%s", r.git("ls-remote", "--heads", "origin"))
	}

	cloneDir := r.clone(origin)

	// The clone has no local issues branch, only origin/issues.
	if branches := strings.TrimSpace(string(mustCommandIn(t, cloneDir, "git", "branch", "--list", "issues"))); branches != "" {
		t.Fatalf("clone should not have a local issues branch: %s", branches)
	}

	res := r.runIn(cloneDir, "", "list")
	if res.code != 0 {
		t.Fatalf("list failed in the clone: %s", res.out)
	}
	if !strings.Contains(res.out, "Shared issue") {
		t.Errorf("clone did not hydrate issues from the storage branch: %s", res.out)
	}

	// Committing in the clone continues the fetched history rather than
	// starting an orphan branch, so pushing stays a fast-forward.
	res = r.runIn(cloneDir, "", "create", "--commit", "Issue from clone")
	if res.code != 0 {
		t.Fatalf("create --commit failed in the clone: %s", res.out)
	}
	if log := mustCommandIn(t, cloneDir, "git", "log", "--oneline", "issues"); !strings.Contains(string(log), "Issue from clone") && strings.Count(strings.TrimSpace(string(log)), "\n") < 1 {
		t.Errorf("clone commit did not build on the storage history:\n%s", log)
	}
	if _, err := exec.Command("git", "-C", cloneDir, "push", "origin", "issues").CombinedOutput(); err != nil {
		out, _ := exec.Command("git", "-C", cloneDir, "push", "origin", "issues").CombinedOutput()
		t.Errorf("push from clone was rejected: %v\n%s", err, out)
	}
}

// TestDinglesE2E_AutoCommitAndPush verifies auto_commit/auto_push do the git
// work without any command-line flag, and that only the storage branch moves.
func TestDinglesE2E_AutoCommitAndPush(t *testing.T) {
	r := newStorageRepo(t)
	origin := r.addBareOrigin()
	r.mustRun("init", "--mode", "branch")
	r.setConfigValue("auto_commit", true)
	r.setConfigValue("auto_push", true)
	r.commitInit()

	mainTip := r.branchTip("main")

	r.mustRun("create", "Auto stored issue")

	if got := r.status(); got != "" {
		t.Errorf("working tree dirty after auto_commit: %s", got)
	}
	if tip := r.branchTip("main"); tip != mainTip {
		t.Errorf("code branch moved without a code change: %s -> %s", mainTip, tip)
	}
	if log := r.git("log", "--oneline", "issues"); !strings.Contains(log, "dingles: create issue") {
		t.Errorf("auto_commit did not commit the issue: %s", log)
	}
	remote := string(mustCommand(t, "git", "-C", origin, "log", "--oneline", "issues"))
	if !strings.Contains(remote, "dingles: create issue") {
		t.Errorf("auto_push did not push the storage branch: %s", remote)
	}
}

// TestDinglesE2E_AutoFetchRefreshesWithoutLosingLocalWork verifies auto_fetch
// pulls new issues from the remote while never overwriting an uncommitted
// local edit.
func TestDinglesE2E_AutoFetchRefreshesWithoutLosingLocalWork(t *testing.T) {
	r := newStorageRepo(t)
	origin := r.addBareOrigin()
	r.mustRun("init", "--mode", "branch")
	r.commitInit()
	r.mustGit("push", "origin", "main")

	createOut := r.mustRun("create", "--commit", "--sync", "Shared issue")
	id := extractCreateID(t, createOut)
	if id == "" {
		t.Fatalf("could not read the issue id from: %s", createOut)
	}

	cloneDir := r.clone(origin)

	// The fixture is an *uncommitted* local edit, so the clone must not commit
	// automatically (a new branch-mode repository does).
	setCloneConfigValue(t, cloneDir, "auto_commit", false)

	// An uncommitted local edit in the clone.
	if res := r.runIn(cloneDir, "", "update", "--comment", "local work in progress", id); res.code != 0 {
		t.Fatalf("local comment failed: %s", res.out)
	}

	// The other machine edits the same issue and creates a new one.
	r.mustRun("update", "--comment", "change from the other machine", id)
	r.mustRun("create", "--commit", "--sync", "Issue from the other machine")

	// Turn on auto_fetch in the clone.
	cfgPath := filepath.Join(cloneDir, ".dingles", "config.json")
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(data), `"auto_fetch": false`, `"auto_fetch": true`, 1)
	if updated == string(data) {
		t.Fatalf("could not enable auto_fetch in %s", cfgPath)
	}
	if err := os.WriteFile(cfgPath, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}

	res := r.runIn(cloneDir, "", "list")
	if res.code != 0 {
		t.Fatalf("list failed in the clone: %s", res.out)
	}
	// Reads stay local: the clone has not fetched, so the other machine's new
	// issue must not appear yet.
	if strings.Contains(res.out, "Issue from the other machine") {
		t.Errorf("list fetched from the remote; reads must stay local: %s", res.out)
	}
	if !strings.Contains(res.out, "Shared issue") {
		t.Errorf("existing issue disappeared: %s", res.out)
	}

	// A ticket-changing command does fetch: it brings in the new issue while
	// keeping the uncommitted local edit.
	write := r.runIn(cloneDir, "", "update", "--comment", "second local note", id)
	if write.code != 0 {
		t.Fatalf("local comment after enabling auto_fetch failed: %s", write.out)
	}

	list := r.runIn(cloneDir, "", "list")
	if !strings.Contains(list.out, "Issue from the other machine") {
		t.Errorf("auto_fetch did not bring in the new issue: %s", list.out)
	}
	if !strings.Contains(list.out, "Shared issue") {
		t.Errorf("existing issue disappeared: %s", list.out)
	}

	show := r.runIn(cloneDir, "", "show", id)
	if !strings.Contains(show.out, "local work in progress") {
		t.Errorf("uncommitted local comment was lost: %s", show.out)
	}
	if !strings.Contains(show.out, "second local note") {
		t.Errorf("the write that triggered the fetch was lost: %s", show.out)
	}
	// Local edits win over the remote version; the difference surfaces as
	// pending changes rather than a silent overwrite.
	if pending := strings.TrimSpace(string(mustCommandIn(t, cloneDir, "git", "log", "--oneline", "issues"))); !strings.Contains(pending, "dingles: create issue") {
		t.Errorf("storage branch in the clone lost its history: %s", pending)
	}
}

// TestDinglesE2E_AutoFetchOnlyOnTicketWrites verifies the fetch policy: with
// auto_fetch on, only commands that change tickets fetch; reads and local
// repairs never touch the network. The remote is pointed at a path that does
// not exist, so an attempted fetch is visible as the "could not refresh"
// warning instead of a timing assertion.
func TestDinglesE2E_AutoFetchOnlyOnTicketWrites(t *testing.T) {
	r := newStorageRepo(t)
	r.addBareOrigin()
	r.mustRun("init", "--mode", "branch")
	r.setConfigValue("auto_fetch", true)
	r.commitInit()

	createOut := r.mustRun("create", "--commit", "--sync", "Existing issue")
	id := extractCreateID(t, createOut)
	if id == "" {
		t.Fatalf("could not read the issue id from: %s", createOut)
	}

	// Break the remote URL: an attempted fetch now fails loudly in the output.
	r.mustGit("remote", "set-url", "origin", filepath.Join(filepath.Dir(r.dir), "missing.git"))

	localCommands := [][]string{
		{"list"},
		{"show", id},
		{"ready"},
		{"stats"},
		{"tree"},
		{"status"},
		{"doctor"},
		{"doctor", "--fix"},
		{"compact", "--dry-run"},
		{"merge", "--dry-run"},
		{"config", "--check"},
	}
	for _, args := range localCommands {
		res := r.run(args...)
		if res.code != 0 {
			t.Errorf("dingles %v failed: %s", args, res.out)
		}
		if strings.Contains(res.out, "could not refresh") {
			t.Errorf("dingles %v fetched from the remote; it must stay local:\n%s", args, res.out)
		}
	}

	written := r.run("create", "Another issue")
	if written.code != 0 {
		t.Fatalf("create failed: %s", written.out)
	}
	if !strings.Contains(written.out, "could not refresh") {
		t.Errorf("a ticket-changing command did not fetch with auto_fetch on:\n%s", written.out)
	}
}

// TestDinglesE2E_FetchCommandRefreshesOnDemand verifies `dingles fetch` is the
// explicit way to bring remote ticket changes into a clone that does not fetch
// on its own, and that it never overwrites uncommitted local work.
func TestDinglesE2E_FetchCommandRefreshesOnDemand(t *testing.T) {
	r := newStorageRepo(t)
	origin := r.addBareOrigin()
	r.mustRun("init", "--mode", "branch")
	r.commitInit()
	r.mustGit("push", "origin", "main")

	createOut := r.mustRun("create", "--commit", "--sync", "Shared issue")
	id := extractCreateID(t, createOut)
	if id == "" {
		t.Fatalf("could not read the issue id from: %s", createOut)
	}

	cloneDir := r.clone(origin)
	// Default auto_fetch is false; keep the clone's writes uncommitted.
	setCloneConfigValue(t, cloneDir, "auto_commit", false)

	// The other machine adds a ticket the clone has not seen.
	r.mustRun("create", "--commit", "--sync", "Remote issue")

	before := r.runIn(cloneDir, "", "list")
	if before.code != 0 {
		t.Fatalf("list failed in the clone: %s", before.out)
	}
	if strings.Contains(before.out, "Remote issue") {
		t.Errorf("reads must stay local without a fetch: %s", before.out)
	}

	// An uncommitted local edit the fetch must not overwrite.
	if res := r.runIn(cloneDir, "", "update", "--comment", "local note", id); res.code != 0 {
		t.Fatalf("local comment failed: %s", res.out)
	}

	fetched := r.runIn(cloneDir, "", "fetch")
	if fetched.code != 0 {
		t.Fatalf("fetch failed: %s", fetched.out)
	}
	if !strings.Contains(fetched.out, "Fetched") {
		t.Errorf("fetch did not report what it did: %s", fetched.out)
	}

	after := r.runIn(cloneDir, "", "list")
	if !strings.Contains(after.out, "Remote issue") {
		t.Errorf("fetch did not bring in the remote issue: %s", after.out)
	}
	show := r.runIn(cloneDir, "", "show", id)
	if !strings.Contains(show.out, "local note") {
		t.Errorf("fetch overwrote an uncommitted local edit: %s", show.out)
	}
}

// TestDinglesE2E_FetchWithoutRemote verifies an explicit fetch is a calm no-op
// in a repository that has no remote.
func TestDinglesE2E_FetchWithoutRemote(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init", "--mode", "branch")

	out := r.mustRun("fetch")
	if !strings.Contains(out, "No remote") {
		t.Errorf("fetch without a remote should say so: %s", out)
	}
}

// TestDinglesE2E_SyncFetchesBeforeCommitting verifies `dingles sync` fetches
// and fast-forwards before it commits, so a clone that is behind the remote
// still commits and pushes as a fast-forward instead of being rejected.
func TestDinglesE2E_SyncFetchesBeforeCommitting(t *testing.T) {
	r := newStorageRepo(t)
	origin := r.addBareOrigin()
	r.mustRun("init", "--mode", "branch")
	r.commitInit()
	r.mustGit("push", "origin", "main")

	firstOut := r.mustRun("create", "--commit", "--sync", "First issue")
	firstID := extractCreateID(t, firstOut)
	if firstID == "" {
		t.Fatalf("could not read the issue id from: %s", firstOut)
	}

	cloneDir := r.clone(origin)
	// Keep the clone's own write uncommitted until `dingles sync`.
	setCloneConfigValue(t, cloneDir, "auto_commit", false)

	// The other repository pushes a ticket the clone has not fetched yet.
	secondOut := r.mustRun("create", "--commit", "--sync", "Remote issue")
	secondID := extractCreateID(t, secondOut)
	if secondID == "" {
		t.Fatalf("could not read the issue id from: %s", secondOut)
	}

	localOut := r.runIn(cloneDir, "", "create", "Local issue")
	if localOut.code != 0 {
		t.Fatalf("local create failed: %s", localOut.out)
	}
	localID := extractCreateID(t, localOut.out)

	synced := r.runIn(cloneDir, "", "sync")
	if synced.code != 0 {
		t.Fatalf("sync failed, so it did not fetch before committing: %s", synced.out)
	}

	files := string(mustCommand(t, "git", "-C", origin, "ls-tree", "-r", "--name-only", "issues"))
	for _, id := range []string{firstID, secondID, localID} {
		if !strings.Contains(files, id+".json") {
			t.Errorf("issue %s is not on the remote issues branch after sync:\n%s", id, files)
		}
	}
}

// TestDinglesE2E_CurrentModeSyncPushesWorkingBranch verifies --sync in current
// storage mode pushes the branch the code lives on, not the storage branch.
func TestDinglesE2E_CurrentModeSyncPushesWorkingBranch(t *testing.T) {
	r := newStorageRepo(t)
	origin := r.addBareOrigin()
	r.mustRun("init")

	r.mustRun("create", "--sync", "Synced in current mode")

	refs := string(mustCommand(t, "git", "-C", origin, "for-each-ref", "--format=%(refname)"))
	if !strings.Contains(refs, "refs/heads/main") {
		t.Errorf("origin is missing main: %s", refs)
	}
	if strings.Contains(refs, "refs/heads/issues") {
		t.Errorf("current mode pushed an issues branch: %s", refs)
	}
	if log := string(mustCommand(t, "git", "-C", origin, "log", "--oneline", "main")); !strings.Contains(log, "dingles: sync changes") {
		t.Errorf("issue change not synced to the working branch: %s", log)
	}
}

func mustCommand(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v failed: %v\n%s", name, args, err, out)
	}
	return out
}

func mustCommandIn(t *testing.T, dir, name string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v (in %s) failed: %v\n%s", name, args, dir, err, out)
	}
	return out
}

// TestDinglesE2E_InitLeavesLegacyConfigAlone verifies a pre-2.1 config keeps
// working and is never rewritten — not by an ordinary command and not by init.
// Regenerating the file would replace it with the keys this build knows, which
// is a rewrite, not a repair (ding-98ba97c9, ding-ed914abe). The finding and
// the reasons a config might legitimately be edited by hand are documented in
// CONFIG_REPAIRS.md.
func TestDinglesE2E_InitLeavesLegacyConfigAlone(t *testing.T) {
	r := newStorageRepo(t)
	r.mustRun("init")

	legacy := `{"mode":"branch","issues_branch":"issues","auto_sync":true}`
	if err := os.WriteFile(r.configPath(), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	// Reading the config is not rewriting it.
	r.mustRun("create", "Issue under the legacy config")
	if data, err := os.ReadFile(r.configPath()); err != nil || string(data) != legacy {
		t.Fatalf("a command rewrote the legacy config: %v\n%s", err, data)
	}

	// init is not an upgrade path: an existing config is left byte-identical.
	_, stderr, code := r.runSplit("init")
	if code != 0 {
		t.Fatalf("init failed on a legacy config: code=%d stderr=%s", code, stderr)
	}
	if data, err := os.ReadFile(r.configPath()); err != nil || string(data) != legacy {
		t.Fatalf("init rewrote the legacy config: %v\n%s", err, data)
	}

	// The legacy file still selects branch storage, so the issue is still there.
	if listing := r.mustRun("list"); !strings.Contains(listing, "Issue under the legacy config") {
		t.Errorf("issue lost across init: %s", listing)
	}

	// status reports it, which is the one surface that explains what to do.
	status := r.mustRun("status")
	if !strings.Contains(status, "legacy-config") {
		t.Errorf("status should report the legacy config: %s", status)
	}
}

// setCloneConfigValue rewrites one boolean in a clone's config.json, so a test
// can pin the behaviour it is about instead of inheriting the mode's default.
func setCloneConfigValue(t *testing.T, dir, key string, value any) {
	t.Helper()
	path := filepath.Join(dir, ".dingles", "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read %s: %v", path, err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("config is not valid JSON: %v", err)
	}
	cfg[key] = value
	updated, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(updated, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
