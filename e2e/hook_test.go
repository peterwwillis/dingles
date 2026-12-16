package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDinglesE2E_HookPrePushBlocksUncommittedIssues exercises the shipped
// pre-push hook the way git runs it: the hook delegates to the binary, which
// decides (ding-a2). The old shell hook parsed config.json itself, matched the
// _documentation prose and allowed every push.
func TestDinglesE2E_HookPrePushBlocksUncommittedIssues(t *testing.T) {
	projectRoot := findProjectRoot(t)
	tmpDir := t.TempDir()

	dinglesBin := filepath.Join(tmpDir, "dingles")
	buildCmd := exec.Command("go", dinglesBuildArgs(dinglesBin)...)
	buildCmd.Dir = projectRoot
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("Build failed: %v\n%s", err, out)
	}

	run := func(args ...string) (string, int) {
		cmd := exec.Command(dinglesBin, args...)
		cmd.Dir = tmpDir
		// The hook shim resolves the binary through PATH.
		cmd.Env = append(os.Environ(), "PATH="+tmpDir+":"+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				t.Fatalf("failed to run dingles %v: %v", args, err)
			}
		}
		return string(out), code
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = tmpDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}

	runGit("init")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "Test")
	runGit("commit", "--allow-empty", "-m", "Initial")

	if out, code := run("init"); code != 0 {
		t.Fatalf("init failed: %s", out)
	}
	// init leaves the event log untracked; commit it so the hook reports only
	// issue changes from here on.
	runGit("add", ".dingles")
	runGit("commit", "-m", "dingles: initialize")

	if out, code := run("hook", "pre-push"); code != 0 {
		t.Fatalf("clean repository blocked the push: %s", out)
	}

	if out, code := run("create", "Hook dependent issue"); code != 0 {
		t.Fatalf("create failed: %s", out)
	}

	out, code := run("hook", "pre-push")
	if code == 0 {
		t.Fatalf("uncommitted issue changes did not block the push: %s", out)
	}
	if !strings.Contains(out, "events.jsonl") {
		t.Errorf("hook output does not name the event log: %s", out)
	}

	runGit("add", ".dingles/events.jsonl")
	runGit("commit", "-m", "dingles: update issues")

	if out, code := run("hook", "pre-push"); code != 0 {
		t.Fatalf("hook blocked a clean push after committing: %s", out)
	}
}

// TestDinglesE2E_InstalledHookIsAShim verifies the installed hook is the thin
// shim that calls the binary, and that a hook dingles did not generate is left
// alone. Clobbering husky's pre-commit would disable a check the user chose.
func TestDinglesE2E_InstalledHookIsAShim(t *testing.T) {
	projectRoot := findProjectRoot(t)
	tmpDir := t.TempDir()

	dinglesBin := filepath.Join(tmpDir, "dingles")
	buildCmd := exec.Command("go", dinglesBuildArgs(dinglesBin)...)
	buildCmd.Dir = projectRoot
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("Build failed: %v\n%s", err, out)
	}

	run := func(args ...string) (string, int) {
		cmd := exec.Command(dinglesBin, args...)
		cmd.Dir = tmpDir
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				t.Fatalf("failed to run dingles %v: %v", args, err)
			}
		}
		return string(out), code
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = tmpDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}

	runGit("init", "-b", "main")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "Test")
	runGit("commit", "--allow-empty", "-m", "Initial")

	if out, code := run("init"); code != 0 {
		t.Fatalf("init failed: %s", out)
	}

	src, err := os.ReadFile(filepath.Join(tmpDir, ".dingles", "hooks", "pre-push"))
	if err != nil {
		t.Fatalf("read generated pre-push hook: %v", err)
	}
	if !strings.Contains(string(src), "exec dingles hook pre-push") {
		t.Errorf("generated pre-push hook does not delegate to the binary:\n%s", src)
	}
	if strings.Contains(string(src), "grep") || strings.Contains(string(src), "sed") {
		t.Errorf("generated pre-push hook parses config itself:\n%s", src)
	}

	// A foreign pre-commit hook must survive 'dingles hooks'.
	foreign := filepath.Join(tmpDir, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(foreign, []byte("#!/bin/sh\necho husky\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, code := run("hooks"); code != 0 {
		t.Fatalf("hooks failed: %s", out)
	}
	kept, err := os.ReadFile(foreign)
	if err != nil {
		t.Fatalf("foreign hook disappeared: %v", err)
	}
	if !strings.Contains(string(kept), "husky") {
		t.Errorf("foreign pre-commit hook was replaced:\n%s", kept)
	}

	installed, err := os.ReadFile(filepath.Join(tmpDir, ".git", "hooks", "pre-push"))
	if err != nil {
		t.Fatalf("expected pre-push to be installed: %v", err)
	}
	if !strings.Contains(string(installed), "exec dingles hook pre-push") {
		t.Errorf("installed pre-push hook is not the shim:\n%s", installed)
	}
}

// TestDinglesE2E_HooksUseGitReportedDirectory verifies 'dingles hooks' installs
// into the directory git reports (git rev-parse --git-path hooks), not a
// hard-coded .git/hooks (decision 31). In a linked worktree .git is a file, so
// the old path failed; a configured core.hooksPath was ignored for the same
// reason.
func TestDinglesE2E_HooksUseGitReportedDirectory(t *testing.T) {
	projectRoot := findProjectRoot(t)
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	worktree := filepath.Join(base, "wt")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	dinglesBin := filepath.Join(base, "dingles")
	buildCmd := exec.Command("go", dinglesBuildArgs(dinglesBin)...)
	buildCmd.Dir = projectRoot
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("Build failed: %v\n%s", err, out)
	}

	runIn := func(dir string, args ...string) (string, int) {
		cmd := exec.Command(dinglesBin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				t.Fatalf("failed to run dingles %v: %v", args, err)
			}
		}
		return string(out), code
	}
	runGit := func(dir string, args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	runGit(repo, "init", "-b", "main")
	runGit(repo, "config", "user.email", "test@test.com")
	runGit(repo, "config", "user.name", "Test")
	runGit(repo, "commit", "--allow-empty", "-m", "Initial")
	if out, code := runIn(repo, "init"); code != 0 {
		t.Fatalf("init failed: %s", out)
	}
	runGit(repo, "worktree", "add", "--detach", worktree, "HEAD")
	if out, code := runIn(worktree, "init"); code != 0 {
		t.Fatalf("init in worktree failed: %s", out)
	}

	t.Run("LinkedWorktree", func(t *testing.T) {
		if out, code := runIn(worktree, "hooks"); code != 0 {
			t.Fatalf("hooks in linked worktree failed: %s", out)
		}
		hooksDir := runGit(worktree, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
		installed, err := os.ReadFile(filepath.Join(hooksDir, "pre-push"))
		if err != nil {
			t.Fatalf("expected pre-push in %s: %v", hooksDir, err)
		}
		if !strings.Contains(string(installed), "exec dingles hook pre-push") {
			t.Errorf("installed pre-push hook is not the shim:\n%s", installed)
		}
	})

	t.Run("ConfiguredHooksPath", func(t *testing.T) {
		runGit(repo, "config", "core.hooksPath", ".custom-hooks")
		if out, code := runIn(repo, "hooks"); code != 0 {
			t.Fatalf("hooks with core.hooksPath failed: %s", out)
		}
		hooksDir := runGit(repo, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
		if _, err := os.Stat(filepath.Join(hooksDir, "pre-push")); err != nil {
			t.Errorf("pre-push was not installed into the configured hooksPath %s: %v", hooksDir, err)
		}
	})
}
