package git

import (
	"fmt"
	"strings"
	"time"
)

// UntrackPaths removes paths from the index while leaving them on disk. It is
// the repair for a working copy that a commit swept into a code branch by
// mistake: the files stay, git simply stops tracking them.
//
// Callers must pass paths that are actually tracked; `git rm --cached` fails on
// a pathspec that matches nothing in the index, and that failure is reported
// rather than swallowed.
func (g *Git) UntrackPaths(paths ...string) error {
	if len(paths) == 0 {
		return nil
	}
	if _, err := g.output(append([]string{"rm", "-r", "--cached", "--quiet", "--"}, paths...)...); err != nil {
		return fmt.Errorf("failed to untrack %s: %w", strings.Join(paths, " "), err)
	}
	return nil
}

// BackupRef preserves commit under refs/dingles/backup/<name>-<timestamp> and
// returns the ref it created.
//
// Ref surgery is the one repair that can lose history, so dingles always leaves
// a named ref behind pointing at what it moved away from. The timestamp carries
// nanoseconds so two repairs in one second cannot overwrite each other's backup.
func (g *Git) BackupRef(name, commit string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("backup ref needs a name")
	}
	if strings.TrimSpace(commit) == "" {
		return "", fmt.Errorf("backup ref needs a commit")
	}
	ref := fmt.Sprintf("refs/dingles/backup/%s-%s",
		sanitizeRefPart(name), time.Now().UTC().Format("20060102T150405.000000000"))
	if _, err := g.output("update-ref", ref, commit); err != nil {
		return "", fmt.Errorf("failed to write backup ref %s: %w", ref, err)
	}
	return ref, nil
}

// sanitizeRefPart keeps a name usable as one component of a ref path.
func sanitizeRefPart(name string) string {
	replacer := strings.NewReplacer(
		"~", "-", "^", "-", ":", "-", "?", "-", "*", "-",
		"[", "-", "\\", "-", " ", "-", "..", "-",
	)
	sanitized := strings.Trim(replacer.Replace(name), "-/")
	if sanitized == "" {
		// A name made entirely of forbidden characters ("?", "*") would leave the
		// backup ref unnamed apart from its timestamp; keep a readable fallback.
		return "repair"
	}
	return sanitized
}
