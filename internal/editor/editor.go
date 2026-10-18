// Package editor resolves the EDITOR environment variable into a runnable
// command, following the POSIX convention: the first word is the program,
// the rest is argv.
package editor

import (
	"os/exec"
	"strings"
)

// Split turns an EDITOR string into a program name and its arguments.
//
// Words are split on unquoted whitespace; single quotes, double quotes, and
// backslash escapes are honored, so values like
//
//	sed -i 's/^priority: 1$/priority: 3/'
//
// are passed to sed as two arguments (-i and the script) rather than being
// mangled.
//
// Fallback: if splitting produces more than one word but the first word is
// not an executable in PATH, the entire string is treated as a single path.
// This preserves support for editors installed at locations containing
// spaces (e.g. "/Applications/Sublime Text.app/Contents/.../subl").
func Split(editor string) (program string, args []string) {
	fields := fields(editor)
	if len(fields) <= 1 {
		return editor, nil
	}
	if _, err := exec.LookPath(fields[0]); err != nil {
		// First word is not an executable; keep the whole string as one path.
		return editor, nil
	}
	return fields[0], fields[1:]
}

// fields splits s on unquoted whitespace, honoring single quotes, double
// quotes, and backslash escapes.
func fields(s string) []string {
	var (
		fields   []string
		cur      strings.Builder
		hasToken bool
		inSingle bool
		inDouble bool
		escape   bool
	)
	flush := func() {
		if hasToken {
			fields = append(fields, cur.String())
			cur.Reset()
			hasToken = false
		}
	}
	for _, r := range s {
		switch {
		case escape:
			cur.WriteRune(r)
			hasToken = true
			escape = false
		case r == '\\' && !inSingle:
			escape = true
		case r == '\'' && !inDouble:
			inSingle = !inSingle
			hasToken = true
		case r == '"' && !inSingle:
			inDouble = !inDouble
			hasToken = true
		case (r == ' ' || r == '\t' || r == '\n' || r == '\r') && !inSingle && !inDouble:
			flush()
		default:
			cur.WriteRune(r)
			hasToken = true
		}
	}
	flush()
	return fields
}
