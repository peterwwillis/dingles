// Package docs holds the command examples the generated agent documentation
// shows.
//
// The table is the single source of truth for two consumers: the generator
// writes the generated `.dingles/README.md` from it, and the e2e smoke suite
// runs each entry through the just-built CLI. That is the point — a generator
// can no longer advertise a command, flag or positional form that its own
// executable rejects. The incident behind this (dingles create --title,
// `dingles children`, `dingles ready 20`) was documentation drifting away from
// the parser with nothing to notice it.
package docs

// Placeholders an example may use in Argv. They are substituted by the smoke
// suite with real fixture values, and left as-is in the rendered documentation
// so the reader sees the shape rather than somebody's test data.
const (
	// PlaceholderID is an existing issue ID.
	PlaceholderID = "<id>"
	// PlaceholderID2 is a second, different existing issue ID.
	PlaceholderID2 = "<id2>"
	// PlaceholderPath is a readable file path.
	PlaceholderPath = "<path>"
)

// Example is one command example: how it is documented, and the argv that must
// be accepted by the same build.
type Example struct {
	// Display is the example as rendered (in backticks) in the generated docs.
	Display string
	// Argv is the command after "dingles". Placeholders are substituted by the
	// smoke suite.
	Argv []string
	// IDs is how many existing issue IDs the fixture must create (0, 1 or 2).
	IDs int
	// File is true when the example needs a readable file at PlaceholderPath.
	File bool
}

// Section is a titled group of examples.
type Section struct {
	Title    string
	Examples []Example
}

// Sections returns the documented examples, grouped as the generated README
// renders them.
//
// The forms here are deliberately conservative: only syntax the parser accepts
// today. When a command changes shape, the table, the generator output and the
// smoke suite change together — which is exactly what did not happen when
// `children` and a positional `ready` count were documented against a parser
// that had neither.
func Sections() []Section {
	return []Section{
		{
			Title: "Quick Start",
			Examples: []Example{
				{Display: "dingles ready", Argv: []string{"ready"}},
				{Display: `dingles create --description "Details" --priority 0 "Title"`,
					Argv: []string{"create", "--description", "Details", "--priority", "0", "Title"}},
				{Display: "dingles claim <id>", Argv: []string{"claim", PlaceholderID}, IDs: 1},
				{Display: "dingles assign <id> [user]", Argv: []string{"assign", PlaceholderID, "alice"}, IDs: 1},
				{Display: "dingles unassign <id>", Argv: []string{"unassign", PlaceholderID}, IDs: 1},
				{Display: `dingles update --comment "progress update" <id>`,
					Argv: []string{"update", "--comment", "progress update", PlaceholderID}, IDs: 1},
				{Display: `dingles close --reason "Done" <id>`,
					Argv: []string{"close", "--reason", "Done", PlaceholderID}, IDs: 1},
				{Display: "dingles update --status open <id>",
					Argv: []string{"update", "--status", "open", PlaceholderID}, IDs: 1},
			},
		},
		{
			Title: "Useful Commands",
			Examples: []Example{
				{Display: "dingles list", Argv: []string{"list"}},
				{Display: "dingles list --status open", Argv: []string{"list", "--status", "open"}},
				{Display: "dingles show <id>", Argv: []string{"show", PlaceholderID}, IDs: 1},
				{Display: "dingles show --format json <id>",
					Argv: []string{"show", "--format", "json", PlaceholderID}, IDs: 1},
				{Display: "dingles tree <id>", Argv: []string{"tree", PlaceholderID}, IDs: 1},
				{Display: "dingles dep add <id> <id2>",
					Argv: []string{"dep", "add", PlaceholderID, PlaceholderID2}, IDs: 2},
				{Display: `dingles create --from-file <path> "Title"`,
					Argv: []string{"create", "--from-file", PlaceholderPath, "Title"}, File: true},
				{Display: "dingles stats", Argv: []string{"stats"}},
				{Display: "dingles sync", Argv: []string{"sync"}},
				{Display: "dingles fetch", Argv: []string{"fetch"}},
			},
		},
	}
}
