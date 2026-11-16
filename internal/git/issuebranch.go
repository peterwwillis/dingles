package git

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// ErrRefNotFound reports that a ref (branch, remote-tracking branch, commit)
// does not exist in this repository.
var ErrRefNotFound = errors.New("ref not found")

// EmptyTreeHash is git's well-known hash for the empty tree.
const EmptyTreeHash = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// zeroHash is the all-zero object name used by update-ref to assert that a
// ref must not exist yet.
const zeroHash = "0000000000000000000000000000000000000000"

// ResolveCommit resolves ref to a commit hash, returning ErrRefNotFound when
// it does not exist.
func (g *Git) ResolveCommit(ref string) (string, error) {
	out, err := g.output("rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil || strings.TrimSpace(out) == "" {
		return "", ErrRefNotFound
	}
	return strings.TrimSpace(out), nil
}

// GitDir returns the absolute path of the repository's git directory, resolved
// by git rather than guessed from the working tree, so linked worktrees and
// submodules report the directory that actually holds their objects and refs.
//
// It is where per-clone state that must outlive the working copy belongs: a
// file the user deletes is gone, a file inside .git survives `git clean -xdf`.
func (g *Git) GitDir() (string, error) {
	out, err := g.output("rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", fmt.Errorf("failed to locate the git directory: %w", err)
	}
	dir := strings.TrimSpace(out)
	if dir == "" {
		return "", fmt.Errorf("git reported no git directory")
	}
	return dir, nil
}

// SnapshotBranch returns the files under dir on ref, keyed by repo-relative
// path.
//
// It reads objects straight from the object database instead of checking the
// branch out, so the working tree, index and HEAD of the branch the user is
// working on stay untouched — the issues branch is never checked out.
func (g *Git) SnapshotBranch(ref, dir string) (map[string][]byte, error) {
	commit, err := g.ResolveCommit(ref)
	if err != nil {
		return nil, err
	}

	dir = strings.TrimSuffix(dir, "/")
	if dir == "" {
		dir = "."
	}
	out, err := g.output("ls-tree", "-r", "-z", "--full-tree", commit, "--", dir)
	if err != nil {
		return nil, fmt.Errorf("failed to list %s on %s: %w", dir, ref, err)
	}

	type entry struct {
		sha  string
		path string
	}
	var entries []entry
	for _, record := range strings.Split(out, "\x00") {
		if record == "" {
			continue
		}
		meta, path, ok := strings.Cut(record, "\t")
		if !ok {
			continue
		}
		// "<mode> <type> <sha>"
		fields := strings.Fields(meta)
		if len(fields) != 3 || fields[1] != "blob" {
			continue
		}
		entries = append(entries, entry{sha: fields[2], path: path})
	}

	if len(entries) == 0 {
		return map[string][]byte{}, nil
	}

	shas := make([]string, 0, len(entries))
	for _, e := range entries {
		shas = append(shas, e.sha)
	}
	blobs, err := g.readBlobs(shas)
	if err != nil {
		return nil, err
	}

	files := make(map[string][]byte, len(entries))
	for _, e := range entries {
		if data, ok := blobs[e.sha]; ok {
			files[e.path] = data
		}
	}
	return files, nil
}

