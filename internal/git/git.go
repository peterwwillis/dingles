package git

import (
	"fmt"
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

	cmd := exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			if exitErr.ExitCode() == 1 && strings.Contains(string(exitErr.Stderr), "nothing to commit") {
				return nil
			}
		}
		return fmt.Errorf("git commit failed: %w", err)
	}

	return nil
}

func (g *Git) HasChanges(files []string) (bool, error) {
	args := []string{"-C", g.repoPath, "diff", "--stat", "--name-only"}

	cmd := exec.Command("git", args...)
	output, err := cmd.Output()
	if err != nil {
		return false, nil
	}

	changedFiles := strings.Split(strings.TrimSpace(string(output)), "\n")
	for _, cf := range changedFiles {
		for _, f := range files {
			if cf == f {
				return true, nil
			}
		}
	}

	return false, nil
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

func (g *Git) IsDetachedHead() bool {
	args := []string{"-C", g.repoPath, "rev-parse", "--abbrev-ref", "HEAD"}

	cmd := exec.Command("git", args...)
	output, err := cmd.Output()
	if err != nil {
		return true
	}

	branch := strings.TrimSpace(string(output))
	return branch == "HEAD"
}

func (g *Git) Stash(msg string) error {
	args := []string{"-C", g.repoPath, "stash", "push", "-m", msg}

	cmd := exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git stash failed: %w", err)
	}

	return nil
}

func (g *Git) BranchExists(branchName string) bool {
	args := []string{"-C", g.repoPath, "rev-parse", "--verify", branchName}
	cmd := exec.Command("git", args...)
	_, err := cmd.Output()
	return err == nil
}

func (g *Git) CreateBranch(branchName string) error {
	args := []string{"-C", g.repoPath, "branch", branchName}
	cmd := exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (g *Git) Checkout(branchName string) error {
	args := []string{"-C", g.repoPath, "checkout", branchName}
	cmd := exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (g *Git) HasRemote() bool {
	args := []string{"-C", g.repoPath, "remote"}
	cmd := exec.Command("git", args...)
	output, err := cmd.Output()
	if err != nil {
		return false
	}
	return len(strings.TrimSpace(string(output))) > 0
}

func (g *Git) Push(branchName string) error {
	args := []string{"-C", g.repoPath, "push", "-u", "origin", branchName}
	cmd := exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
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
