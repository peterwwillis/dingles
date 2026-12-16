package commands

import "fmt"

// Output formats a command can render. The zero value means "the caller did not
// pass --format", which every command treats as the table renderer.
const (
	FormatTable = "table"
	FormatJSON  = "json"
)

// parseFormat validates a --format value.
//
// Decision 16 (docs/adrs/0016-format-is-always-validated.md) is that an unknown
// format is always an error,
// never a silent fallback to the table renderer: a CI script asking for json
// must not be handed a table and parse it as empty output. Commands that take
// --format therefore parse it before doing any work.
func parseFormat(value string) (string, error) {
	switch value {
	case "", FormatTable:
		return FormatTable, nil
	case FormatJSON:
		return FormatJSON, nil
	}
	return "", fmt.Errorf("unknown format %q (use %s or %s)", value, FormatTable, FormatJSON)
}
