package git

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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

// CommonDir returns the absolute path of the repository's shared git
// directory: the main .git, which holds the objects and refs every linked
// worktree shares. GitDir is the per-worktree directory; this one is where a
// derived cache belongs, so one worktree's build serves them all.
func (g *Git) CommonDir() (string, error) {
	out, err := g.output("rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("failed to locate the git common directory: %w", err)
	}
	dir := strings.TrimSpace(out)
	if dir == "" {
		return "", fmt.Errorf("git reported no git common directory")
	}
	return dir, nil
}

// Tree maps a repo-relative slash path to the blob SHA of the file's content
// at one commit.
type Tree map[string]string

// TreeOf returns the blob address of every file under dir at commit. It takes
// a commit SHA (no rev-parse needed) or any ref git can resolve.
//
// A commit whose tree has no entries under dir yields an empty Tree, not an
// error: an empty issue storage branch is a normal state. A ref that does not
// resolve reports ErrRefNotFound.
func (g *Git) TreeOf(commit, dir string) (Tree, error) {
	if !isFullHexSHA(commit) {
		resolved, err := g.ResolveCommit(commit)
		if err != nil {
			return nil, err
		}
		commit = resolved
	}
	dir = strings.TrimSuffix(dir, "/")
	if dir == "" {
		dir = "."
	}
	out, err := g.output("ls-tree", "-r", "-z", "--full-tree", commit, "--", dir)
	if err != nil {
		if strings.Contains(err.Error(), "Not a valid object name") || strings.Contains(err.Error(), "bad object") {
			return nil, ErrRefNotFound
		}
		return nil, fmt.Errorf("failed to list %s at %s: %w", dir, commit, err)
	}
	tree := Tree{}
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
		tree[path] = fields[2]
	}
	return tree, nil
}

// isFullHexSHA reports whether s is a full-length object name: 40 hex digits
// in a sha1 repository, 64 in a sha256 one. A full name needs no rev-parse.
func isFullHexSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

// HashFiles hashes existing local files with git's own object hashing
// (`git hash-object --stdin-paths`), so the repository's object format (sha1
// or sha256) is never re-implemented here and the result compares directly
// with the blob addresses TreeOf returns.
//
// Paths are repo-relative (or absolute) and the result is keyed by each path
// as given. A path that does not exist, or is not a regular file, is omitted
// from the result rather than aborting the batch.
func (g *Git) HashFiles(paths []string) (map[string]string, error) {
	hashes := make(map[string]string, len(paths))
	existing := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		local := p
		if !filepath.IsAbs(local) {
			local = filepath.Join(g.repoPath, filepath.FromSlash(p))
		}
		info, err := os.Stat(local)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		existing = append(existing, p)
	}
	if len(existing) == 0 {
		return hashes, nil
	}

	cmd := exec.Command("git", "-C", g.repoPath, "hash-object", "--stdin-paths")
	cmd.Stdin = strings.NewReader(strings.Join(existing, "\n") + "\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git hash-object failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	lines := strings.Split(strings.TrimRight(stdout.String(), "\n"), "\n")
	if len(lines) != len(existing) {
		return nil, fmt.Errorf("git hash-object returned %d hashes for %d paths", len(lines), len(existing))
	}
	for i, p := range existing {
		hashes[p] = strings.TrimSpace(lines[i])
	}
	return hashes, nil
}

// SnapshotBranch returns the files under dir on ref, keyed by repo-relative
// path.
//
// It reads objects straight from the object database instead of checking the
// branch out, so the working tree, index and HEAD of the branch the user is
// working on stay untouched — the issues branch is never checked out.
func (g *Git) SnapshotBranch(ref, dir string) (map[string][]byte, error) {
	tree, err := g.TreeOf(ref, dir)
	if err != nil {
		return nil, err
	}
	if len(tree) == 0 {
		return map[string][]byte{}, nil
	}

	shas := make([]string, 0, len(tree))
	seen := make(map[string]bool, len(tree))
	for _, sha := range tree {
		if seen[sha] {
			continue
		}
		seen[sha] = true
		shas = append(shas, sha)
	}
	blobs, err := g.Blobs(shas)
	if err != nil {
		return nil, err
	}

	files := make(map[string][]byte, len(tree))
	for path, sha := range tree {
		if data, ok := blobs[sha]; ok {
			files[path] = data
		}
	}
	return files, nil
}

