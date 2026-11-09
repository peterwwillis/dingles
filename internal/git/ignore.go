package git

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// EnsureIgnoreEntries makes sure every entry is ignored by appending one block
// to the repository's .gitignore, and reports whether it changed the file.
//
// Entries already present (with or without a trailing slash) are left alone, so
// repeated calls are no-ops. The file is created when it does not exist.
func EnsureIgnoreEntries(gitignorePath string, entries ...string) (bool, error) {
	content, err := os.ReadFile(gitignorePath)
	if err != nil && !os.IsNotExist(err) {
		return false, fmt.Errorf("failed to read %s: %w", gitignorePath, err)
	}

	existing := make(map[string]bool, len(entries))
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		existing[strings.TrimSuffix(filepath.ToSlash(line), "/")] = true
	}

	var missing []string
	for _, entry := range entries {
		want := strings.TrimSuffix(filepath.ToSlash(entry), "/")
		if !existing[want] {
			missing = append(missing, want)
		}
	}
	if len(missing) == 0 {
		return false, nil
	}

	block := strings.Join(missing, "\n") + "\n"
	if len(content) > 0 {
		block = "# dingles issue storage cache\n" + block
		if !strings.HasSuffix(string(content), "\n") {
			block = "\n" + block
		}
	}

	if err := os.WriteFile(gitignorePath, append(content, []byte(block)...), 0644); err != nil {
		return false, fmt.Errorf("failed to write %s: %w", gitignorePath, err)
	}
	return true, nil
}
