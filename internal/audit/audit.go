// Package audit appends a line for every command that changed the issue store.
//
// Branch storage keeps no event log: the issue files live on their own branch,
// so .dingles/events.jsonl is deliberately not used. That left the postmortem
// of the 2026-11-11 incident (a commit deleted 94 tickets) unable to answer the
// first question anyone asks after tickets vanish — which command removed them.
// The audit log answers it.
//
// It is not part of the store and never read by a command: it lives inside the
// git directory, which no `git clean`, checkout or stash touches, so it
// survives exactly the events that destroy the issue working copy. Nothing
// depends on it, so a failure to write it must never fail a command.
package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// File is the log's name inside the git directory. It sits next to HEAD and
// refs/ rather than in .dingles/, because .dingles/issues is gitignored and one
// `git clean -xdf` from oblivion.
const File = "dingles-audit.jsonl"

// Version is the dingles build that wrote the entry. The command sets it once
// at startup; a stale installed binary is otherwise invisible in the log, and
// in the 2026-11-11 incident the binary predated the fix by 38 commits.
var Version = "dev"

// Entry is one command that changed the store. The counts describe the issue
// store at the moment the command ran, so a log reader can see the working copy
// thin out even when nobody was looking.
type Entry struct {
	Time    string   `json:"time"`
	Program string   `json:"program,omitempty"`
	PID     int      `json:"pid"`
	Dir     string   `json:"dir"`
	Argv    []string `json:"argv"`
	Event   string   `json:"event"`
	Detail  string   `json:"detail,omitempty"`
}

// Append writes entry to the log in gitDir, creating it if necessary.
//
// Entries are one JSON object per line, appended with a single write, so a
// crash loses the line it was writing and nothing else. The file is written
// 0644 and never rotated: it records commands, not ticket content, and a
// repository's whole history of them is small.
func Append(gitDir string, entry Entry) error {
	if gitDir == "" {
		return fmt.Errorf("audit log needs a git directory")
	}
	if entry.Time == "" {
		entry.Time = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if entry.Program == "" {
		entry.Program = Version
	}
	if entry.PID == 0 {
		entry.PID = os.Getpid()
	}
	if entry.Argv == nil {
		entry.Argv = os.Args
	}

	line, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("failed to encode audit entry: %w", err)
	}

	path := filepath.Join(gitDir, File)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return fmt.Errorf("failed to open %s: %w", path, err)
	}
	if _, err := file.Write(append(line, '\n')); err != nil {
		file.Close()
		return fmt.Errorf("failed to append to %s: %w", path, err)
	}
	return file.Close()
}