// Blobs fetches blob contents by object name with one `git cat-file --batch`
// process (one process instead of one per file, which matters when a
// repository has hundreds of issues). A missing object is absent from the
// result; an error means the object database could not be read.
func (g *Git) Blobs(shas []string) (map[string][]byte, error) {
	if len(shas) == 0 {
		return map[string][]byte{}, nil
	}
	return g.readBlobs(shas)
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
// the next commit, whose parent keeps the old history intact). When the branch
// does not exist yet, the commit creates it even if the tree is empty, so a
// branch-mode store always has its storage branch. Nothing is committed when
// an existing branch already has the same tree, which keeps repeated --commit
// calls quiet.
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

	// A missing branch has no parent tree to compare with: an empty tree is
	// still recorded, so the storage branch exists even before the first
	// ticket. Only an existing branch with the same tree is left untouched.
	if hasParent {
		parentTree, err := g.output("rev-parse", parent+"^{tree}")
		if err != nil {
			return fmt.Errorf("failed to read tree of %s: %w", ref, err)
		}
		if strings.TrimSpace(parentTree) == tree {
			return nil
		}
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

// Remotes returns the configured remote names.
func (g *Git) Remotes() ([]string, error) {
	out, err := g.output("remote")
	if err != nil {
		return nil, fmt.Errorf("failed to list remotes: %w", err)
	}
	return nonEmptyLines(out), nil
}

// RemoteResolution names the remote dingles uses for one branch.
//
// Remote work is optional: a repository with no remote is a supported
// local-only setup, where every remote helper is a no-op. Ambiguous means the
// repository has several remotes and none of the configuration keys below
// selects one, so a guess would be a silent mistake.
type RemoteResolution struct {
	Name      string
	Ambiguous bool
}

// ResolveRemote picks the remote to use for branch, in one place, so "there is
// a remote" and "push to it" can never disagree.
//
// Order: branch.<branch>.pushRemote, branch.<branch>.remote (unless it is
// ".", which names the local repository), remote.pushDefault, the
// repository's only remote, then "origin". Nothing configured is local-only.
func (g *Git) ResolveRemote(branch string) (RemoteResolution, error) {
	for _, key := range []string{
		"branch." + branch + ".pushRemote",
		"branch." + branch + ".remote",
		"remote.pushDefault",
	} {
		// An unset key exits non-zero; that is an answer, not a failure.
		out, err := g.output("config", "--get", key)
		if err != nil {
			continue
		}
		name := strings.TrimSpace(out)
		if name == "" || name == "." {
			continue
		}
		return RemoteResolution{Name: name}, nil
	}

	remotes, err := g.Remotes()
	if err != nil {
		return RemoteResolution{}, err
	}
	switch {
	case len(remotes) == 0:
		return RemoteResolution{}, nil
	case len(remotes) == 1:
		return RemoteResolution{Name: remotes[0]}, nil
	}
	for _, name := range remotes {
		if name == "origin" {
			return RemoteResolution{Name: name}, nil
		}
	}
	return RemoteResolution{Ambiguous: true}, nil
}

// remoteForBranch returns the remote operations on branch should use. An empty
// name means the repository has no remote: local-only, never an error. An
// ambiguous layout is an actionable error rather than a guess.
func (g *Git) remoteForBranch(branch string) (string, error) {
	resolved, err := g.ResolveRemote(branch)
	if err != nil {
		return "", err
	}
	if resolved.Ambiguous {
		return "", fmt.Errorf("this repository has several remotes and none is configured for %q: run `git config branch.%s.remote <remote>` to choose one", branch, branch)
	}
	return resolved.Name, nil
}

// RemoteTrackingRef returns the remote-tracking ref that holds branch on the
// remote dingles uses, or "" when the repository has no remote.
func (g *Git) RemoteTrackingRef(branch string) (string, error) {
	remote, err := g.remoteForBranch(branch)
	if err != nil || remote == "" {
		return "", err
	}
	return fmt.Sprintf("refs/remotes/%s/%s", remote, branch), nil
}

// FetchResult reports what a branch fetch did, so "no remote", "the remote has
// no such branch yet" and "fetched" stay distinguishable to the caller.
//
// The distinction matters: a local-only repository is a normal setup and must
// stay silent, while a remote that exists but cannot be read is actionable and
// must never be mistaken for "nothing to do".
type FetchResult struct {
	// Remote is the remote that was used. Empty means local-only.
	Remote string
	// Fetched reports that a remote-tracking ref was updated.
	Fetched bool
	// BranchAbsent reports that the remote was read successfully and has no
	// such branch yet (nothing to fetch, and nothing wrong).
	BranchAbsent bool
}

// FetchBranch fetches branch from the resolved remote into its remote-tracking
// ref. An unreadable remote is an error; a repository without a remote is not.
//
// The fetch itself is the existence check: a remote that no longer has the
// branch rejects the refspec, which keeps "no such branch yet" and "fetched"
// distinguishable in one network round trip instead of a separate ls-remote
// probe before every fetch.
func (g *Git) FetchBranch(branch string) (FetchResult, error) {
	remote, err := g.remoteForBranch(branch)
	if err != nil {
		return FetchResult{}, err
	}
	if remote == "" {
		return FetchResult{}, nil
	}

	refspec := fmt.Sprintf("+refs/heads/%s:refs/remotes/%s/%s", branch, remote, branch)
	if _, err := g.output("fetch", remote, refspec); err != nil {
		if isMissingRemoteRef(err) {
			return FetchResult{Remote: remote, BranchAbsent: true}, nil
		}
		return FetchResult{Remote: remote}, fmt.Errorf("failed to fetch %s from %s: %w", branch, remote, err)
	}
	return FetchResult{Remote: remote, Fetched: true}, nil
}

// isMissingRemoteRef reports whether a failed fetch failed only because the
// remote has no such branch. Git reports that as "couldn't find remote ref";
// every other failure is a remote that could not be read and must stay an
// error so a broken remote is never mistaken for an empty one.
func isMissingRemoteRef(err error) bool {
	return strings.Contains(err.Error(), "couldn't find remote ref")
}

// FastForwardBranch moves the local branch ref to the remote-tracking ref when
// that is a fast-forward (or when the local branch does not exist yet). It
// reports whether the ref moved; diverged branches are left alone so local
// work is never discarded.
func (g *Git) FastForwardBranch(branch string) (bool, error) {
	remoteRef, err := g.RemoteTrackingRef(branch)
	if err != nil {
		return false, err
	}
	if remoteRef == "" {
		return false, nil
	}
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

// PushBranch pushes the local branch to the resolved remote. It is a no-op when
// there is no remote or the local branch does not exist, so local-only work
// never touches the network.
func (g *Git) PushBranch(branch string) error {
	remote, err := g.remoteForBranch(branch)
	if err != nil {
		return err
	}
	if remote == "" {
		return nil
	}
	if _, err := g.ResolveCommit("refs/heads/" + branch); err != nil {
		return nil
	}
	refspec := fmt.Sprintf("refs/heads/%s:refs/heads/%s", branch, branch)
	if err := g.run("push", remote, refspec); err != nil {
		return fmt.Errorf("failed to push %s to %s: %w", branch, remote, err)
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
