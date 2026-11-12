package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"peterw.io/dingles/internal/types"
)

// HookBlocked reports whether a push should be refused because issue changes on
// the working branch have not been committed. It is the whole policy behind the
// generated pre-push hook, and it lives here rather than in the hook script so
// the hook and the CLI read the configuration through the same struct: the
// shell implementation could only guess at the file's shape, and guessing wrong
// silently disabled the check (ding-a2).
//
// It is deliberately forgiving about anything it cannot read. A hook that
// blocks pushes because a repository is unusual is worse than a hook that says
// nothing, and the per-command storage warning covers the same ground.
func HookBlocked(repoRoot string) (blocked bool, message string) {
	dinglesPath := filepath.Join(repoRoot, ".dingles")

	cfg, ok := readHookConfig(filepath.Join(dinglesPath, "config.json"))
	if !ok {
		return false, ""
	}
	if cfg.StorageMode != types.ModeCurrent {
		// Branch mode keeps issues on their own branch; nothing on the code
		// branch can be left uncommitted.
		return false, ""
	}

	eventsPath := filepath.Join(dinglesPath, "events.jsonl")
	if _, err := os.Stat(eventsPath); err != nil {
		return false, ""
	}

	status, err := gitStatusFor(repoRoot, filepath.Join(".dingles", "events.jsonl"))
	if err != nil {
		return false, ""
	}
	if status == "" {
		return false, ""
	}

	return true, "dingles issue changes are uncommitted: " + status
}

// readHookConfig reads the storage mode without normalizing or writing: the
// hook must never edit the repository it is being run in. An unparseable file
// reads as "not our business" so a broken config cannot block a push.
func readHookConfig(path string) (*types.Config, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var cfg types.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, false
	}
	if cfg.StorageMode == "" {
		cfg.StorageMode = types.ModeCurrent
	}
	return &cfg, true
}

// gitStatusFor returns the porcelain line for one path, empty when it is clean.
// Untracked counts as uncommitted: an event log git does not track is issue
// data that will never reach another clone.
func gitStatusFor(repoRoot, relPath string) (string, error) {
	cmd := exec.Command("git", "-C", repoRoot, "status", "--porcelain", "--", relPath)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// HookMessage renders the guidance printed when a push is blocked.
func HookMessage(repoRoot, status string) string {
	return fmt.Sprintf(`error: dingles issue changes are uncommitted (%s)
error: commit them before pushing:
  git add .dingles/events.jsonl && git commit -m 'dingles: update issues'
error: or turn the check off with: git config --unset core.hooksPath`, status)
}
