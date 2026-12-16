package git

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type Git struct {
	repoPath string
}

func New(repoPath string) (*Git, error) {
	absPath, err := filepath.Abs(repoPath)
	if err != nil {
		return nil, fmt.Errorf("failed to get absolute path: %w", err)
	}

	if _, err := os.Stat(filepath.Join(absPath, ".git")); os.IsNotExist(err) {
		return nil, fmt.Errorf("not a git repository: %s", absPath)
	}

	return &Git{repoPath: absPath}, nil
}

func (g *Git) RepoPath() string {
	return g.repoPath
}

func (g *Git) IsRepo() bool {
	_, err := os.Stat(filepath.Join(g.repoPath, ".git"))
	return err == nil
}

func (g *Git) Commit(message string, files []string) error {
	if !g.IsRepo() {
		return fmt.Errorf("not a git repository")
	}

	for _, file := range files {
		if _, err := os.Stat(filepath.Join(g.repoPath, file)); os.IsNotExist(err) {
			return fmt.Errorf("file does not exist: %s", file)
		}
	}

	if err := g.add(files); err != nil {
		return fmt.Errorf("failed to add files: %w", err)
	}

	if err := g.commit(message); err != nil {
		return fmt.Errorf("failed to commit: %w", err)
	}

	return nil
}

func (g *Git) add(files []string) error {
	args := []string{"-C", g.repoPath, "add"}
	args = append(args, files...)

	cmd := exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git add failed: %w", err)
	}

	return nil
}

func (g *Git) commit(message string) error {
	args := []string{"-C", g.repoPath, "commit", "-m", message}

	// git prints "nothing to commit" on *stdout*, not stderr, so both streams
	// have to be captured to tell "there was nothing to record" (a successful
	// no-op) apart from a real failure. Reading only stderr — as this used to —
	// turned every empty commit into an error.
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("git", args...)
	cmd.Stdout = &stdout
	cmd.Stderr = io.MultiWriter(os.Stderr, &stderr)

	if err := cmd.Run(); err != nil {
		out := stdout.String() + stderr.String()
		// Git says "nothing to commit" when the index matches HEAD, and
		// "nothing added to commit but untracked files present" when it does
		// not. Both mean the commit had nothing to record, which is a no-op
		// rather than a failure.
		if strings.Contains(out, "nothing to commit") ||
			strings.Contains(out, "no changes added to commit") ||
			strings.Contains(out, "nothing added to commit") {
			return nil
		}
		return fmt.Errorf("git commit failed: %w", err)
	}

	// Show git's own summary of a commit that happened, as it did before the
	// output was captured.
	_, _ = stdout.WriteTo(os.Stdout)
	return nil
}

func (g *Git) Branch() (string, error) {
	args := []string{"-C", g.repoPath, "rev-parse", "--abbrev-ref", "HEAD"}

	cmd := exec.Command("git", args...)
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("failed to get branch: %w", err)
	}

	return strings.TrimSpace(string(output)), nil
}

// HooksDir returns the directory git runs hooks from. Git resolves it rather
// than dingles guessing `.git/hooks`, so a linked worktree (where `.git` is a
// file) and a configured core.hooksPath both point at the real hooks directory.
func (g *Git) HooksDir() (string, error) {
	out, err := g.output("rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if err != nil {
		return "", fmt.Errorf("failed to locate the git hooks directory: %w", err)
	}
	dir := strings.TrimSpace(out)
	if dir == "" {
		return "", fmt.Errorf("git reported no hooks directory")
	}
	return dir, nil
}

// Identity returns the configured commit identity. Empty strings mean git
// would refuse to commit, which dingles can predict instead of failing later.
func (g *Git) Identity() (name, email string) {
	if out, err := g.output("config", "user.name"); err == nil {
		name = strings.TrimSpace(out)
	}
	if out, err := g.output("config", "user.email"); err == nil {
		email = strings.TrimSpace(out)
	}
	return name, email
}

func FindRepoRoot(startPath string) (string, error) {
	absPath, err := filepath.Abs(startPath)
	if err != nil {
		return "", fmt.Errorf("failed to get absolute path: %w", err)
	}

	current := absPath
	for {
		gitDir := filepath.Join(current, ".git")
		if _, err := os.Stat(gitDir); err == nil {
			return current, nil
		}

		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}

	return "", fmt.Errorf("not a git repository")
}