// readBlobs fetches blob contents with a single `git cat-file --batch`
// process (one process instead of one per file, which matters when a
// repository has hundreds of issues).
func (g *Git) readBlobs(shas []string) (map[string][]byte, error) {
	cmd := exec.Command("git", "-C", g.repoPath, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(strings.Join(shas, "\n") + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git cat-file failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	blobs := make(map[string][]byte, len(shas))
	reader := bufio.NewReader(bytes.NewReader(out))
	for _, sha := range shas {
		header, err := reader.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("git cat-file: truncated output: %w", err)
		}
		fields := strings.Fields(header)
		if len(fields) == 2 && fields[1] == "missing" {
			continue
		}
		if len(fields) != 3 {
			return nil, fmt.Errorf("git cat-file: unexpected header %q", strings.TrimSpace(header))
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil {
			return nil, fmt.Errorf("git cat-file: bad object size %q: %w", fields[2], err)
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(reader, data); err != nil {
			return nil, fmt.Errorf("git cat-file: truncated object %s: %w", sha, err)
		}
		// Consume the newline that terminates the object body.
		if _, err := reader.ReadByte(); err != nil {
			return nil, fmt.Errorf("git cat-file: truncated object %s: %w", sha, err)
		}
		blobs[sha] = data
	}
	return blobs, nil
}

// CommitToBranch records paths (repo-relative files or directories) on branch
// as a new commit, without checking the branch out: a throwaway index is used,
// so HEAD, the real index and the working tree are never touched.
//
// The new tree contains only the given paths, so a storage branch never
// inherits code files (a pre-existing branch that carried code is cleaned up by
// the next commit, whose parent keeps the old history intact). Nothing is
// committed when the resulting tree is unchanged, which keeps repeated
// --commit calls quiet.
func (g *Git) CommitToBranch(branch, message string, paths []string) error {
	if branch == "" {
		return fmt.Errorf("branch name is required")
	}
	if len(paths) == 0 {
		return fmt.Errorf("no paths to commit")
	}

	tree, err := g.treeForPaths(branch, paths)
	if err != nil {
		return err
	}

	// The write is a compare-and-swap, so losing the race against another
	// process loses nothing: rebuild on the new tip and try again.
	var lastErr error
	for attempt := 1; attempt <= commitAttempts; attempt++ {
		lastErr = g.commitTreeOnBranch(branch, message, tree)
		if lastErr == nil {
			return nil
		}
		if !errors.Is(lastErr, errBranchMoved) {
			return lastErr
		}
	}
	return fmt.Errorf("failed to commit to %s after %d attempts: %w (another process kept moving the branch; re-run the command)",
		branch, commitAttempts, lastErr)
}

// commitAttempts bounds the retry loop. Three is enough for a race with a
// human-scale commit and keeps a lock-free design honest: a branch that keeps
// moving is a real problem the caller should hear about.
const commitAttempts = 3

// errBranchMoved marks a commit that lost the compare-and-swap because another
// process moved the branch between reading its tip and writing the commit.
var errBranchMoved = errors.New("branch moved during commit")

// treeForPaths writes a tree containing exactly paths, using a throwaway index
// so the real index is never touched.
func (g *Git) treeForPaths(branch string, paths []string) (string, error) {
	indexPath, cleanup, err := tempIndexPath()
	if err != nil {
		return "", err
	}
	defer cleanup()

	env := append(os.Environ(), "GIT_INDEX_FILE="+indexPath)

	// Start from an empty tree so the branch holds issue files only. Both
	// plumbing calls capture their stderr, so a failure is reported through the
	// error instead of leaking git noise into the command's output.
	if _, err := g.outputEnv(env, "read-tree", "--empty"); err != nil {
		return "", fmt.Errorf("failed to create empty index for %s: %w", branch, err)
	}

	// -f because issue storage is gitignored on the working branch; -A so
	// deletions (closed issues removed by compact) are recorded too.
	addArgs := append([]string{"add", "-f", "-A", "--"}, paths...)
	if _, err := g.outputEnv(env, addArgs...); err != nil {
		return "", fmt.Errorf("failed to add %s to %s: %w", strings.Join(paths, ", "), branch, err)
	}

	tree, err := g.outputEnv(env, "write-tree")
	if err != nil {
		return "", fmt.Errorf("failed to write tree for %s: %w", branch, err)
	}
	return strings.TrimSpace(tree), nil
}

// commitTreeOnBranch commits a prepared tree on top of the branch's current
// tip. A lost compare-and-swap comes back as errBranchMoved; an unchanged tree
// is not a failure, it simply has nothing to record.
func (g *Git) commitTreeOnBranch(branch, message, tree string) error {
	ref := "refs/heads/" + branch
	parent, parentErr := g.ResolveCommit(ref)
	hasParent := parentErr == nil

	if hasParent {
		parentTree, err := g.output("rev-parse", parent+"^{tree}")
		if err != nil {
			return fmt.Errorf("failed to read tree of %s: %w", ref, err)
		}
		if strings.TrimSpace(parentTree) == tree {
			return nil
		}
	} else if tree == EmptyTreeHash {
		return nil
	}

	commitArgs := []string{"commit-tree", tree}
	if hasParent {
		commitArgs = append(commitArgs, "-p", parent)
	}
	commitArgs = append(commitArgs, "-m", message)
	commit, err := g.output(commitArgs...)
	if err != nil {
		return fmt.Errorf("failed to commit to %s: %w", branch, err)
	}
	commit = strings.TrimSpace(commit)

	expected := zeroHash
	if hasParent {
		expected = parent
	}
	if _, err := g.output("update-ref", ref, commit, expected); err != nil {
		return fmt.Errorf("%w: %v", errBranchMoved, err)
	}
	return nil
}

// CreateOrphanBranch creates branch at a parentless commit with an empty
// tree, so a dedicated storage branch never inherits the code history. It is a
// no-op when the branch already exists.
func (g *Git) CreateOrphanBranch(branch, message string) error {
	ref := "refs/heads/" + branch
	if _, err := g.ResolveCommit(ref); err == nil {
		return nil
	}

	commit, err := g.output("commit-tree", EmptyTreeHash, "-m", message)
	if err != nil {
		return fmt.Errorf("failed to create %s: %w", ref, err)
	}
	if err := g.run("update-ref", ref, strings.TrimSpace(commit), zeroHash); err != nil {
		return fmt.Errorf("failed to create %s: %w", ref, err)
	}
	return nil
}

// FetchBranch fetches branch from origin into its remote-tracking ref.
// It reports whether a remote branch was actually fetched, and is a no-op
// when the repository has no remote or the branch does not exist upstream.
func (g *Git) FetchBranch(branch string) (bool, error) {
	if !g.HasRemote() {
		return false, nil
	}
	if !g.RemoteBranchExists(branch) {
		return false, nil
	}
	refspec := fmt.Sprintf("+refs/heads/%s:refs/remotes/%s/%s", branch, defaultRemote, branch)
	if err := g.run("fetch", defaultRemote, refspec); err != nil {
		return false, fmt.Errorf("failed to fetch %s from %s: %w", branch, defaultRemote, err)
	}
	return true, nil
}

// RemoteBranchExists reports whether origin has the given branch.
func (g *Git) RemoteBranchExists(branch string) bool {
	out, err := g.output("ls-remote", "--heads", defaultRemote, branch)
	if err != nil {
		return false
	}
	return strings.TrimSpace(out) != ""
}

// FastForwardBranch moves the local branch ref to the remote-tracking ref when
// that is a fast-forward (or when the local branch does not exist yet). It
// reports whether the ref moved; diverged branches are left alone so local
// work is never discarded.
func (g *Git) FastForwardBranch(branch string) (bool, error) {
	remoteRef := fmt.Sprintf("refs/remotes/%s/%s", defaultRemote, branch)
	remoteTip, err := g.ResolveCommit(remoteRef)
	if err != nil {
		return false, nil
	}

	localRef := "refs/heads/" + branch
	localTip, localErr := g.ResolveCommit(localRef)
	if localErr != nil {
		if err := g.run("update-ref", localRef, remoteTip, zeroHash); err != nil {
			return false, fmt.Errorf("failed to create %s: %w", localRef, err)
		}
		return true, nil
	}
	if localTip == remoteTip {
		return false, nil
	}

	ancestor, err := g.isAncestor(localTip, remoteTip)
	if err != nil {
		return false, err
	}
	if !ancestor {
		return false, nil
	}

	if err := g.run("update-ref", localRef, remoteTip, localTip); err != nil {
		return false, fmt.Errorf("failed to fast-forward %s: %w", localRef, err)
	}
	return true, nil
}

// PushBranch pushes the local branch to origin. It is a no-op when there is
// no remote or the local branch does not exist, so local-only work never
// touches the network.
func (g *Git) PushBranch(branch string) error {
	if !g.HasRemote() {
		return nil
	}
	if _, err := g.ResolveCommit("refs/heads/" + branch); err != nil {
		return nil
	}
	refspec := fmt.Sprintf("refs/heads/%s:refs/heads/%s", branch, branch)
	if err := g.run("push", defaultRemote, refspec); err != nil {
		return fmt.Errorf("failed to push %s: %w", branch, err)
	}
	return nil
}

// PendingPaths returns the paths reported by `git status --porcelain` for the
// given repo-relative pathspecs.
func (g *Git) PendingPaths(paths ...string) ([]string, error) {
	args := append([]string{"status", "--porcelain", "--"}, paths...)
	out, err := g.output(args...)
	if err != nil {
		return nil, fmt.Errorf("failed to read git status: %w", err)
	}
	var pending []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		pending = append(pending, line)
	}
	return pending, nil
}

const defaultRemote = "origin"

func (g *Git) isAncestor(ancestor, descendant string) (bool, error) {
	cmd := exec.Command("git", "-C", g.repoPath, "merge-base", "--is-ancestor", ancestor, descendant)
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("failed to compare %s and %s: %w", ancestor, descendant, err)
}

// tempIndexPath returns an unused path for a throwaway git index. The file is
// removed before use because git refuses to read an empty index file; git
// recreates it when the index is written.
func tempIndexPath() (path string, cleanup func(), err error) {
	f, err := os.CreateTemp("", "dingles-index-*")
	if err != nil {
		return "", nil, fmt.Errorf("failed to create temporary index: %w", err)
	}
	path = f.Name()
	if err := f.Close(); err != nil {
		os.Remove(path)
		return "", nil, fmt.Errorf("failed to close temporary index: %w", err)
	}
	if err := os.Remove(path); err != nil {
		return "", nil, fmt.Errorf("failed to reset temporary index: %w", err)
	}
	return path, func() { os.Remove(path) }, nil
}

func (g *Git) run(args ...string) error {
	return g.runEnv(nil, args...)
}

func (g *Git) runEnv(env []string, args ...string) error {
	cmd := exec.Command("git", append([]string{"-C", g.repoPath}, args...)...)
	if env != nil {
		cmd.Env = env
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	return nil
}

func (g *Git) output(args ...string) (string, error) {
	return g.outputEnv(nil, args...)
}

func (g *Git) outputEnv(env []string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", g.repoPath}, args...)...)
	if env != nil {
		cmd.Env = env
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
