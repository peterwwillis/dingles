package git

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// The helpers in this file are read-only queries used by the storage-health
// checks. They never write to the repository, so a health check can run before
// any mutating command without changing what the command would do.

// TrackedPaths returns the subset of paths that the index tracks.
func (g *Git) TrackedPaths(paths ...string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	out, err := g.output(append([]string{"ls-files", "--"}, paths...)...)
	if err != nil {
		return nil, fmt.Errorf("failed to list tracked paths: %w", err)
	}
	return nonEmptyLines(out), nil
}

// NotIgnoredPaths returns the subset of paths that no ignore rule covers.
//
// Every source of ignore rules counts (a repository .gitignore, .git/info/exclude
// and the user's global excludes), because the question the health check asks is
// "would git add stage this?", not "is it spelled in .gitignore?".
func (g *Git) NotIgnoredPaths(paths ...string) ([]string, error) {
	var missing []string
	for _, path := range paths {
		ignored, err := g.isIgnored(path)
		if err != nil {
			return nil, err
		}
		if !ignored {
			missing = append(missing, path)
		}
	}
	return missing, nil
}

// isIgnored reports whether any ignore rule matches path. check-ignore exits 1
// when nothing matches, which is an answer rather than a failure.
func (g *Git) isIgnored(path string) (bool, error) {
	cmd := exec.Command("git", "-C", g.repoPath, "check-ignore", "--quiet", "--no-index", "--", path)
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("failed to check ignore rules for %s: %w", path, err)
}

// TreePaths returns every path in the tree of ref.
func (g *Git) TreePaths(ref string) ([]string, error) {
	out, err := g.output("ls-tree", "-r", "--name-only", ref)
	if err != nil {
		return nil, fmt.Errorf("failed to read tree of %s: %w", ref, err)
	}
	return nonEmptyLines(out), nil
}

// RemoteDivergence reports how many commits the local branch is ahead of and
// behind its remote-tracking ref on the remote dingles resolves for that
// branch. It reports zeros when there is no remote or the branch has never
// been fetched, so an unconfigured remote is never a finding.
func (g *Git) RemoteDivergence(branch string) (ahead, behind int, err error) {
	remoteRef, err := g.RemoteTrackingRef(branch)
	if err != nil {
		return 0, 0, err
	}
	if remoteRef == "" {
		return 0, 0, nil
	}
	if _, err := g.ResolveCommit(remoteRef); err != nil {
		return 0, 0, nil
	}
	out, err := g.output("rev-list", "--left-right", "--count", remoteRef+"...refs/heads/"+branch)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to compare %s with %s: %w", remoteRef, branch, err)
	}
	fields := strings.Fields(out)
	if len(fields) != 2 {
		return 0, 0, fmt.Errorf("unexpected rev-list output: %q", out)
	}
	behind, err = strconv.Atoi(fields[0])
	if err != nil {
		return 0, 0, fmt.Errorf("unexpected rev-list output: %q", out)
	}
	ahead, err = strconv.Atoi(fields[1])
	if err != nil {
		return 0, 0, fmt.Errorf("unexpected rev-list output: %q", out)
	}
	return ahead, behind, nil
}

// nonEmptyLines splits git output into lines, dropping blank ones.
func nonEmptyLines(out string) []string {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
