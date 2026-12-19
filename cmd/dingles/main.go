package main

import (
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"peterw.io/dingles/internal/audit"
	"peterw.io/dingles/internal/commands"
	"peterw.io/dingles/internal/docs"
	"peterw.io/dingles/internal/editor"
	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/store"
	"peterw.io/dingles/internal/types"
)

const dinglesDir = ".dingles"

var version = "dev"

var (
	flagQuiet       bool
	flagVerbose     bool
	flagDebug       bool
	flagFormat      string
	flagNoGit       bool
	flagAutoCommit  bool
	flagForce       bool
	flagDryRun      bool
	flagMode        string
	flagPriority    int
	flagType        string
	flagAssignee    string
	flagParent      string
	flagDependsOn   string
	flagTags        string
	flagDescription string
	flagTitle       string
	flagStatus      string
	flagReason      string
	flagAgents      bool
	flagShared      bool
	flagEdit        bool
	flagSync        bool
	flagComment     string
	flagCommentFile string
	flagFromFile    string
	flagAuthor      string

	flagClearDescription bool
	flagClearParent      bool
	flagClearDependsOn   bool
	flagNone             bool

	// Ownership conditions shared by the mutating commands.
	flagIfUnassigned  bool
	flagExpectVersion int

	// aliasVerb is the verb the lifecycle aliases (close, open) report with:
	// they run the update path, but the user asked for a transition.
	aliasVerb string
)

// actionVerb is the verb for "<verb> issue <id>" output, so an alias names the
// transition the user asked for while update keeps its own wording.
func actionVerb(fallback string) string {
	if aliasVerb != "" {
		return aliasVerb
	}
	return fallback
}

var (
	stdout io.Writer = os.Stdout
	stderr io.Writer = os.Stderr
)

func debug(format string, args ...interface{}) {
	if flagDebug {
		fmt.Fprintf(stderr, "[DEBUG] "+format+"\n", args...)
	}
}

func verbose(format string, args ...interface{}) {
	if flagVerbose || flagDebug {
		fmt.Fprintf(stderr, "[VERBOSE] "+format+"\n", args...)
	}
}

func info(format string, args ...interface{}) {
	fmt.Fprintf(stdout, format+"\n", args...)
}

func warn(format string, args ...interface{}) {
	fmt.Fprintf(stderr, "[WARN] "+format+"\n", args...)
}

func errorMsg(format string, args ...interface{}) {
	fmt.Fprintf(stderr, "[ERROR] "+format+"\n", args...)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// finishChange applies the --sync flag or points out that issue changes are
// still local. It runs after every mutating command.
//
// Which git home the changes belong to depends on the storage mode: current
// mode commits them with the code on the working branch, branch mode commits
// them to the dedicated storage branch.
func finishChange(cli *commands.CLI) {
	if flagSync {
		if err := cli.SyncIssues("dingles: sync changes"); err != nil {
			warn("Sync failed: %v", err)
		} else {
			info("Changes synced")
		}
		return
	}

	pending, err := cli.HasPendingChanges()
	if err != nil {
		debug("failed to check for uncommitted issue changes: %v", err)
		return
	}
	if pending {
		showSyncWarning(cli)
	}
}

// showSyncWarning says what "local" costs. In branch mode the only copy of the
// change is .dingles/issues, which is gitignored: a `git clean -xdf` or a fresh
// clone deletes it. Saying that is the whole point of the warning, so it names
// the consequence and the command instead of assuming the user knows what a
// storage branch is.
func showSyncWarning(cli *commands.CLI) {
	mode, err := cli.StorageMode()
	if err == nil && mode == types.ModeBranch {
		fmt.Fprintln(stderr, "Warning: Issue changes are local.")
		fmt.Fprintln(stderr, "  the change exists only in .dingles/issues, which is gitignored: `git clean -xdf` or a fresh clone deletes it")
		fmt.Fprintln(stderr, "  fix:  run `dingles sync` (commit and push), or set \"auto_commit\": true in .dingles/config.json")
		return
	}
	fmt.Fprintln(stderr, "Warning: Issue changes are local. Use --commit (or --sync), or commit .dingles/ yourself.")
}

// cmdSync stores pending issue changes in their git home and pushes them, for
// every storage mode. It is the standalone spelling of `--sync`: before it
// existed, "commit and push what is pending" had no command, so advice about
// uncommitted issues could only point at re-running whichever command created
// them.
func cmdSync() error {
	flagSyncCmd := flag.NewFlagSet("sync", flag.ExitOnError)
	flagSyncCmd.Usage = func() {
		fmt.Println("Usage: dingles sync")
		fmt.Println("\nCommit pending issue changes to their git home and push them to the remote.")
		fmt.Println("In branch mode that is the issues branch; in current mode it is the branch")
		fmt.Println("you are working on. A repository with no remote is a no-op after the commit.")
	}
	parseCommandArgs(flagSyncCmd, os.Args[2:])

	if err := requirePositionals(flagSyncCmd, 0, "no arguments"); err != nil {
		return err
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	pending, err := cli.HasPendingChanges()
	if err != nil {
		return err
	}
	if err := cli.SyncIssues("dingles: sync changes"); err != nil {
		return err
	}

	if !pending {
		info("Nothing to sync: issue storage is already committed")
		return nil
	}
	mode, _ := cli.StorageMode()
	if mode == types.ModeBranch {
		info("Issue changes committed to the storage branch and pushed where a remote is configured")
		return nil
	}
	info("Issue changes committed to the working branch and pushed where a remote is configured")
	return nil
}

// cmdConfig publishes the configuration schema for this build and, with
// --check, compares the repository's file with it.
//
// It exists because `doctor --fix` deliberately never rewrites an existing
// config, which left the repair advice pointing at no description of the target
// format: the user was told to fix the file by hand with no way to learn what
// "correct" looks like. The schema comes from the same constants and
// documentation map that write config.json, so it cannot drift.
// cmdFetch brings the issue store up to date with its remote on demand. It is
// the explicit form of the fetch ticket-changing commands do when auto_fetch is
// enabled: read-only commands never touch the network, so this (and `dingles
// sync`) is how a read learns about ticket changes made elsewhere.
func cmdFetch() error {
	flagFetch := flag.NewFlagSet("fetch", flag.ExitOnError)
	flagFetch.Usage = func() {
		fmt.Println("Usage: dingles fetch")
		fmt.Println("\nFetch issue changes from the remote now, whatever auto_fetch says.")
		fmt.Println("\nIn branch mode the storage branch is fetched, fast-forwarded when that is safe,")
		fmt.Println("and the local issue files are updated from it. In current mode issues live on")
		fmt.Println("the working branch, so only its remote-tracking ref is fetched.")
	}
	parseCommandArgs(flagFetch, os.Args[2:])

	if err := requirePositionals(flagFetch, 0, "no arguments"); err != nil {
		return err
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	outcome, err := cli.Fetch()
	if err != nil {
		return err
	}
	switch {
	case outcome.Remote == "":
		info("No remote is configured: issue storage is local only")
	case outcome.BranchAbsent:
		info("The remote %s has no %q branch yet: nothing to fetch", outcome.Remote, outcome.Branch)
	case outcome.WorkingBranch:
		info("Fetched the %q branch from %s into its remote-tracking ref; current mode keeps issues on the working branch, so merge it with git", outcome.Branch, outcome.Remote)
	case outcome.Moved:
		info("Fetched the %q branch from %s and fast-forwarded the local branch", outcome.Branch, outcome.Remote)
	default:
		info("Fetched the %q branch from %s", outcome.Branch, outcome.Remote)
	}
	return nil
}

func cmdConfig() error {
	flagConfig := flag.NewFlagSet("config", flag.ExitOnError)
	schema := flagConfig.Bool("schema", false, "Print the config schema for this build (the default)")
	check := flagConfig.Bool("check", false, "Compare .dingles/config.json with this build's schema")
	format := flagConfig.String("format", "text", "Output format: text or json")
	flagConfig.Usage = func() {
		fmt.Println("Usage: dingles config [--schema] [--check] [--format text|json]")
		fmt.Println("\nWith no options, prints the schema this build writes. Neither form changes anything.")
	}
	parseCommandArgs(flagConfig, os.Args[2:])

	if err := requirePositionals(flagConfig, 0, "no arguments"); err != nil {
		return err
	}
	if *schema && *check {
		return fmt.Errorf("--schema and --check are different questions: run one of them")
	}
	switch {
	case *check:
		return printConfigInventory(*format)
	default:
		return printConfigSchema(*format)
	}
}

// printConfigSchema renders every key this build writes.
func printConfigSchema(format string) error {
	keys := types.ConfigSchema()
	if format == "json" {
		doc := struct {
			Version       string               `json:"schema_version"`
			Documentation string               `json:"documented_in"`
			Keys          []types.ConfigKeyDoc `json:"keys"`
		}{
			Version:       fmt.Sprint(types.CurrentSchemaVersion),
			Documentation: ".dingles/config.json (_documentation block)",
			Keys:          keys,
		}
		data, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to marshal JSON: %w", err)
		}
		fmt.Println(string(data))
		return nil
	}

	fmt.Printf("Config schema for dingles %s (schema_version %s)\n\n", version, fmt.Sprint(types.CurrentSchemaVersion))
	out := os.Stdout
	for _, key := range keys {
		fmt.Fprintf(out, "%s (%s, default %s)\n", key.Name, key.Type, key.Default)
		if len(key.Allowed) > 0 {
			fmt.Fprintf(out, "  allowed: %s\n", strings.Join(key.Allowed, ", "))
		}
		fmt.Fprintf(out, "  %s\n\n", key.Meaning)
	}
	fmt.Println("The same text is embedded in .dingles/config.json as its _documentation block.")
	fmt.Println("To bring an existing file to this format: dingles doctor --upgrade --fix")
	return nil
}

// printConfigInventory compares the repository's config file with this build's
// schema: present, missing, unknown and legacy keys.
func printConfigInventory(format string) error {
	wd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get working directory: %w", err)
	}
	repoRoot, err := git.FindRepoRoot(wd)
	if err != nil {
		return fmt.Errorf("failed to find git repository: %w", err)
	}
	configFile := filepath.Join(repoRoot, dinglesDir, "config.json")
	data, err := os.ReadFile(configFile)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("dingles not initialized: %s does not exist (run 'dingles init')", configFile)
		}
		return fmt.Errorf("failed to read %s: %w", configFile, err)
	}

	inventory, err := types.InspectConfigFile(filepath.Join(dinglesDir, "config.json"), data)
	if err != nil {
		return err
	}

	if format == "json" {
		doc := struct {
			Path          string   `json:"path"`
			SchemaVersion int      `json:"schema_version"`
			Current       bool     `json:"current"`
			Position      string   `json:"position"`
			Present       []string `json:"present"`
			Missing       []string `json:"missing"`
			Unknown       []string `json:"unknown"`
			Legacy        []string `json:"legacy"`
			HasDocBlock   bool     `json:"has_documentation_block"`
			Remedy        string   `json:"remedy,omitempty"`
		}{
			Path:          inventory.Path,
			SchemaVersion: inventory.SchemaVersion,
			Current:       inventory.Position == types.SchemaCurrent,
			Position:      configPositionName(inventory.Position),
			Present:       emptyIfNil(inventory.Present),
			Missing:       emptyIfNil(inventory.Missing),
			Unknown:       emptyIfNil(inventory.Unknown),
			Legacy:        emptyIfNil(inventory.Legacy),
			HasDocBlock:   inventory.HasDocBlock,
		}
		if inventory.Position != types.SchemaCurrent || len(inventory.Missing) > 0 || len(inventory.Legacy) > 0 || !inventory.HasDocBlock {
			doc.Remedy = "dingles doctor --upgrade --fix"
		}
		data, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to marshal JSON: %w", err)
		}
		fmt.Println(string(data))
		return nil
	}

	fmt.Printf("%s: schema_version %d (%s of this build's %d)\n",
		inventory.Path, inventory.SchemaVersion, configPositionName(inventory.Position), types.CurrentSchemaVersion)
	printKeyList("present", inventory.Present)
	printKeyList("missing", inventory.Missing)
	printKeyList("unknown", inventory.Unknown)
	printKeyList("legacy", inventory.Legacy)
	if inventory.HasDocBlock {
		fmt.Println("documentation block: present")
	} else {
		fmt.Println("documentation block: missing")
	}

	upToDate := inventory.Position == types.SchemaCurrent && len(inventory.Missing) == 0 &&
		len(inventory.Legacy) == 0 && inventory.HasDocBlock
	if upToDate {
		fmt.Println("\nThis file matches the format this build writes.")
		return nil
	}
	fmt.Println("\nfix: dingles doctor --upgrade --fix   (additive: existing values and unknown keys are preserved)")
	return nil
}

func printKeyList(label string, keys []string) {
	if len(keys) == 0 {
		fmt.Printf("%-8s none\n", label+":")
		return
	}
	fmt.Printf("%-8s %s\n", label+":", strings.Join(keys, ", "))
}

func configPositionName(position types.SchemaPosition) string {
	switch position {
	case types.SchemaNewer:
		return "newer"
	case types.SchemaCurrent:
		return "current"
	default:
		return "older"
	}
}

func emptyIfNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// textFromFlags resolves a long-text option that can be given inline or read
// from a file. The file form exists because agents routinely pass
// multi-paragraph text that breaks shell quoting and hits argument-length
// limits; a path of "-" reads stdin so a heredoc can be piped in.
//
// Giving both forms is an error rather than a silent precedence rule, so
// content is never dropped unnoticed. Trailing newlines are trimmed so files
// written by editors or heredocs do not append a blank line.
func textFromFlags(inline, filePath, inlineFlag, fileFlag string) (string, error) {
	if filePath == "" {
		return inline, nil
	}
	if inline != "" {
		return "", fmt.Errorf("%s and %s are mutually exclusive", inlineFlag, fileFlag)
	}

	if filePath == "-" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", fmt.Errorf("failed to read %s from stdin: %w", fileFlag, err)
		}
		return strings.TrimRight(string(data), "\r\n"), nil
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", fmt.Errorf("%s: %w", fileFlag, err)
	}
	return strings.TrimRight(string(data), "\r\n"), nil
}

func editInEditor(content string) (string, error) {
	editorValue := os.Getenv("EDITOR")
	if editorValue == "" {
		editorValue = "vi"
	}

	tmpfile, err := os.CreateTemp("", "dingles-edit-*")
	if err != nil {
		return "", fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpPath := tmpfile.Name()
	defer os.Remove(tmpPath)

	if _, err := tmpfile.WriteString(content); err != nil {
		tmpfile.Close()
		return "", fmt.Errorf("failed to write to temp file: %w", err)
	}
	tmpfile.Close()

	program, editorArgs := editor.Split(editorValue)
	cmd := exec.Command(program, append(editorArgs, tmpPath)...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("editor exited with error: %w", err)
	}

	edited, err := os.ReadFile(tmpPath)
	if err != nil {
		return "", fmt.Errorf("failed to read edited file: %w", err)
	}

	return string(edited), nil
}

// currentAuthor is the identity recorded on comments: $USER, or "unknown"
// when the environment does not say.
func currentAuthor() string {
	if user := os.Getenv("USER"); user != "" {
		return user
	}
	return "unknown"
}

// Editor form sections.
//
// Each editing session renders a form whose sections are delimited by markers
// that embed a random seed, for example:
//
//	<<<DINGLES 9f3c1a77:title>>>
//
// The seed makes markers unforgeable within a session: text pasted into a
// section (a stack trace containing "comment:", say) can never be mistaken
// for the start of the next section. The previous parser searched the whole
// buffer for substrings like "comment:", which meant every untouched
// `create --edit` stored the entire remainder of the form as the description.
const (
	editorMarkerPrefix = "<<<DINGLES "
	editorMarkerSuffix = ">>>"
)

// editorSections lists the sections a form may contain, in render order.
var editorSections = []string{
	"title", "type", "priority", "assignee", "parent",
	"depends_on", "tags", "description", "comment",
}

func isEditorSection(name string) bool {
	for _, known := range editorSections {
		if known == name {
			return true
		}
	}
	return false
}

func newEditorSeed() (string, error) {
	buf := make([]byte, 8)
	if _, err := crand.Read(buf); err != nil {
		return "", fmt.Errorf("failed to generate editor marker: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func editorMarker(seed, section string) string {
	return editorMarkerPrefix + seed + ":" + section + editorMarkerSuffix
}

// renderEditorForm builds the editable text. Every section is always present;
// the caller prepopulates values from flags or from the issue being updated,
// so the form always shows the state an edit would produce.
func renderEditorForm(title, description, issueType, assignee, parent string, priority int, dependsOn, tags []string, seed string) string {
	var b strings.Builder
	b.WriteString("# Editing a dingles issue.\n")
	b.WriteString("# Each section begins with a <<<DINGLES ...>>> marker line. Leave the markers alone.\n")
	b.WriteString("# To clear a section, delete its contents but keep its marker.\n")
	b.WriteString("# To leave a field unchanged, delete the whole section, marker included.\n")
	b.WriteString("# Lines starting with '#' above the first marker are ignored.\n\n")

	section := func(name, value string) {
		b.WriteString(editorMarker(seed, name))
		b.WriteString("\n")
		b.WriteString(value)
		b.WriteString("\n\n")
	}

	section("title", title)
	section("type", issueType)
	section("priority", strconv.Itoa(priority))
	section("assignee", assignee)
	section("parent", parent)
	section("depends_on", strings.Join(dependsOn, ", "))
	section("tags", strings.Join(tags, ", "))
	section("description", description)
	section("comment", "")

	return b.String()
}

// parseEditorSections splits edited text into section bodies. A section is
// present as soon as its own marker line appears; its body is every line up to
// the next marker. Text before the first marker is ignored.
func parseEditorSections(content, seed string) map[string]string {
	sections := make(map[string]string)
	prefix := editorMarkerPrefix + seed + ":"
	current := ""
	var body []string

	flush := func() {
		if current == "" {
			return
		}
		value := strings.Join(body, "\n")
		value = strings.TrimRight(value, "\r\n")
		value = strings.TrimPrefix(value, "\r\n")
		sections[current] = value
	}

	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimRight(raw, "\r")
		if strings.HasPrefix(line, prefix) && strings.HasSuffix(line, editorMarkerSuffix) {
			name := strings.TrimSuffix(strings.TrimPrefix(line, prefix), editorMarkerSuffix)
			if isEditorSection(name) {
				flush()
				current = name
				body = nil
				continue
			}
		}
		if current != "" {
			body = append(body, line)
		}
	}
	flush()

	return sections
}

// splitCSV splits a comma-separated section value into trimmed, non-empty
// entries. An empty value yields no entries, which is how a cleared
// depends_on or tags section is expressed.
func splitCSV(value string) []string {
	// The result is never nil: callers rely on "present but empty" to mean
	// "clear this list", which nil cannot express.
	out := []string{}
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func parseIssueFromEditor(title, description, issueType, assignee, parent string, priority int, dependsOn, tags []string) (string, string, string, string, string, int, []string, []string, string, error) {
	seed, err := newEditorSeed()
	if err != nil {
		return "", "", "", "", "", 0, nil, nil, "", err
	}

	template := renderEditorForm(title, description, issueType, assignee, parent, priority, dependsOn, tags, seed)

	content, err := editInEditor(template)
	if err != nil {
		return "", "", "", "", "", 0, nil, nil, "", err
	}

	sections := parseEditorSections(content, seed)

	newTitle := title
	if value, ok := sections["title"]; ok {
		newTitle = strings.TrimSpace(value)
	}

	newType := issueType
	if value, ok := sections["type"]; ok && strings.TrimSpace(value) != "" {
		newType = strings.TrimSpace(value)
	}
	if !types.IssueType(newType).IsValid() {
		return "", "", "", "", "", 0, nil, nil, "", fmt.Errorf("invalid type %q (valid values: task, bug, epic)", newType)
	}

	newPriority := priority
	if value, ok := sections["priority"]; ok && strings.TrimSpace(value) != "" {
		parsed, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return "", "", "", "", "", 0, nil, nil, "", fmt.Errorf("invalid priority %q: expected a number from 0 to 4", value)
		}
		if parsed < int(types.PriorityP0) || parsed > int(types.PriorityP4) {
			return "", "", "", "", "", 0, nil, nil, "", fmt.Errorf("invalid priority %d: expected a number from 0 to 4", parsed)
		}
		newPriority = parsed
	}

	newAssignee := assignee
	if value, ok := sections["assignee"]; ok {
		newAssignee = strings.TrimSpace(value)
	}

	newParent := parent
	if value, ok := sections["parent"]; ok {
		newParent = strings.TrimSpace(value)
	}

	newDependsOn := dependsOn
	if value, ok := sections["depends_on"]; ok {
		newDependsOn = splitCSV(value)
	}

	newTags := tags
	if value, ok := sections["tags"]; ok {
		newTags = splitCSV(value)
	}

	newDescription := description
	if value, ok := sections["description"]; ok {
		newDescription = value
	}

	newComment := ""
	if value, ok := sections["comment"]; ok {
		newComment = strings.TrimSpace(value)
	}

	return newTitle, newType, newAssignee, newParent, newDescription, newPriority, newDependsOn, newTags, newComment, nil
}

var (
	showVersion bool
)

func parseGlobalFlagsAndFilter() (showHelp bool, helpCmd string) {
	var remaining []string
	seenCommand := false

	for i := 1; i < len(os.Args); i++ {
		arg := os.Args[i]

		if !seenCommand {
			switch arg {
			case "-h", "--help":
				if i == 1 || (i == 2 && (os.Args[1] == "-h" || os.Args[1] == "--help" || os.Args[1] == "-V" || os.Args[1] == "--version" || os.Args[1] == "-v" || os.Args[1] == "--verbose" || os.Args[1] == "-d" || os.Args[1] == "--debug" || os.Args[1] == "--no-git")) {
					showHelp = true
					continue
				}
			case "-V", "--version":
				showVersion = true
				continue
			case "-v", "--verbose":
				flagVerbose = true
				continue
			case "-d", "--debug":
				flagDebug = true
				flagVerbose = true
				continue
			case "--no-git":
				flagNoGit = true
				continue
			case "-q", "--quiet":
				flagQuiet = true
				continue
			case "--mode":
				if i+1 < len(os.Args) {
					flagMode = os.Args[i+1]
					i++
					continue
				}
			case "help":
				showHelp = true
				// Find the help topic relative to the help word's actual
				// position, not os.Args[2]: a global flag may precede the
				// command word ('dingles --no-git help reopen').
				for j := i + 1; j < len(os.Args); j++ {
					tok := os.Args[j]
					if tok == "--mode" {
						j++ // skip --mode's value
						continue
					}
					if !strings.HasPrefix(tok, "-") {
						helpCmd = tok
					}
					break
				}
				continue
			}
		}

		if !seenCommand && !strings.HasPrefix(arg, "-") {
			seenCommand = true
		}

		remaining = append(remaining, arg)
	}

	os.Args = append([]string{os.Args[0]}, remaining...)
	return
}

func showCommandHelp(cmd string) {
	switch cmd {
	case "init":
		fmt.Print(`Usage: dingles init [options]

Initialize dingles in the current directory. Creates .dingles/config.json
(documented, editable, and used as the live configuration), the issue
storage, and git hooks.

Options:
  --agents        Create or update AGENTS.md with dingles instructions for AI agents
  --mode string   Storage mode: "current" or "branch" (default: current)
                    current  issue files live on the branch you work on
                    branch   issue files live on a dedicated branch
                             (issues_branch, default "issues"); that branch is
                             never checked out and your working branch stays clean

  Re-running init keeps an existing config; pass --mode explicitly to change it,
  or run 'dingles doctor --upgrade --fix' to migrate an older file to the
  current format (additive: existing values and unknown keys are preserved).

Example:
  dingles init
  dingles init --agents
  dingles init --mode branch
`)
	case "config":
		fmt.Print(`Usage: dingles config [--schema] [--check] [--format text|json]

Describe the configuration format this binary writes, and what the repository's
config.json looks like next to it.

Options:
  --schema        Print every documented key with its type, allowed values,
                  default and meaning (the default action)
  --check         Compare .dingles/config.json with this build's schema: which
                  keys are present, missing, unknown or legacy
  --format string Output format: text or json (default "text")

Neither form writes anything. The remedy for a missing key is
'dingles doctor --upgrade --fix' (additive: every existing value and every
unknown key is preserved).

Example:
  dingles config --schema
  dingles config --check
`)
	case "sync":
		fmt.Print(`Usage: dingles sync

Commit pending issue changes to their git home and push them.

In branch mode the git home is the storage branch (issues_branch), which is
never checked out; in current mode it is the branch you are working on. A
repository with no remote commits and stops there. This is the standalone form
of the --sync flag every mutating command accepts.

In branch mode sync fetches the storage branch and fast-forwards it when that
is safe before committing, so the commit can be pushed as a fast-forward.

Example:
  dingles sync
`)
	case "fetch":
		fmt.Print(`Usage: dingles fetch

Fetch issue changes from the remote now, whatever auto_fetch says.

Read-only commands (list, show, ready, tree, stats) never touch the network:
they read the local issue files. This command and 'dingles sync' are how local
issue files learn about changes pushed from another machine.

In branch mode the storage branch is fetched, fast-forwarded when that is safe,
and the local issue files are updated from it. In current mode issues live on
the working branch, so only its remote-tracking ref is fetched and the merge is
your git workflow.

Example:
  dingles fetch
`)
	case "create":
		fmt.Print(`Usage: dingles create [options] <title>

Create a new issue with the given title.

Options:
  --description string   Issue description
  --from-file string     Read the description from file ('-' for stdin)
  --type string         Issue type (task, bug, epic) (default "task")
  --priority int        Priority (0-4, lower is higher) (default 1)
  --assignee string     Assignee
  --parent string       Parent issue ID
  --depends-on string   Comma-separated dependency IDs
  --tags string         Comma-separated tags
  --commit              Auto-commit changes
  --edit                Open editor to edit full issue

Example:
  dingles create --priority 0 "Important task"
  dingles create --type bug "Fix login bug"
  dingles create --edit "Issue with full details"
  dingles create --from-file notes.md "Issue with a long description"
`)
	case "list":
		fmt.Print(`Usage: dingles list [options]

List all issues (closed items are hidden by default).

Options:
  --status string       Filter by status (open, in_progress, blocked, closed)
  --type string         Filter by type (task, bug, epic)
  --all                 Include closed items
  --format string       Output format (table, json) (default "table")

Example:
  dingles list
  dingles list --all
  dingles list --status open
  dingles list --type bug --format json
`)
	case "show":
		fmt.Print(`Usage: dingles show [options] <issue-id>

Show detailed information about an issue: every field it holds, including the
version, the content hash and the comment IDs.

A dependency that no longer exists is reported as a warning on stderr and does
not fail the command: the ticket still prints.

Options:
  --format string   Output format (table, json) (default "table")

Example:
  dingles show ding-abc123
  dingles show --format json ding-abc123
`)
	case "edit":
		fmt.Print(`Usage: dingles edit [options] <issue-id>

Edit an issue in your $EDITOR. This is a shorthand for
'dingles update <issue-id> --edit'; all update options also apply.

Example:
  dingles edit ding-abc123
  dingles edit --comment "re-prioritized" ding-abc123
`)
	case "update":
		fmt.Print(`Usage: dingles update [options] <issue-id>

Update an existing issue.

Options:
  --description string    New description
  --from-file string      Read the new description from file ('-' for stdin)
  --assignee string       New assignee
  --priority int          New priority (0-4)
  --status string         New status (open, in_progress, blocked, closed)
  --depends-on string     Comma-separated dependency IDs (an empty value
                          clears them)
  --clear-description     Empty the description
  --clear-parent          Detach the issue from its parent
  --clear-depends-on      Remove every dependency
  --comment string        Add a comment
  --comment-file string   Read the comment from file ('-' for stdin)
  --author string         Comment author (defaults to $USER)
  --if-unassigned         Refuse if the issue already has an assignee
  --expect-version int    Refuse unless the issue is at this version
  --commit                Auto-commit changes
  --force                 Take the issue over even if someone else holds it
  --edit                  Open editor to edit full issue

An empty value means "unchanged" for every text field, so emptying one is an
explicit flag; the --edit form clears a field by emptying its section.

Example:
  dingles update --priority 0 ding-abc123
  dingles update --status in_progress ding-abc123
  dingles update --status blocked ding-abc123
  dingles update --status open ding-abc123
  dingles update --edit ding-abc123
  dingles update --from-file design.md ding-abc123

Note: --from-file replaces the description; use --comment-file for comments.
`)
	case "close":
		fmt.Print(`Usage: dingles close [options] <issue-id>

Close an issue. This is a shorthand for
'dingles update --status closed <issue-id>': every update option applies and
means the same thing here.

Options:
  --reason string         Reason for closing (recorded as closed_reason)
  --from-file string      Read the new description from file ('-' for stdin)
  --if-unassigned         Refuse if the issue already has an assignee
  --expect-version int    Refuse unless the issue is at this version
  --commit                Auto-commit changes
  --force                 Close it even if someone else holds it

Example:
  dingles close --reason "Fixed" ding-abc123
  dingles close --force --reason "same reason, earlier holder" ding-abc123

A conflicting --status (close --status open) is an error: the alias already
sets the status.
`)
	case "open":
		fmt.Print(`Usage: dingles open [options] <issue-id>

Reopen an issue. This is a shorthand for
'dingles update --status open <issue-id>': every update option applies and
means the same thing here.

Options:
  --comment string        Add a comment while reopening
  --assignee string       New assignee
  --priority int          New priority (0-4)
  --commit                Auto-commit changes
  --force                 Take the issue over even if someone else holds it

Example:
  dingles open ding-abc123
  dingles open --comment "still reproducible" ding-abc123

A conflicting --status (open --status closed) is an error: the alias already
sets the status.
`)
	case "reopen":
		fmt.Print(`Usage: dingles open <issue-id>

The 'reopen' command has been removed. Issue state now goes through
'dingles update --status <status>', so any lifecycle transition is one
command: closed -> open, in_progress -> open, open -> blocked, etc.

'dingles open <issue-id>' is the shorthand for 'dingles update --status open'.

Example:
  dingles update --status open ding-abc123
`)
	case "assign":
		fmt.Print(`Usage: dingles assign [options] <issue-id> [user]

Set who holds an issue.

  dingles assign <issue-id>          assign to yourself
  dingles assign <issue-id> <user>   assign to that user
  dingles assign --none <issue-id>   unassign
  dingles unassign <issue-id>        same as --none

Options:
  --none                 Unassign the issue
  --if-unassigned        Refuse if the issue already has an assignee
  --expect-version int   Refuse unless the issue is at this version
  --commit               Auto-commit changes
  --sync                 Commit and push changes
  --force                Take the issue over even if someone else holds it

Assigning changes the holder, not the status: 'dingles claim' is assignment
to yourself plus the in_progress transition.

Example:
  dingles assign ding-abc123
  dingles assign ding-abc123 alice
  dingles unassign ding-abc123
`)
	case "unassign":
		fmt.Print(`Usage: dingles unassign [options] <issue-id>

Unassign an issue. This is the alias of 'dingles assign --none <issue-id>':
every assign option applies.

Example:
  dingles unassign ding-abc123
`)
	case "claim":
		fmt.Print(`Usage: dingles claim [options] <issue-id>

Claim an issue: assign it to yourself and move it to in_progress.

Options:
  --assignee string      Assignee (default: current user)
  --comment string       Add a comment with the claim
  --comment-file string  Read comment from file ('-' for stdin)
  --from-file string     Read the claim comment from file ('-' for stdin)
  --author string        Comment author (defaults to $USER)
  --if-unassigned        Refuse if the issue already has an assignee
  --expect-version int   Refuse unless the issue is at this version
  --commit               Auto-commit changes
  --sync                 Commit and push changes
  --force                Take the issue over even if someone else holds it

Example:
  dingles claim ding-abc123
  dingles claim --assignee john ding-abc123
  dingles claim --comment "Starting implementation" ding-abc123
  dingles claim --from-file plan.md ding-abc123
`)
	case "ready":
		fmt.Print(`Usage: dingles ready [options]

List issues with no open dependencies (ready to work on).

Options:
  --format string   Output format (table, json) (default "table")
  --quiet           Don't print anything if no issues

Example:
  dingles ready
  dingles ready --format json
`)
	case "doctor":
		fmt.Print(`Usage: dingles doctor [options]

Repair the problems 'dingles status' reports. Doctor never pushes.

Options:
  --fix            Apply the routine repairs: add the missing .gitignore
                   entries, untrack the issue working copy (the files stay on
                   disk), rewrite an old config.json, remove a stray
                   events.jsonl
  --fix-branches   Also repair the storage branch: create it when it is
                   missing, and make it issues-only when an older version left
                   code files on it. The previous tip is saved as
                   refs/dingles/backup/<branch>-<timestamp>. Implies --fix.

Without flags, doctor reports what it would do and changes nothing.

Example:
  dingles doctor
  dingles doctor --fix
  dingles doctor --fix --fix-branches
`)
	case "status":
		fmt.Print(`Usage: dingles status [options]

Report the health of the issue storage: the storage mode and branch, and every
problem found with the repair for it. Read-only: issues, refs and the working
tree are never touched. For the repairs themselves, use 'dingles doctor'.

Finding a problem is not a failure: status exits 0 whenever it produced the
report, and 1 only when it could not. Pass --strict to make findings a
non-zero exit, which is what CI usually wants.

Options:
  --format string   Output format (table, json) (default "table")
  --strict         Exit non-zero when the report has findings

Example:
  dingles status
  dingles status --format json
  dingles status --strict
`)
	case "stats":
		fmt.Print(`Usage: dingles stats [options]

Show statistics about issues: total, open, in progress, blocked and closed.

Options:
  --format string   Output format (table, json) (default "table")

Example:
  dingles stats
  dingles stats --format json
`)
	case "dep":
		fmt.Print(`Usage: dingles dep <add|remove> <child-id> <parent-id> [options]

Add or remove dependencies between issues.

Subcommands:
  add     Add a dependency (child depends on parent)
  remove  Remove a dependency

Options:
  --commit   Auto-commit changes

Example:
  dingles dep add child-issue parent-issue
  dingles dep remove child-issue parent-issue
`)
	case "tree":
		fmt.Print(`Usage: dingles tree [options] [issue-id]

Show the ticket tree: children nested beneath their parent, then the tickets a
parent blocks, each drawn once with later references shown as "→ ding-x (see
above)". Closed tickets are left out unless --closed is given.

With an issue-id, the tree starts from that issue; a non-existent one is an
error.

Options:
  --closed   Include closed issues in the tree
  --all      Alias for --closed

Example:
  dingles tree
  dingles tree --closed
  dingles tree ding-abc123
`)
	case "delete":
		fmt.Print(`Usage: dingles delete [options] <issue-id>

Delete an issue.

Deleting a ticket another ticket depends on, or a parent with children, is
refused until you say what happens to those references (decision 22):

  --update-deps          drop the references, rewriting the tickets that hold
                         them
  --allow-dangling-refs  delete anyway and leave the references broken
  --allow-orphans        let children lose the parent they name

--force is not one of them: it settles who may delete the ticket, never what
happens to the references into it.

Options:
  --if-unassigned         Refuse if the issue already has an assignee
  --expect-version int    Refuse unless the issue is at this version
  --update-deps           Drop the references other tickets hold into this one
  --allow-dangling-refs   Delete it anyway, leaving those references broken
  --allow-orphans         Delete it even though children name it as their parent
  --commit                Auto-commit changes
  --sync                  Commit and push changes
  --force                 Delete it even if someone else holds it

Example:
  dingles delete ding-abc123
  dingles delete --update-deps ding-abc123
`)
	case "compact":
		fmt.Print(`Usage: dingles compact [options]

Remove closed issues from issue storage. In current mode this compacts the
event log while preserving every open issue; in branch mode it removes the
closed ticket files.

Compacting follows the same reference discipline delete does (decision 23): a
closed ticket that an open ticket still depends on, or names as its parent, is
refused until you say what happens to that reference. --dry-run reports what
would go without removing anything.

Options:
  --dry-run               Show what would be removed without making changes
  --update-deps           Drop the references other tickets hold into the closed ones
  --allow-dangling-refs   Remove them anyway, leaving those references broken
  --allow-orphans         Remove them even though children name them as parents
  --commit                Auto-commit changes
  --quiet                 Don't print info message

Example:
  dingles compact
  dingles compact --dry-run
  dingles compact --update-deps
`)
	case "merge":
		fmt.Print(`Usage: dingles merge [source-branch] [options]

Consolidate the issues the other storage layout holds into the configured one
(decision 24). Both layouts live under .dingles/: current mode keeps an event
log (events.jsonl) and branch mode keeps one document per issue (issues/...),
so switching modes leaves a store the other mode cannot see.

With no argument the source is the working tree. With a branch the source is
that branch's .dingles tree, read out of git without checking anything out —
the way to collect issues filed in another mode on another branch.

The merge adds; it never overwrites. Issues this store already holds are
skipped when the content matches and reported as a conflict when it does not,
and both sides are left untouched either way, so a merge cannot lose work.

Arguments:
  source-branch   Read the issues from that branch instead of the working tree

Options:
  --commit        Auto-commit changes
  --dry-run       Show what would be merged without making changes

Example:
  dingles merge
  dingles merge --dry-run
  dingles merge feature-x
`)
	case "hook":
		fmt.Print(`Usage: dingles hook <name>

Internal entry point for the git hooks dingles generates. 'dingles hooks'
installs hooks that call this; run it directly only to see what a hook would
decide. Unknown hook names and the hooks that intentionally do nothing exit 0,
so a hook can never break a repository it does not understand.

Hooks:
  pre-push      Refuse the push while current-mode issue changes are uncommitted

Example:
  dingles hook pre-push
`)
	case "hooks":
		fmt.Print(`Usage: dingles hooks [options]

Install git hooks for dingles to ensure issues stay synced with git.

Options:
  --shared   Install hooks in .dingles-hooks/ and configure git hooksPath
             (useful for teams, allows committing hooks to repo)

The hooks ensure:
- pre-commit:   Flush pending changes before commit
- pre-push:    Block push if there are uncommitted changes
- post-merge:  Sync issues after pull/merge

Example:
  dingles hooks
  dingles hooks --shared
`)
	default:
		fmt.Printf("Unknown command: %s\n", cmd)
		fmt.Println("Run 'dingles --help' for available commands.")
	}
}

func main() {
	if err := run(); err != nil {
		if !strings.Contains(err.Error(), "flag: help requested") {
			errorMsg("%v", err)
		}
		os.Exit(1)
	}
}

// activeCLI is the CLI the running command built. run defers a flush of the
// notes it collected, so a warning about automatic remote work (a fetch that
// could not reach the remote, a push that failed) reaches the user exactly
// once, after the command's own output — whatever command ran.
var activeCLI *commands.CLI

func printSyncNotes() {
	if activeCLI == nil {
		return
	}
	for _, note := range activeCLI.SyncNotes() {
		warn("%s", note)
	}
}

func run() error {
	defer func() {
		printSyncNotes()
		if activeCLI != nil && !flagQuiet {
			warnFindings(activeCLI.TakePendingFindings())
		}
	}()

	// Every audit-log line names the build that wrote it. The 2026-11-11
	// postmortem could not tell which binary had been installed, and it turned
	// out to be 38 commits behind the fix; the log now answers that itself.
	audit.Version = version

	showHelp, helpCmd := parseGlobalFlagsAndFilter()

	if showHelp && helpCmd == "" {
		return usage()
	}

	if showHelp && helpCmd != "" {
		showCommandHelp(helpCmd)
		return nil
	}

	if showVersion {
		fmt.Printf("dingles version %s\n", version)
		return nil
	}

	if len(os.Args) < 2 {
		return usage()
	}

	cmd := os.Args[1]

	switch cmd {
	case "help":
		return usage()
	case "version":
		fmt.Printf("dingles version %s\n", version)
		return nil
	case "init":
		return cmdInit()
	case "sync":
		return cmdSync()
	case "fetch":
		return cmdFetch()
	case "config":
		return cmdConfig()
	case "create":
		return cmdCreate()
	case "list":
		return cmdList()
	case "show":
		return cmdShow()
	case "update":
		return cmdUpdate()
	case "edit":
		// 'dingles edit <id>' is an alias of 'dingles update <id> --edit':
		// the capability only existed as a flag, which made it hard to
		// discover (ding-55b2708c).
		os.Args = append([]string{os.Args[0], "update", "--edit"}, os.Args[2:]...)
		return cmdUpdate()
	case "close":
		return cmdStatusAlias("close", types.StatusClosed)
	case "open":
		return cmdStatusAlias("open", types.StatusOpen)
	case "reopen":
		// Removed in favour of a general status transition (ding-dc18dec7).
		return fmt.Errorf("'reopen' was removed: use 'dingles update --status open <issue-id>' instead")
	case "assign":
		return cmdAssign()
	case "unassign":
		// 'dingles unassign <id>' is the alias of 'dingles assign --none <id>':
		// unassigning is the one assignment whose argument is the absence of a
		// user, which reads badly as a positional (decision 14).
		os.Args = append([]string{os.Args[0], "assign", "--none"}, os.Args[2:]...)
		return cmdAssign()
	case "claim":
		return cmdClaim()
	case "ready":
		return cmdReady()
	case "status":
		return cmdStatus()
	case "doctor":
		return cmdDoctor()
	case "stats":
		return cmdStats()
	case "dep":
		return cmdDep()
	case "tree":
		return cmdTree()
	case "delete":
		return cmdDelete()
	case "compact":
		return cmdCompact()
	case "merge":
		return cmdMerge()
	case "hooks":
		return cmdHooks()
	case "hook":
		// Internal entry point the generated git hooks exec, so their policy
		// is the CLI's policy (ding-a2). Not part of the documented surface.
		return cmdHook()
	default:
		return fmt.Errorf("unknown command: %s", cmd)
	}
}

// getCLI builds the CLI for the current repository: it reads the configured
// storage mode, lets --mode override it, and hands the store its git client.
func getCLI() (*commands.CLI, error) {
	wd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("failed to get working directory: %w", err)
	}

	repoRoot, findErr := git.FindRepoRoot(wd)
	noRepo := findErr != nil
	if noRepo {
		// No git repository: current-mode storage is plain files under this
		// directory and works without git (decision 32). Branch mode needs git,
		// and git-backed options report that git is not available rather than
		// every command failing here.
		repoRoot = wd
	}

	dinglesPath := filepath.Join(repoRoot, dinglesDir)

	configPath := filepath.Join(dinglesPath, "config.json")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("dingles not initialized. Run 'dingles init' first to initialize in this directory")
	}

	cfg, err := loadConfigFile(configPath)
	if err != nil {
		return nil, err
	}
	if err := requireSupportedSchema(cfg, configPath); err != nil {
		return nil, err
	}

	mode := cfg.StorageMode
	if flagMode != "" {
		mode, err = types.ParseMode(flagMode)
		if err != nil {
			return nil, err
		}
	}

	if noRepo && mode != types.ModeCurrent {
		return nil, fmt.Errorf("storage mode %q needs a git repository: run inside a repository or switch with 'dingles init --mode current'", mode)
	}

	var gitClient *git.Git
	if !flagNoGit && !noRepo {
		gitClient, err = git.New(repoRoot)
		if err != nil {
			return nil, fmt.Errorf("failed to create git client: %w", err)
		}
	}

	s, err := store.New(dinglesPath, mode, gitClient)
	if err != nil {
		return nil, fmt.Errorf("failed to create store: %w", err)
	}

	cli := commands.New(s)
	cli.SetQuiet(flagQuiet)
	// --sync asks for the remote now, so the ticket write fetches before it
	// writes even when auto_fetch is off, and its commit lands on a current tip.
	cli.SetSyncRequested(flagSync)
	debug("CLI initialized with mode=%s, quiet=%v, verbose=%v, debug=%v", mode, flagQuiet, flagVerbose, flagDebug)
	warnStorageDrift(cli)
	activeCLI = cli
	return cli, nil
}

// applyOwnershipGuard declares who is acting, and which ownership conditions the
// command asked for. Every command that takes a ticket over or closes it calls
// this, which is what makes "refuse a ticket someone else holds" the default
// rather than an opt-in flag.
// validateExpectVersion rejects --expect-version values that cannot be a version.
//
// 0 is the sentinel the guard reads as "the flag was not given", so an explicit
// `--expect-version 0` must not be mistaken for a no-op: it would silently skip
// the check the caller asked for. Versions start at 1, hence the minimum.
func validateExpectVersion(fs *flag.FlagSet) error {
	if !flagWasSet(fs, "expect-version") {
		return nil
	}
	if flagExpectVersion < 1 {
		return fmt.Errorf("--expect-version must be 1 or greater (versions start at 1); omit the flag to skip the version check")
	}
	return nil
}

// flagWasSet reports whether name was given on the command line, which is not
// the same question as "is its value non-empty". A string flag whose documented
// way to clear a list is the empty value cannot use the value as the sentinel:
// absent and explicitly-empty would look identical.
func flagWasSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}

func applyOwnershipGuard(cli *commands.CLI, identity string) {
	if identity == "" {
		identity = currentAuthor()
	}
	cli.SetOwnershipGuard(store.OwnershipGuard{
		Assignee:      identity,
		IfUnassigned:  flagIfUnassigned,
		ExpectVersion: flagExpectVersion,
	})
}

// storageDriftWarned keeps the storage-health warning to once per process, so a
// command that builds a CLI more than once does not repeat itself.
var storageDriftWarned bool

// commandReportsStorageHealth reports whether the command being run renders the
// storage findings itself, in which case the generic warning would only repeat
// them.
func commandReportsStorageHealth() bool {
	if len(os.Args) < 2 {
		return false
	}
	switch os.Args[1] {
	case "status", "doctor":
		return true
	}
	return false
}

// warnStorageDrift prints the storage findings that can pollute the repository.
//
// It runs on every ordinary command (getCLI is what they all build), which is
// the point: silent drift is what lets a repository commit its issue cache to a
// code branch for months. Two rules keep it safe — it goes to stderr so stdout
// stays machine-readable, and it never changes the exit code, because findings
// are not command failures.
func warnStorageDrift(cli *commands.CLI) {
	if storageDriftWarned || flagQuiet || commandReportsStorageHealth() {
		return
	}
	storageDriftWarned = true

	report, err := cli.Health()
	if err != nil {
		// A health check must never break a command that would otherwise work.
		debug("storage health check failed: %v", err)
		return
	}
	// One line per warning: the routine per-command output is not the place for
	// a full explanation. The meaning, cost and remedies live in `dingles
	// status`, which the line points at.
	warnFindings(report.Warnings())
}

// warnFindings prints findings on stderr in the one format the per-command
// warnings use. It is shared by the pre-command storage-health check and by
// findings about events of the command itself (a commit that had to restore
// lost issue files), so both look the same to the reader.
func warnFindings(findings []store.Finding) {
	for _, finding := range findings {
		warn("%s — see `dingles status` (code: %s)", finding.Message, finding.Code)
	}
}

// loadConfigFile reads .dingles/config.json, accepting the pre-2.1 schema.
func loadConfigFile(path string) (*types.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config: %w", err)
	}

	var cfg types.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", path, err)
	}
	return &cfg, nil
}

// requireSupportedSchema turns a config file written by a newer dingles into a
// fatal error when the file asks for that (fail_on_newer_schema).
//
// Without the option a newer config is only a warning — Health reports it on
// every command — because a downgrade should still work. The option exists so a
// repository can refuse to run under a build older than the one that wrote its
// configuration, which is what a team wants once a config carries options an
// older binary would silently ignore.
func requireSupportedSchema(cfg *types.Config, configPath string) error {
	if !cfg.SchemaAhead() || !cfg.FailOnNewerSchema {
		return nil
	}
	return fmt.Errorf("%s is on schema version %d, newer than this build (schema version %d), "+
		"and fail_on_newer_schema is on: upgrade dingles before working in this repository",
		configPath, cfg.SchemaVersion, types.CurrentSchemaVersion)
}

// setConfigMode changes storage_mode in an existing config file and leaves every
// other key exactly as it was, then returns the config as it now loads.
//
// It refuses to touch a file whose schema_version is newer than this build: an
// older binary must not edit a configuration it does not fully understand. The
// change is validated before anything is written, so a file that would still not
// load is left untouched.
func setConfigMode(configFile string, mode types.Mode) (*types.Config, error) {
	data, err := os.ReadFile(configFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read config: %w", err)
	}

	set, err := types.UpdateConfigJSON(data, map[string]any{"storage_mode": string(mode)})
	if err != nil {
		return nil, err
	}

	var cfg types.Config
	if err := json.Unmarshal(set, &cfg); err != nil {
		return nil, fmt.Errorf("refusing to write %s: it would still not load: %w", configFile, err)
	}
	if cfg.SchemaAhead() {
		return nil, fmt.Errorf("%s is on schema version %d, newer than this build (schema version %d): "+
			"upgrade dingles instead of editing it", configFile, cfg.SchemaVersion, types.CurrentSchemaVersion)
	}

	perm := os.FileMode(0644)
	if info, err := os.Stat(configFile); err == nil {
		perm = info.Mode().Perm()
	}
	if err := os.WriteFile(configFile, set, perm); err != nil {
		return nil, fmt.Errorf("failed to write config: %w", err)
	}
	return &cfg, nil
}

func flagNeedsValue(f *flag.Flag) bool {
	t := reflect.TypeOf(f.Value)
	if t != nil && t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	return t == nil || t.Kind() != reflect.Bool
}

// splitPositionals separates args into positional arguments and flag
// arguments, preserving order within each group. It consults fs's registered
// flags so that a flag's value is never mistaken for a positional argument
// (mirroring the flag package's own rule: a non-bool flag consumes the next
// argument when not given as --flag=value). Unknown flags are passed through
// so fs.Parse reports them.
func splitPositionals(fs *flag.FlagSet, args []string) (pos []string, rest []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			// Everything after "--" is positional per flag semantics; hand it
			// to Parse untouched so it lands in fs.Args().
			rest = append(rest, args[i:]...)
			return pos, rest
		}
		if a == "-" || !strings.HasPrefix(a, "-") {
			pos = append(pos, a)
			continue
		}
		rest = append(rest, a)
		if strings.Contains(a, "=") {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-")
		if f := fs.Lookup(name); f != nil && flagNeedsValue(f) && i+1 < len(args) {
			i++
			rest = append(rest, args[i])
		}
	}
	return pos, rest
}

// parseCommandArgs parses subcommand arguments so that flag order does not
// matter: positional arguments are extracted first (wherever they appear),
// flags are parsed with fs, and the positionals are re-appended so fs.Args()
// returns them in their original relative order. Parse failures are fatal
// (ExitOnError) and print the command's usage, which lists the valid options.
func parseCommandArgs(fs *flag.FlagSet, args []string) {
	pos, rest := splitPositionals(fs, args)
	fs.Parse(append(rest, pos...))
}

// requirePositionals enforces an exact positional-argument count after flag
// parsing, failing with an error that explains what the command expects and
// how to see its valid options.
func requirePositionals(fs *flag.FlagSet, want int, expected string) error {
	got := fs.NArg()
	if got == want {
		return nil
	}
	if got < want {
		fs.Usage()
		return fmt.Errorf("missing required argument: expected %s", expected)
	}
	return fmt.Errorf("unexpected argument(s): %s\nRun 'dingles %s --help' for valid options",
		strings.Join(fs.Args()[want:], " "), fs.Name())
}

func cmdInit() error {
	flagInit := flag.NewFlagSet("init", flag.ExitOnError)
	flagInit.BoolVar(&flagAgents, "agents", false, "Create or update AGENTS.md with dingles instructions")
	flagInit.StringVar(&flagMode, "mode", "", "Storage mode: current or branch (default: current)")
	flagInit.Usage = func() {
		fmt.Println("Usage: dingles init [options]")
		fmt.Println("\nOptions:")
		fmt.Println("  --agents        Create or update AGENTS.md with dingles instructions")
		fmt.Println("  --mode string   Storage mode: current or branch (default: current)")
		fmt.Println("                  current: issue files live on the branch you work on")
		fmt.Println("                  branch:  issue files live on a dedicated branch, keeping")
		fmt.Println("                           your working branch clean")
	}
	parseCommandArgs(flagInit, os.Args[2:])

	if err := requirePositionals(flagInit, 0, "no arguments"); err != nil {
		return err
	}

	mode := types.ModeCurrent
	if flagMode != "" {
		var err error
		mode, err = types.ParseMode(flagMode)
		if err != nil {
			return err
		}
	}

	wd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get working directory: %w", err)
	}

	dinglesPath := filepath.Join(wd, dinglesDir)
	configFile := filepath.Join(dinglesPath, "config.json")

	if flagAgents && fileExists(configFile) {
		return updateAgentsFile(wd, dinglesPath, version)
	}

	verbose("Creating .dingles directory at %s", dinglesPath)

	if err := os.MkdirAll(dinglesPath, 0755); err != nil {
		return fmt.Errorf("failed to create .dingles directory: %w", err)
	}

	// An existing config is never regenerated: dingles only writes config.json
	// when the file is absent. `--mode` is the one exception, and it edits that
	// single key in place so nothing else in the file (including options this
	// build does not know) can be lost.
	//
	// That one-key edit is also the narrow repair for a config that does not load
	// because of an invalid storage_mode: the user named the value they want, and
	// every other key is preserved. A config that fails for any other reason is
	// still an error.
	configExists := fileExists(configFile)
	modeWritten := false
	previousMode := types.ModeCurrent

	cfg := types.DefaultConfig()
	switch {
	case !configExists:
		if flagMode != "" {
			cfg.StorageMode = mode
		}
		// Branch mode's selling point is isolation, not "never persist". A
		// brand-new branch-mode repository therefore commits by default: the
		// alternative is a default where the only copy of every new ticket is
		// a gitignored cache file that `git clean -xdf` deletes. Current mode
		// keeps the historical default (nothing automatic), because there the
		// issue files are part of the working tree the user already commits.
	case flagMode != "":
		existing, loadErr := loadConfigFile(configFile)
		if loadErr == nil {
			previousMode = existing.StorageMode
			if err := requireSupportedSchema(existing, configFile); err != nil {
				return err
			}
			if existing.SchemaAhead() {
				cfg = existing
				warn("Not changing storage_mode in %s: it is on schema version %d, newer than this build "+
					"(schema version %d). Upgrade dingles instead.",
					configFile, existing.SchemaVersion, types.CurrentSchemaVersion)
				break
			}
		}
		updated, err := setConfigMode(configFile, mode)
		if err != nil {
			if loadErr != nil {
				// The file could not be read at all; that is the real problem.
				return loadErr
			}
			return err
		}
		cfg = updated
		modeWritten = true
	default:
		existing, err := loadConfigFile(configFile)
		if err != nil {
			return err
		}
		if err := requireSupportedSchema(existing, configFile); err != nil {
			return err
		}
		cfg = existing
	}
	if !configExists && cfg.StorageMode == types.ModeBranch {
		cfg.AutoCommit = true
	}
	if err := cfg.Normalize(); err != nil {
		return err
	}

	switch {
	case !configExists:
		debug("Creating config file at %s", configFile)
		configData, err := cfg.DocumentedJSON()
		if err != nil {
			return err
		}
		if err := os.WriteFile(configFile, configData, 0644); err != nil {
			return fmt.Errorf("failed to write config file: %w", err)
		}
		verbose("Config file written: %s", configFile)
	case modeWritten:
		info("Set storage_mode to %q in %s; every other key was left as it was", cfg.StorageMode, configFile)
	default:
		verbose("Keeping the existing config at %s unchanged", configFile)
	}

	issuesDir := filepath.Join(dinglesPath, "issues")
	verbose("Creating issues directory at %s", issuesDir)
	if err := os.MkdirAll(issuesDir, 0755); err != nil {
		return fmt.Errorf("failed to create issues directory: %w", err)
	}

	storageDetail := "issue files live on your working branch"
	if cfg.StorageMode == types.ModeBranch {
		storageDetail = fmt.Sprintf("issue files live on the %q branch (your working branch stays clean)", cfg.IssuesBranch)

		gitClient, err := git.New(wd)
		if err != nil {
			warn("Not a git repository, skipping storage branch setup: %v", err)
		} else {
			if err := gitClient.CreateOrphanBranch(cfg.IssuesBranch, "dingles: initialize issue storage"); err != nil {
				warn("Failed to create the %q branch (dingles will still work, changes stay local): %v", cfg.IssuesBranch, err)
			}
		}

		// The working copy of the issue files and the sync state are not part
		// of the code branch: they are a cache of the storage branch.
		if err := ensureGitignoreEntries(filepath.Join(wd, ".gitignore"),
			filepath.Join(dinglesDir, "issues"),
			filepath.Join(dinglesDir, "state.json"),
		); err != nil {
			warn("Failed to update .gitignore: %v", err)
		}
	}

	// Only current mode stores issues in the event log.
	if cfg.StorageMode == types.ModeCurrent {
		eventsFile := filepath.Join(dinglesPath, "events.jsonl")
		debug("Creating events file at %s", eventsFile)
		if _, err := os.Stat(eventsFile); os.IsNotExist(err) {
			f, err := os.Create(eventsFile)
			if err != nil {
				return fmt.Errorf("failed to create events file: %w", err)
			}
			f.Close()
			verbose("Events file created: %s", eventsFile)
		} else {
			verbose("Events file already exists: %s", eventsFile)
		}
	}

	if _, _, _, err := refreshHooks(dinglesPath, true); err != nil {
		return err
	}

	info("Initialized dingles in %s", dinglesPath)
	info("Storage: %s (%s)", cfg.StorageMode, storageDetail)
	info("Auto-commit: %v, Auto-fetch: %v, Auto-push: %v (edit %s)", cfg.AutoCommit, cfg.AutoFetch, cfg.AutoPush, filepath.Join(dinglesDir, "config.json"))
	if cfg.StorageMode == types.ModeBranch {
		// Say it once, where the store is created: the working copy looks like
		// the issues, is not, and is one `git clean -xdf` from being gone.
		info("Note: %s holds only a cache of the %q branch and is gitignored; `git clean -xdf` deletes it, and only the branch can restore it.",
			filepath.Join(dinglesDir, "issues"), cfg.IssuesBranch)
		if !cfg.AutoCommit {
			// An explicit off (an existing config, or an edit) is a deliberate
			// choice, but it brings back the state that loses tickets, so name
			// the command that stores them instead of leaving the warning to be
			// discovered later.
			info("Note: auto_commit is false, so a new ticket stays in that cache until you run `dingles sync` (or pass --commit/--sync).")
		}
	}

	if modeWritten && previousMode != cfg.StorageMode {
		warn("storage mode changed from %q to %q: tickets still in the other storage layout are hidden until you run `dingles doctor --fix`, which moves them into this store",
			previousMode, cfg.StorageMode)
	}

	if flagAgents {
		if err := updateAgentsFile(wd, dinglesPath, version); err != nil {
			return fmt.Errorf("failed to update AGENTS.md: %w", err)
		}
	}

	return nil
}

// refreshHooks writes the default hooks for this build and reports what it did:
// created (absent), refreshed (a previous default) and kept (user-edited).
//
// A hook the user edited is never overwritten: the generated marker is the only
// evidence of authorship, so a file without it is treated as hand-written.
// apply=false only reports what would happen, which is what `doctor --upgrade`
// does without --fix.
func refreshHooks(dinglesPath string, apply bool) (created, refreshed, kept []string, err error) {
	hooksDir := filepath.Join(dinglesPath, "hooks")
	if apply {
		if err := os.MkdirAll(hooksDir, 0755); err != nil {
			return nil, nil, nil, fmt.Errorf("failed to create hooks directory: %w", err)
		}
	}

	for _, hook := range []string{"pre-commit", "pre-push", "post-merge"} {
		dst := filepath.Join(hooksDir, hook)
		want, hookErr := getDefaultHook(hook)
		if hookErr != nil {
			continue
		}
		existing, readErr := os.ReadFile(dst)
		if readErr == nil && string(existing) == want {
			continue
		}
		if readErr == nil && !isGeneratedHook(string(existing)) {
			kept = append(kept, hook)
			continue
		}
		if readErr == nil {
			refreshed = append(refreshed, hook)
		} else {
			created = append(created, hook)
		}
		if !apply {
			continue
		}
		if err := os.WriteFile(dst, []byte(want), 0755); err != nil {
			return created, refreshed, kept, fmt.Errorf("failed to write hook %s: %w", hook, err)
		}
	}
	return created, refreshed, kept, nil
}

// isGeneratedHook reports whether a hook file was produced by dingles (and can
// therefore be refreshed by a later init). The second marker keeps hooks
// generated by older releases upgradable.
func isGeneratedHook(content string) bool {
	return strings.Contains(content, "# generated by dingles") ||
		strings.Contains(content, "hook for dingles")
}

// ensureGitignoreEntries makes sure every entry is gitignored, appending one
// documented block when something is missing.
// ensureGitignoreEntries keeps the `dingles init` call site unchanged while the
// implementation lives next to the other ignore-file helpers.
func ensureGitignoreEntries(gitignorePath string, entries ...string) error {
	_, err := git.EnsureIgnoreEntries(gitignorePath, entries...)
	return err
}

func getAgentsTemplate() string {
	return `<!-- BEGIN DINGLES INTEGRATION -->

## Issue Tracking

This project uses **dingles** for issue tracking. Read [.dingles/README.md](.dingles/README.md) for full instructions.

**IMPORTANT**: Do NOT use markdown TODOs, task lists, or external issue trackers.

` +
		"**NEVER read, grep, or parse the `.dingles/` store directly** — enumerate and\n" +
		"search only via the CLI (`dingles list` / `ready` / `show`). The store's file\n" +
		"layout is an implementation detail; hand-handling it corrupts state.\n\n" +
		"**State changes:** `claim` moves an issue to in_progress, `close` closes it,\n" +
		"and every other transition — including reopening and blocking — is\n" +
		"`dingles update --status <open|in_progress|blocked|closed>`. Set the holder with\n" +
		"`dingles assign <id> [user]` (or `dingles unassign <id>`), set priority with\n" +
		"`dingles update --priority`.\n" +
		"A ticket another assignee holds is refused, not silently taken over: use\n" +
		"`--force` to take it over deliberately.\n\n" +
		"**Installed CLI help is authoritative.** These instructions and the generated\n" +
		"`.dingles/README.md` may describe a different dingles version than the one on PATH.\n" +
		"Before using an unfamiliar command or option, run `dingles <command> --help` and follow\n" +
		"that synopsis. After a syntax error, consult the named command's help and correct that\n" +
		"invocation instead of guessing a neighbouring command or positional argument.\n\n" +
		"**The issue working copy is a cache.** `.dingles/issues/` and\n" +
		"`.dingles/state.json` mirror the storage branch; never commit them. If they\n" +
		"appear in `git status`, the ignore entries are missing — `dingles doctor --fix`\n" +
		"repairs it, and `dingles status` reports it.\n\n" +
		"<!-- END DINGLES INTEGRATION -->\n"
}

func getDingablesReadme(version string) string {
	var b strings.Builder
	b.WriteString("# Issue Tracking with dingles\n\n")
	b.WriteString(docs.VersionStamp(version))
	b.WriteString(docs.HelpFirst)
	b.WriteString("**IMPORTANT**: This project uses **dingles** for ALL issue tracking. Do NOT use markdown TODOs, task lists, or other tracking methods.\n\n")
	for _, section := range docs.Sections() {
		b.WriteString(docs.RenderSection(section))
	}

	b.WriteString("## Command forms this version supports\n\n" +
		"- `dingles create [options] <title>` — the title is **positional**. There is no `--title`\n" +
		"  flag; for a long description use `--from-file <path>` (or `--from-file -` to read stdin).\n" +
		"- `dingles tree [issue-id]` shows the hierarchy. There is no `children` command and no\n" +
		"  `list children` form; if a hierarchy command is not in `dingles --help`, it does not exist.\n" +
		"- `dingles ready` takes **no positional count**. It lists the work you can start; filter with\n" +
		"  `--assignee <who>` instead of guessing a numeric argument.\n" +
		"- Anything else you half-remember: run `dingles <command> --help`.\n\n")

	b.WriteString("## Storage\n\n" +
		"- `dingles init` writes `.dingles/config.json`: `storage_mode` is `current` (issues on your\n" +
		"  working branch) or `branch` (issues on a dedicated branch, working branch kept clean),\n" +
		"  plus `auto_commit`, `auto_fetch` and `auto_push`, and `allow_dangling_refs` (false: a\n" +
		"  dependency must name a ticket that exists). The file documents every option in its\n" +
		"  `_documentation` block.\n" +
		"- `storage_mode: current` commits nothing automatically by default: use `--commit` to\n" +
		"  store issue changes in git, or `--sync` to commit and push. A new `--mode branch`\n" +
		"  repository sets `auto_commit: true`, because in branch mode the issue files are a\n" +
		"  gitignored cache and an uncommitted ticket would exist nowhere else; `dingles sync`\n" +
		"  stores anything still pending.\n" +
		"- `dingles init --mode branch` switches to isolated storage on the `issues` branch.\n\n")

	b.WriteString("## Issue Types\n\n" +
		"- `task` - General work item (default)\n" +
		"- `bug` - Bug report\n" +
		"- `epic` - Large feature with subtasks\n\n" +
		"## Priorities\n\n" +
		"- `0` (P0) - Critical\n" +
		"- `1` (P1) - High\n" +
		"- `2` (P2) - Medium (default)\n" +
		"- `3` (P3) - Low\n" +
		"- `4` (P4) - Backlog\n\n")

	b.WriteString("## Workflow\n\n" +
		"1. `dingles ready` - Find unblocked issues\n" +
		"2. `dingles claim <id>` - Claim your task (a ticket another assignee holds is\n" +
		"   refused; take it over deliberately with `--force`. Use `--if-unassigned` to\n" +
		"   only ever grab free work, and `--expect-version N` to refuse a stale read)\n" +
		"3. Work on it, adding progress comments: `dingles update --comment \"Found root cause\" <id>`\n" +
		"4. `dingles close --commit --reason \"Done\" <id>` - Complete\n\n")

	b.WriteString("## Rules\n\n" +
		"- Use dingles for ALL task tracking\n" +
		"- Create issues when discovering new work.\n" +
		"- Change issue state with `claim` (in_progress), `close` (closed), or `dingles update --status <status>` for any other transition (including blocking). Set the holder with `dingles assign <id> [user]` or `dingles unassign <id>`, and priority with `dingles update --priority`.\n" +
		"- Mark work that cannot proceed as blocked: `dingles update --status blocked <id>`. `dingles ready` never lists blocked tickets.\n" +
		"- Use `dingles ready` before asking \"what should I work on?\"\n" +
		"- Use `--depends-on` to link discovered work and prevent duplicating effort.\n" +
		"- Add progress comments as work proceeds with `dingles update --comment`.\n" +
		"- Closed issues still accept comments: use `dingles update --comment \"lesson\" <id>` to record post-close context without reopening.\n" +
		"- Reopen a closed issue when work must resume: `dingles update --status open <id>`.\n" +
		"- Always close issues when finished.\n" +
		"- Do NOT create markdown TODO lists\n" +
		"- **Never read or handle dingles storage files directly (neither `.dingles/events.jsonl` nor\n" +
		"  `.dingles/issues/`). Only use the dingles cli tool.**\n" +
		"- **Never check out or switch to any dingles-related branch (e.g. an \"issues\" branch).**\n" +
		"  Issues are managed only through the `dingles` CLI from your normal working branch.\n\n")

	b.WriteString("## Where the record lives (for diagnosis only)\n\n" +
		"- `.dingles/issues/` is a **cache** of the storage branch, not the store. It is gitignored,\n" +
		"  so `git clean -xdf` deletes it. Never treat it as a backup, and never remove a ticket by\n" +
		"  deleting its file — use `dingles delete`.\n" +
		"- In branch mode a command log sits in the git directory, outside the cache, at\n" +
		"  `$(git rev-parse --git-dir)/dingles-audit.jsonl`: one JSON line per store write (time,\n" +
		"  argv, directory, pid, build, event, detail). It answers \"which command did this\" and is\n" +
		"  the first place to look after anything unexplained. It is local-only and never pushed.\n" +
		"- A commit that removes issues keeps the tip it replaced as\n" +
		"  `refs/dingles/backup/<branch>-<timestamp>`, and every commit message carries\n" +
		"  `issue files: added N, removed M`. `git for-each-ref refs/dingles/backup` lists what is\n" +
		"  recoverable; `dingles merge <ref>` restores it.\n")

	return b.String()
}

// getDefaultHook returns the git hook scripts that `dingles init` and
// `dingles hooks` install.
//
// The hooks are deliberately small: dingles writes issue changes as commands
// run, so nothing has to be flushed. What remains is the one check that still
// catches a mistake — pushing code while the issue event log on the working
// branch is uncommitted (current storage mode).
func getDefaultHook(name string) (string, error) {
	hooks := map[string]string{
		"pre-commit": `#!/bin/bash
# generated by dingles: "dingles init" refreshes this copy until you edit it.
#
# pre-commit hook for dingles.
#
# Nothing has to be flushed here: dingles writes issue changes as commands run.
# Current storage mode commits them through the CLI (auto_commit / --commit);
# branch storage commits to the dedicated issues branch and keeps the working
# copy out of your code branch entirely.

exit 0
`,
		"pre-push": `#!/bin/sh
# generated by dingles: "dingles init" refreshes this copy until you edit it.
#
# pre-push hook for dingles: refuses the push while current-mode issue changes
# are uncommitted. The decision lives in the CLI ('dingles hook pre-push'), so
# the hook and dingles read the configuration the same way and cannot disagree.
#
# A missing dingles binary only warns: never block a push because the tool is
# not on PATH (a GUI git client, a CI image, a fresh clone).

if ! command -v dingles >/dev/null 2>&1; then
    echo "dingles: not on PATH; skipping the uncommitted-issue check" >&2
    exit 0
fi

exec dingles hook pre-push
`,
		"post-merge": `#!/bin/bash
# generated by dingles: "dingles init" refreshes this copy until you edit it.
#
# post-merge hook for dingles.
#
# No sync is needed after a merge: in current storage mode the event log arrives
# with the merge, and in branch storage mode dingles refreshes its working copy
# from the issues branch on the next command.

exit 0
`,
	}
	h, ok := hooks[name]
	if !ok {
		return "", fmt.Errorf("unknown hook: %s", name)
	}
	return h, nil
}

func updateAgentsFile(repoPath, dinglesPath, genVersion string) error {
	agentsFile := filepath.Join(repoPath, "AGENTS.md")

	content := ""
	if data, err := os.ReadFile(agentsFile); err == nil {
		content = string(data)
	}

	debug("Processing AGENTS.md at %s", agentsFile)

	beginMarker := "<!-- BEGIN DINGLES INTEGRATION -->"
	endMarker := "<!-- END DINGLES INTEGRATION -->"

	beginIdx := strings.Index(content, beginMarker)
	endIdx := strings.Index(content, endMarker)

	var newContent string
	agentsTemplate := getAgentsTemplate()
	if beginIdx != -1 && endIdx != -1 {
		sectionStart := beginIdx
		sectionEnd := endIdx + len(endMarker)
		rest := strings.TrimPrefix(content[sectionEnd:], "\n")
		newContent = content[:sectionStart] + strings.TrimSuffix(agentsTemplate, "\n") + "\n" + rest
		verbose("Updated existing dingles section in AGENTS.md")
	} else if content != "" {
		newContent = content + "\n\n" + strings.TrimSuffix(agentsTemplate, "\n")
		verbose("Appended dingles section to AGENTS.md")
	} else {
		newContent = "# Agent Instructions\n\n" + agentsTemplate + "\n"
		verbose("Created new AGENTS.md with dingles section")
	}

	if err := os.WriteFile(agentsFile, []byte(newContent), 0644); err != nil {
		return fmt.Errorf("failed to write AGENTS.md: %w", err)
	}

	readmeFile := filepath.Join(dinglesPath, "README.md")
	if err := os.WriteFile(readmeFile, []byte(getDingablesReadme(genVersion)), 0644); err != nil {
		return fmt.Errorf("failed to write %s: %w", readmeFile, err)
	}

	info("Updated AGENTS.md and created .dingles/README.md")
	return nil
}

func cmdCreate() error {
	flagCreate := flag.NewFlagSet("create", flag.ExitOnError)
	flagCreate.StringVar(&flagDescription, "description", "", "Issue description")
	flagCreate.StringVar(&flagFromFile, "from-file", "", "Read description from file ('-' for stdin)")
	flagCreate.StringVar(&flagType, "type", "task", "Issue type (task, bug, epic)")
	flagCreate.IntVar(&flagPriority, "priority", 1, "Priority (0-4, lower is higher)")
	flagCreate.StringVar(&flagAssignee, "assignee", "", "Assignee")
	flagCreate.StringVar(&flagParent, "parent", "", "Parent issue ID")
	flagCreate.StringVar(&flagDependsOn, "depends-on", "", "Comma-separated dependency IDs")
	flagCreate.StringVar(&flagTags, "tags", "", "Comma-separated tags")
	flagCreate.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")
	flagCreate.BoolVar(&flagEdit, "edit", false, "Open editor to edit full issue")
	flagCreate.BoolVar(&flagSync, "sync", false, "Commit and push changes")
	flagCreate.BoolVar(&flagForce, "force", false, "Record a parent or dependency that this clone cannot resolve")

	flagCreate.Usage = func() {
		fmt.Println("Usage: dingles create [options] <title>")
		fmt.Println("\nOptions:")
		fmt.Println("  --description string   Issue description")
		fmt.Println("  --from-file string     Read the description from file ('-' for stdin)")
		fmt.Println("  --type string         Issue type (task, bug, epic)")
		fmt.Println("  --priority int        Priority (0-4, lower is higher)")
		fmt.Println("  --assignee string     Assignee")
		fmt.Println("  --parent string        Parent issue ID")
		fmt.Println("  --depends-on string    Comma-separated dependency IDs")
		fmt.Println("  --tags string         Comma-separated tags")
		fmt.Println("  --commit              Auto-commit changes")
		fmt.Println("  --sync                Commit and push changes")
		fmt.Println("  --edit                Open editor to edit full issue")
		fmt.Println("  --force               Record a parent or dependency this clone cannot resolve")
	}

	parseCommandArgs(flagCreate, os.Args[2:])

	if flagCreate.NArg() > 1 {
		return requirePositionals(flagCreate, 1, "exactly one title")
	}
	title := flagCreate.Arg(0)
	if title == "" && !flagEdit {
		flagCreate.Usage()
		return fmt.Errorf("title is required (or use --edit)")
	}

	description, err := textFromFlags(flagDescription, flagFromFile, "--description", "--from-file")
	if err != nil {
		return err
	}
	flagDescription = description

	var dependsOn []string
	if flagDependsOn != "" {
		for _, d := range strings.Split(flagDependsOn, ",") {
			dep := strings.TrimSpace(d)
			if dep != "" {
				dependsOn = append(dependsOn, dep)
			}
		}
	}

	var tags []string
	if flagTags != "" {
		for _, t := range strings.Split(flagTags, ",") {
			tag := strings.TrimSpace(t)
			if tag != "" {
				tags = append(tags, tag)
			}
		}
	}

	editComment := ""
	if flagEdit {
		newTitle, newType, newAssignee, newParent, newDescription, newPriority, newDependsOn, newTags, newComment, err := parseIssueFromEditor(
			title, flagDescription, flagType, flagAssignee, flagParent, flagPriority, dependsOn, tags,
		)
		if err != nil {
			return err
		}
		title = newTitle
		flagType = newType
		flagAssignee = newAssignee
		flagParent = newParent
		flagDescription = newDescription
		flagPriority = newPriority
		dependsOn = newDependsOn
		tags = newTags
		editComment = newComment

		if title == "" {
			return fmt.Errorf("title cannot be empty")
		}
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	debug("Creating issue: title=%q, type=%s, priority=%d", title, flagType, flagPriority)
	verbose("Creating issue: %s", title)

	issue, err := cli.Create(title, flagDescription, flagType, flagAssignee, flagParent, flagPriority, dependsOn, tags, flagAutoCommit, flagForce)
	if err != nil {
		return err
	}

	// A comment typed into the create form is attached after the issue
	// exists, since a comment needs an issue to belong to. `create` declares no
	// ownership guard — the ticket did not exist before this command — so the
	// comment cannot be refused as somebody else's ticket (decision 13's
	// "cannot be attributed" exception).
	if editComment != "" {
		if _, err := cli.AddComment(issue.ID, currentAuthor(), editComment, flagAutoCommit, flagForce); err != nil {
			return err
		}
	}

	info("Created issue %s", issue.ID)
	verbose("Issue ID: %s, Type: %s, Priority: P%d", issue.ID, issue.Type, issue.Priority)

	finishChange(cli)

	return nil
}

func cmdList() error {
	flagList := flag.NewFlagSet("list", flag.ExitOnError)
	status := flagList.String("status", "", "Filter by status (open, in_progress, blocked, closed)")
	issueType := flagList.String("type", "", "Filter by type (task, bug, epic)")
	all := flagList.Bool("all", false, "Include closed items")
	flagFormat = "table"
	flagList.StringVar(&flagFormat, "format", "table", "Output format (table, json)")

	flagList.Usage = func() {
		fmt.Println("Usage: dingles list [options]")
		fmt.Println("\nOptions:")
		fmt.Println("  --status string   Filter by status (open, in_progress, blocked, closed)")
		fmt.Println("  --type string     Filter by type (task, bug, epic)")
		fmt.Println("  --all             Include closed items")
		fmt.Println("  --format string   Output format (table, json)")
	}
	parseCommandArgs(flagList, os.Args[2:])

	if err := requirePositionals(flagList, 0, "no arguments"); err != nil {
		return err
	}

	if *status != "" && !types.Status(*status).IsValid() {
		return fmt.Errorf("invalid --status value %q (valid values: open, in_progress, blocked, closed)", *status)
	}
	if *issueType != "" && !types.IssueType(*issueType).IsValid() {
		return fmt.Errorf("invalid --type value %q (valid values: task, bug, epic)", *issueType)
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	verbose("Listing issues (status=%q, type=%q, format=%s, all=%v)", *status, *issueType, flagFormat, *all)
	return cli.List(*status, *issueType, flagFormat, *all)
}

func cmdShow() error {
	flagShow := flag.NewFlagSet("show", flag.ExitOnError)
	flagFormat = "table"
	flagShow.StringVar(&flagFormat, "format", "table", "Output format (table, json)")

	flagShow.Usage = func() {
		fmt.Println("Usage: dingles show [options] <issue-id>")
		fmt.Println("\nOptions:")
		fmt.Println("  --format string   Output format (table, json)")
	}
	parseCommandArgs(flagShow, os.Args[2:])

	if err := requirePositionals(flagShow, 1, "exactly one issue ID"); err != nil {
		return err
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	issueID := flagShow.Arg(0)
	debug("Showing issue: %s", issueID)
	verbose("Fetching issue details for: %s", issueID)

	return cli.Show(issueID, flagFormat)
}

func cmdUpdate() error {
	flagUpdate := flag.NewFlagSet("update", flag.ExitOnError)
	flagUpdate.StringVar(&flagTitle, "title", "", "New title")
	flagUpdate.StringVar(&flagDescription, "description", "", "New description")
	flagUpdate.StringVar(&flagFromFile, "from-file", "", "Read the new description from file ('-' for stdin)")
	flagUpdate.StringVar(&flagAssignee, "assignee", "", "New assignee")
	flagUpdate.IntVar(&flagPriority, "priority", -1, "New priority (0-4)")
	flagUpdate.StringVar(&flagType, "type", "", "New issue type (task, bug, epic)")
	flagUpdate.StringVar(&flagParent, "parent", "", "New parent issue ID")
	flagUpdate.StringVar(&flagStatus, "status", "", "New status (open, in_progress, blocked, closed)")
	flagUpdate.StringVar(&flagDependsOn, "depends-on", "", "Comma-separated dependency IDs")
	flagUpdate.StringVar(&flagTags, "tags", "", "Comma-separated tags (empty string clears)")
	flagUpdate.StringVar(&flagReason, "reason", "", "Close reason (requires --status closed)")
	flagUpdate.StringVar(&flagComment, "comment", "", "Add a comment to the issue")
	flagUpdate.BoolVar(&flagClearDescription, "clear-description", false, "Empty the description")
	flagUpdate.BoolVar(&flagClearParent, "clear-parent", false, "Detach the issue from its parent")
	flagUpdate.BoolVar(&flagClearDependsOn, "clear-depends-on", false, "Remove every dependency")
	flagUpdate.StringVar(&flagCommentFile, "comment-file", "", "Read comment from file ('-' for stdin)")
	flagUpdate.StringVar(&flagAuthor, "author", "", "Comment author (defaults to $USER)")
	flagUpdate.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")
	flagUpdate.BoolVar(&flagForce, "force", false, "Take the issue over even if someone else holds it, or record a parent or dependency that does not exist")
	flagUpdate.BoolVar(&flagEdit, "edit", false, "Open editor to edit full issue")
	flagUpdate.BoolVar(&flagIfUnassigned, "if-unassigned", false, "Refuse if the issue already has an assignee")
	flagUpdate.IntVar(&flagExpectVersion, "expect-version", 0, "Refuse unless the issue is at this version")
	flagUpdate.BoolVar(&flagSync, "sync", false, "Commit and push changes")

	flagUpdate.Usage = func() {
		fmt.Println("Usage: dingles update [options] <issue-id>")
		fmt.Println("\nOptions:")
		fmt.Println("  --title string          New title")
		fmt.Println("  --description string    New description")
		fmt.Println("  --from-file string      Read the new description from file ('-' for stdin)")
		fmt.Println("  --assignee string       New assignee")
		fmt.Println("  --priority int          New priority (0-4)")
		fmt.Println("  --type string           New issue type (task, bug, epic)")
		fmt.Println("  --parent string         New parent issue ID")
		fmt.Println("  --status string         New status (open, in_progress, blocked, closed)")
		fmt.Println("  --reason string         Close reason (requires --status closed)")
		fmt.Println("  --depends-on string     Comma-separated dependency IDs")
		fmt.Println("  --tags string           Comma-separated tags (empty string clears)")
		fmt.Println("  --comment string        Add a comment (also allowed on closed issues)")
		fmt.Println("  --clear-description     Empty the description")
		fmt.Println("  --clear-parent          Detach the issue from its parent")
		fmt.Println("  --clear-depends-on      Remove every dependency")
		fmt.Println("  --comment-file string   Read comment from file ('-' for stdin)")
		fmt.Println("  --author string         Comment author (defaults to $USER)")
		fmt.Println("  --if-unassigned         Refuse if the issue already has an assignee")
		fmt.Println("  --expect-version int    Refuse unless the issue is at this version")
		fmt.Println("  --commit                Auto-commit changes")
		fmt.Println("  --sync                  Commit and push changes")
		fmt.Println("  --force                 Take the issue over even if someone else holds")
		fmt.Println("                          it, or record a parent or dependency that does not")
		fmt.Println("                          exist (or set allow_dangling_refs)")
		fmt.Println("  --edit                  Open editor to edit full issue")
	}
	// The globals start at zero values; the FlagSet registrations below seed
	// the sentinel defaults (-1 priority, "" type) so only explicitly
	// passed flags register as changes. parseCommandArgs extracts the
	// positional issue ID first so flag order never matters.
	flagPriority = -1
	flagType = ""
	flagStatus = ""
	flagTags = ""
	flagReason = ""
	flagClearDescription = false
	flagClearParent = false
	flagClearDependsOn = false
	parseCommandArgs(flagUpdate, os.Args[2:])
	if err := validateExpectVersion(flagUpdate); err != nil {
		return err
	}

	if err := requirePositionals(flagUpdate, 1, "exactly one issue ID"); err != nil {
		return err
	}

	if flagStatus != "" && !types.Status(flagStatus).IsValid() {
		return fmt.Errorf("invalid --status value %q (valid values: open, in_progress, blocked, closed)", flagStatus)
	}

	// Checked here as well as in Update: --reason on its own is not one of the
	// fields the no-change guard looks at, so without this it would be dropped
	// as "no changes" instead of refused.
	if flagReason != "" && flagStatus != string(types.StatusClosed) {
		return commands.ErrReasonWithoutClosedStatus
	}

	// A clear flag and a value for the same field contradict each other: one says
	// "empty it", the other says "set it to this" (decision 15).
	if flagClearDescription && (flagDescription != "" || flagFromFile != "") {
		return fmt.Errorf("--clear-description cannot be combined with --description or --from-file")
	}
	if flagClearParent && flagParent != "" {
		return fmt.Errorf("--clear-parent cannot be combined with --parent")
	}
	if flagClearDependsOn && flagDependsOn != "" {
		return fmt.Errorf("--clear-depends-on cannot be combined with --depends-on")
	}

	// tagsEdited records that the --edit form differs from the stored tags, which
	// is the only way an empty tag list (flagTags == "") can mean "clear them".
	tagsEdited := false
	// descriptionCleared and parentCleared are the same fact for the fields whose
	// empty value is a legitimate setting: an emptied form field is a clear, and
	// only the form knows it, because "" is also what an unmentioned field
	// carries.
	descriptionCleared := false
	parentCleared := false

	description, err := textFromFlags(flagDescription, flagFromFile, "--description", "--from-file")
	if err != nil {
		return err
	}
	flagDescription = description

	id := flagUpdate.Arg(0)

	cli, err := getCLI()
	if err != nil {
		return err
	}

	var priorityPtr *int
	if flagPriority >= 0 {
		priorityPtr = &flagPriority
		debug("Updating priority to: %d", flagPriority)
	}

	var dependsOn []string
	if flagDependsOn != "" {
		for _, d := range strings.Split(flagDependsOn, ",") {
			dep := strings.TrimSpace(d)
			if dep != "" {
				dependsOn = append(dependsOn, dep)
			}
		}
		debug("Updating dependencies to: %v", dependsOn)
	}
	// A dependency list is a comma list like --tags: given but empty means
	// "none left", which is why --depends-on "" clears too (decision 15).
	if flagClearDependsOn || (flagWasSet(flagUpdate, "depends-on") && len(dependsOn) == 0) {
		dependsOn = []string{}
	}

	commentBody, err := textFromFlags(flagComment, flagCommentFile, "--comment", "--comment-file")
	if err != nil {
		return err
	}
	commentBody = strings.TrimSpace(commentBody)

	author := flagAuthor
	if author == "" {
		author = currentAuthor()
	}

	// --assignee is the identity when given (the caller is acting as them);
	// otherwise the acting identity is $USER.
	applyOwnershipGuard(cli, flagAssignee)

	if flagEdit {
		existing, err := cli.GetIssue(id)
		if err != nil {
			return err
		}

		// The form starts from the issue's current state with any field flags
		// already applied (decision 7), so a flag seeds the editor form instead
		// of fighting it. A field is only sent when the result actually differs
		// from the current ticket; an untouched form is therefore a no-op
		// rather than a version bump with identical content.
		seedTitle := existing.Title
		if flagWasSet(flagUpdate, "title") {
			seedTitle = flagTitle
		}
		seedDescription := existing.Description
		if flagClearDescription {
			seedDescription = ""
		} else if flagWasSet(flagUpdate, "description") || flagWasSet(flagUpdate, "from-file") {
			seedDescription = flagDescription
		}
		seedType := string(existing.Type)
		if flagWasSet(flagUpdate, "type") {
			seedType = flagType
		}
		seedAssignee := existing.Assignee
		if flagWasSet(flagUpdate, "assignee") {
			seedAssignee = flagAssignee
		}
		seedParent := existing.Parent
		if flagClearParent {
			seedParent = ""
		} else if flagWasSet(flagUpdate, "parent") {
			seedParent = flagParent
		}
		seedPriority := int(existing.Priority)
		if flagWasSet(flagUpdate, "priority") {
			seedPriority = flagPriority
		}
		seedDeps := existing.DependsOn
		if dependsOn != nil {
			seedDeps = dependsOn
		}
		seedTags := existing.Tags
		if flagWasSet(flagUpdate, "tags") {
			seedTags = splitCSV(flagTags)
		}

		title, issueType, assignee, parent, description, priority, deps, tags2, editComment, err := parseIssueFromEditor(
			seedTitle, seedDescription, seedType, seedAssignee, seedParent, seedPriority, seedDeps, seedTags,
		)
		if err != nil {
			return err
		}

		// Compare with what the form was seeded with: a value the user edited
		// in the form wins, and an untouched section leaves the flag value (or
		// the stored value when there was no flag) in place.
		if title != seedTitle {
			flagTitle = title
		}
		if description != seedDescription {
			flagDescription = description
			descriptionCleared = description == ""
			flagClearDescription = false
		}
		if assignee != seedAssignee {
			flagAssignee = assignee
		}
		if parent != seedParent {
			flagParent = parent
			parentCleared = parent == ""
			flagClearParent = false
		}
		if issueType != seedType {
			flagType = issueType
		}
		if priority != seedPriority {
			flagPriority = priority
			priorityPtr = &flagPriority
		}
		if !slices.Equal(deps, seedDeps) {
			// An empty (but non-nil) slice clears the dependency list.
			dependsOn = deps
			if dependsOn == nil {
				dependsOn = []string{}
			}
		}
		if !slices.Equal(tags2, seedTags) {
			// Emptying the tags field has to reach the store even though the
			// joined form is "": that string is what --tags would carry, and
			// tagsEdited is what says the user meant it.
			flagTags = strings.Join(tags2, ",")
			tagsEdited = true
		}
		if editComment != "" && commentBody == "" {
			commentBody = editComment
		}
	}

	debug("Updating issue: %s", id)
	verbose("Updating issue: %s", id)

	// splitCSV never returns nil, so "present but empty" reaches the store as an
	// explicit clear. nil means the caller did not touch the tag list at all.
	var updateTags []string
	if flagWasSet(flagUpdate, "tags") || tagsEdited {
		updateTags = splitCSV(flagTags)
	}

	// The clear intent is what makes an emptied field reach the store; without
	// it the empty value would read as "unchanged".
	var clears []store.ClearField
	if flagClearDescription || descriptionCleared {
		clears = append(clears, store.ClearDescription)
	}
	if flagClearParent || parentCleared {
		clears = append(clears, store.ClearParent)
	}

	// An --edit session that changed nothing is a successful no-op, not an
	// error: the user opened the form, looked, and saved it unchanged.
	if flagTitle == "" && flagDescription == "" && flagAssignee == "" && flagParent == "" &&
		flagType == "" && priorityPtr == nil && dependsOn == nil && updateTags == nil &&
		flagStatus == "" && commentBody == "" && len(clears) == 0 {
		info("No changes to issue %s", id)
		return nil
	}

	issue, err := cli.Update(id, flagTitle, flagDescription, flagAssignee, flagParent, flagType, priorityPtr, dependsOn, updateTags, flagStatus, flagReason, commentBody, author, flagAutoCommit, flagForce, clears...)
	if err != nil {
		return err
	}

	info("%s issue %s", actionVerb("Updated"), issue.ID)

	finishChange(cli)

	return nil
}

// cmdStatusAlias runs a lifecycle alias (close, open) as `update` with the
// status preset, so there is exactly one write path and the aliases accept
// every option update does (decision 10).
func cmdStatusAlias(alias string, status types.Status) error {
	args, err := aliasUpdateArgs(os.Args[2:], alias, status)
	if err != nil {
		return err
	}

	switch status {
	case types.StatusClosed:
		aliasVerb = "Closed"
	case types.StatusOpen:
		aliasVerb = "Opened"
	}

	os.Args = append([]string{os.Args[0], "update"}, args...)
	return cmdUpdate()
}

// aliasUpdateArgs rewrites an alias invocation into the equivalent update
// arguments: the preset --status goes first, then whatever the user passed.
// A --status the user supplied is only an error when it contradicts the alias;
// restating the same status is accepted as redundant.
func aliasUpdateArgs(args []string, alias string, status types.Status) ([]string, error) {
	out := make([]string, 0, len(args)+2)
	out = append(out, "--status", string(status))

	for i := 0; i < len(args); i++ {
		arg := args[i]

		if arg == "--" { // everything after this is positional
			out = append(out, args[i:]...)
			break
		}

		name, value, hasValue, isStatus := parseStatusFlag(arg)
		if !isStatus {
			out = append(out, arg)
			continue
		}

		if !hasValue {
			if i+1 >= len(args) {
				return nil, fmt.Errorf("%s requires a value", name)
			}
			i++
			value = args[i]
		}

		if value != string(status) {
			return nil, fmt.Errorf("'%s' always sets the status to %s: --status %s contradicts it"+
				" (use 'dingles update --status %s' if that is what you meant)", alias, status, value, value)
		}
	}

	return out, nil
}

// parseStatusFlag recognises the --status spellings the flag package accepts so
// an alias can inspect the value before update parses it.
func parseStatusFlag(arg string) (name, value string, hasValue, ok bool) {
	for _, prefix := range []string{"--status", "-status"} {
		if arg != prefix && !strings.HasPrefix(arg, prefix+"=") {
			continue
		}
		if arg == prefix {
			return prefix, "", false, true
		}
		return prefix, strings.TrimPrefix(arg, prefix+"="), true, true
	}
	return "", "", false, false
}

func cmdAssign() error {
	flagAssign := flag.NewFlagSet("assign", flag.ExitOnError)
	flagAssign.BoolVar(&flagNone, "none", false, "Unassign the issue")
	flagAssign.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")
	flagAssign.BoolVar(&flagForce, "force", false, "Take the issue over even if someone else holds it")
	flagAssign.BoolVar(&flagSync, "sync", false, "Commit and push changes")
	flagAssign.BoolVar(&flagIfUnassigned, "if-unassigned", false, "Refuse if the issue already has an assignee")
	flagAssign.IntVar(&flagExpectVersion, "expect-version", 0, "Refuse unless the issue is at this version")

	flagAssign.Usage = func() {
		fmt.Println("Usage: dingles assign [options] <issue-id> [user]")
		fmt.Println("\nSet who holds the issue. With no user it is assigned to you;")
		fmt.Println("with --none (or the unassign alias) it is assigned to nobody.")
		fmt.Println("\nOptions:")
		fmt.Println("  --none                 Unassign the issue")
		fmt.Println("  --if-unassigned        Refuse if the issue already has an assignee")
		fmt.Println("  --expect-version int   Refuse unless the issue is at this version")
		fmt.Println("  --commit               Auto-commit changes")
		fmt.Println("  --sync                 Commit and push changes")
		fmt.Println("  --force                Take the issue over even if someone else holds it")
	}
	parseCommandArgs(flagAssign, os.Args[2:])
	if err := validateExpectVersion(flagAssign); err != nil {
		return err
	}

	// assign takes an optional second positional, so it cannot use the fixed-arity
	// helper: 1 argument is the issue, 2 are the issue and the user.
	if flagAssign.NArg() < 1 || flagAssign.NArg() > 2 {
		return fmt.Errorf("assign takes an issue ID and an optional user: dingles assign <issue-id> [user]")
	}
	if flagNone && flagAssign.NArg() > 1 {
		return fmt.Errorf("assign --none takes no user: --none already means no one holds it")
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	issueID := flagAssign.Arg(0)
	assignee := ""
	switch {
	case flagNone:
		// Unassignment is the one form that carries an empty assignee.
	case flagAssign.NArg() == 2:
		assignee = flagAssign.Arg(1)
	default:
		assignee = currentAuthor()
	}

	// The caller is $USER, not the target: handing your own ticket to somebody
	// else is yours to do, while taking theirs needs --force. (`claim` is the
	// one command where --assignee names the caller, and it does its own guard.)
	applyOwnershipGuard(cli, "")

	issue, err := cli.Assign(issueID, assignee, flagAutoCommit, flagForce)
	if err != nil {
		return err
	}

	if issue.Assignee == "" {
		info("Unassigned issue %s", issue.ID)
	} else {
		info("Assigned issue %s to %s", issue.ID, issue.Assignee)
	}

	finishChange(cli)

	return nil
}

func cmdClaim() error {
	flagClaim := flag.NewFlagSet("claim", flag.ExitOnError)
	flagClaim.StringVar(&flagAssignee, "assignee", "", "Assignee (default: current user)")
	flagClaim.StringVar(&flagComment, "comment", "", "Add a comment with the claim")
	flagClaim.StringVar(&flagCommentFile, "comment-file", "", "Read comment from file ('-' for stdin)")
	flagClaim.StringVar(&flagFromFile, "from-file", "", "Read the claim comment from file ('-' for stdin)")
	flagClaim.StringVar(&flagAuthor, "author", "", "Comment author (defaults to $USER)")
	flagClaim.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")
	flagClaim.BoolVar(&flagForce, "force", false, "Take the issue over even if someone else holds it")
	flagClaim.BoolVar(&flagSync, "sync", false, "Commit and push changes")
	flagClaim.BoolVar(&flagIfUnassigned, "if-unassigned", false, "Refuse if the issue already has an assignee")
	flagClaim.IntVar(&flagExpectVersion, "expect-version", 0, "Refuse unless the issue is at this version")

	flagClaim.Usage = func() {
		fmt.Println("Usage: dingles claim [options] <issue-id>")
		fmt.Println("\nOptions:")
		fmt.Println("  --assignee string      Assignee (default: current user)")
		fmt.Println("  --comment string       Add a comment with the claim")
		fmt.Println("  --comment-file string  Read comment from file ('-' for stdin)")
		fmt.Println("  --from-file string     Read the claim comment from file ('-' for stdin)")
		fmt.Println("  --author string        Comment author (defaults to $USER)")
		fmt.Println("  --if-unassigned        Refuse if the issue already has an assignee")
		fmt.Println("  --expect-version int   Refuse unless the issue is at this version")
		fmt.Println("  --commit               Auto-commit changes")
		fmt.Println("  --sync                 Commit and push changes")
		fmt.Println("  --force                Take the issue over even if someone else holds it")
	}
	parseCommandArgs(flagClaim, os.Args[2:])
	if err := validateExpectVersion(flagClaim); err != nil {
		return err
	}

	if err := requirePositionals(flagClaim, 1, "exactly one issue ID"); err != nil {
		return err
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	assignee := flagAssignee
	if assignee == "" {
		assignee = os.Getenv("USER")
		if assignee == "" {
			assignee = "unknown"
		}
	}

	issueID := flagClaim.Arg(0)
	debug("Claiming issue: %s for assignee: %s", issueID, assignee)
	verbose("Claiming issue: %s", issueID)

	if flagFromFile != "" && flagCommentFile != "" {
		return fmt.Errorf("--from-file and --comment-file are mutually exclusive")
	}
	if flagFromFile != "" {
		// claim has a single long-text field, so --from-file is the file form
		// of --comment.
		flagCommentFile = flagFromFile
	}

	commentBody, err := textFromFlags(flagComment, flagCommentFile, "--comment", "--from-file")
	if err != nil {
		return err
	}
	commentBody = strings.TrimSpace(commentBody)

	author := flagAuthor
	if author == "" {
		author = currentAuthor()
	}

	applyOwnershipGuard(cli, assignee)

	issue, err := cli.Claim(issueID, assignee, commentBody, author, flagAutoCommit, flagForce)
	if err != nil {
		return err
	}

	info("Claimed issue %s (assigned to %s)", issue.ID, issue.Assignee)

	finishChange(cli)

	return nil
}

func cmdReady() error {
	flagReady := flag.NewFlagSet("ready", flag.ExitOnError)
	flagFormat = "table"
	flagReady.StringVar(&flagFormat, "format", "table", "Output format (table, json)")
	flagReady.BoolVar(&flagQuiet, "quiet", false, "Don't print anything if no issues")
	assignee := flagReady.String("assignee", "", "Whose readiness to report (default: you)")

	flagReady.Usage = func() {
		fmt.Println("Usage: dingles ready [options]")
		fmt.Println("\nReady work is what you can start now: open, unblocked, and not")
		fmt.Println("held by somebody else. A ticket whose dependency does not exist")
		fmt.Println("is hidden and reported, because it can never become workable.")
		fmt.Println("\nOptions:")
		fmt.Println("  --format string     Output format (table, json)")
		fmt.Println("  --assignee string   Whose readiness to report (default: you)")
		fmt.Println("  --quiet             Don't print anything if no issues")
	}
	parseCommandArgs(flagReady, os.Args[2:])

	if err := requirePositionals(flagReady, 0, "no arguments"); err != nil {
		return err
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	// Who is asking decides what is ready for them (decision 20). The default is
	// the same identity the ownership guard uses, so "not ready for you" and
	// "refuses to let you touch it" name the same person.
	who := *assignee
	if who == "" {
		who = currentAuthor()
	}

	debug("Fetching ready issues (format=%s, quiet=%v, assignee=%q)", flagFormat, flagQuiet, who)
	verbose("Finding issues with no open dependencies")

	return cli.Ready(flagFormat, who)
}

func cmdStatus() error {
	flagStatus := flag.NewFlagSet("status", flag.ExitOnError)
	format := flagStatus.String("format", "table", "Output format: table or json")
	strict := flagStatus.Bool("strict", false, "Exit non-zero when the report has findings")
	flagStatus.Usage = func() {
		fmt.Println("Usage: dingles status [--format table|json] [--strict]")
		fmt.Println("\nOptions:")
		fmt.Println("  --format string   Output format: table or json (default \"table\")")
		fmt.Println("  --strict          Exit non-zero when the report has findings (for CI)")
	}
	parseCommandArgs(flagStatus, os.Args[2:])

	if err := requirePositionals(flagStatus, 0, "no arguments"); err != nil {
		return err
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	return cli.Status(*format, *strict)
}

func cmdDoctor() error {
	flagDoctor := flag.NewFlagSet("doctor", flag.ExitOnError)
	fix := flagDoctor.Bool("fix", false, "Apply the routine repairs")
	fixBranches := flagDoctor.Bool("fix-branches", false, "Also repair the storage branch (implies --fix)")
	upgrade := flagDoctor.Bool("upgrade", false, "Migrate config.json and generated files to this build's format (plans only, unless --fix)")
	flagDoctor.Usage = func() {
		fmt.Println("Usage: dingles doctor [--fix] [--fix-branches] [--upgrade]")
		fmt.Println("\nOptions:")
		fmt.Println("  --fix           Apply the routine repairs")
		fmt.Println("  --fix-branches  Also move the storage branch (implies --fix)")
		fmt.Println("  --upgrade       Plan an additive migration of config.json,")
		fmt.Println("                  .dingles/README.md and the generated hooks; nothing")
		fmt.Println("                  is written without --fix")
	}
	parseCommandArgs(flagDoctor, os.Args[2:])

	if err := requirePositionals(flagDoctor, 0, "no arguments"); err != nil {
		return err
	}

	if *upgrade {
		// Run before getCLI: the store caches the config it loaded, and the
		// upgraded file has to be what this command's own report sees.
		if err := runUpgrade(*fix); err != nil {
			return err
		}
		if !*fix {
			return nil
		}
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	return cli.Doctor(*fix || *fixBranches, *fixBranches)
}

// upgradeStep is one file the upgrade would touch, and what it would do.
type upgradeStep struct {
	File    string
	Details []string
	Skipped string
}

// runUpgrade plans (and with apply, performs) the additive migration of the
// files dingles generates: config.json, the generated .dingles/README.md and the
// generated hooks.
//
// This is the one command allowed to rewrite an existing config, and only
// additively: every existing value and every key this build does not know is
// preserved, and a schema newer than this build is refused rather than
// downgraded. It never touches the network and never commits, so the result is
// left in the working tree for review.
func runUpgrade(apply bool) error {
	wd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get working directory: %w", err)
	}
	repoRoot, err := git.FindRepoRoot(wd)
	if err != nil {
		return fmt.Errorf("failed to find git repository: %w", err)
	}
	dinglesPath := filepath.Join(repoRoot, dinglesDir)
	configFile := filepath.Join(dinglesPath, "config.json")

	data, err := os.ReadFile(configFile)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("dingles not initialized: %s does not exist (run 'dingles init')", configFile)
		}
		return fmt.Errorf("failed to read %s: %w", configFile, err)
	}

	upgraded, change, err := types.UpgradeConfigJSON(data)
	if err != nil {
		// A schema newer than this build must never be downgraded, and the
		// error says so.
		return err
	}

	var steps []upgradeStep
	if change.Changed {
		steps = append(steps, upgradeStep{
			File:    filepath.Join(dinglesDir, "config.json"),
			Details: change.Summary,
		})
	}

	readmePath := filepath.Join(dinglesPath, "README.md")
	wantReadme := getDingablesReadme(version)
	if existing, readErr := os.ReadFile(readmePath); readErr != nil {
		steps = append(steps, upgradeStep{File: filepath.Join(dinglesDir, "README.md"), Details: []string{"create"}})
	} else if strings.Contains(string(existing), "Generated by dingles ") {
		if string(existing) != wantReadme {
			steps = append(steps, upgradeStep{File: filepath.Join(dinglesDir, "README.md"), Details: []string{"regenerate from this build's template"}})
		}
	} else {
		steps = append(steps, upgradeStep{
			File:    filepath.Join(dinglesDir, "README.md"),
			Skipped: "not generated by dingles (no version stamp): left alone",
		})
	}

	created, refreshed, kept, err := refreshHooks(dinglesPath, false)
	if err != nil {
		return err
	}
	if len(created) > 0 {
		steps = append(steps, upgradeStep{File: filepath.Join(dinglesDir, "hooks") + "/", Details: []string{"create " + strings.Join(created, ", ")}})
	}
	if len(refreshed) > 0 {
		steps = append(steps, upgradeStep{File: filepath.Join(dinglesDir, "hooks") + "/", Details: []string{"refresh " + strings.Join(refreshed, ", ")}})
	}
	if len(kept) > 0 {
		steps = append(steps, upgradeStep{File: filepath.Join(dinglesDir, "hooks") + "/", Skipped: "user-edited, left alone: " + strings.Join(kept, ", ")})
	}

	if !apply {
		if len(steps) == 0 {
			fmt.Println("Already current: nothing to upgrade.")
			return nil
		}
		fmt.Println("Upgrade plan (nothing has been changed):")
		printUpgradeSteps(steps)
		fmt.Println("\nRun 'dingles doctor --upgrade --fix' to apply this plan.")
		return nil
	}

	var applied []upgradeStep
	if change.Changed {
		backup := configFile + ".bak"
		if err := os.WriteFile(backup, data, 0o644); err != nil {
			return fmt.Errorf("failed to keep a backup at %s: %w", backup, err)
		}
		if info, statErr := os.Stat(configFile); statErr == nil {
			if err := os.WriteFile(configFile, upgraded, info.Mode().Perm()); err != nil {
				return fmt.Errorf("failed to write %s: %w", configFile, err)
			}
		} else if err := os.WriteFile(configFile, upgraded, 0o644); err != nil {
			return fmt.Errorf("failed to write %s: %w", configFile, err)
		}
		applied = append(applied, upgradeStep{
			File:    filepath.Join(dinglesDir, "config.json"),
			Details: append(change.Summary, "previous file kept as config.json.bak"),
		})
	}

	if existing, readErr := os.ReadFile(readmePath); readErr == nil {
		switch {
		case string(existing) == wantReadme:
			// Already current.
		case strings.Contains(string(existing), "Generated by dingles "):
			if err := os.WriteFile(readmePath, []byte(wantReadme), 0o644); err != nil {
				return fmt.Errorf("failed to write %s: %w", readmePath, err)
			}
			applied = append(applied, upgradeStep{File: filepath.Join(dinglesDir, "README.md"), Details: []string{"regenerated"}})
		default:
			// No version stamp: either hand-edited or written before the stamp
			// existed. Overwriting cannot be distinguished from destroying the
			// user's notes, so it is reported instead.
			applied = append(applied, upgradeStep{
				File:    filepath.Join(dinglesDir, "README.md"),
				Skipped: "not generated by dingles (no version stamp): left alone",
			})
		}
	} else {
		if err := os.WriteFile(readmePath, []byte(wantReadme), 0o644); err != nil {
			return fmt.Errorf("failed to write %s: %w", readmePath, err)
		}
		applied = append(applied, upgradeStep{File: filepath.Join(dinglesDir, "README.md"), Details: []string{"created"}})
	}

	hookCreated, hookRefreshed, hookKept, err := refreshHooks(dinglesPath, true)
	if err != nil {
		return err
	}
	if len(hookCreated) > 0 {
		applied = append(applied, upgradeStep{File: filepath.Join(dinglesDir, "hooks") + "/", Details: []string{"created " + strings.Join(hookCreated, ", ")}})
	}
	if len(hookRefreshed) > 0 {
		applied = append(applied, upgradeStep{File: filepath.Join(dinglesDir, "hooks") + "/", Details: []string{"refreshed " + strings.Join(hookRefreshed, ", ")}})
	}
	if len(hookKept) > 0 {
		applied = append(applied, upgradeStep{File: filepath.Join(dinglesDir, "hooks") + "/", Skipped: "user-edited, left alone: " + strings.Join(hookKept, ", ")})
	}

	if len(applied) == 0 {
		fmt.Println("Already current: nothing to upgrade.")
		return nil
	}
	fmt.Println("Upgraded:")
	printUpgradeSteps(applied)
	fmt.Println("\nNothing was committed. Review the changes in the working tree and commit them yourself (or run 'dingles sync' for issue storage).")
	return nil
}

// printUpgradeSteps renders a plan or a result, one line per file.
func printUpgradeSteps(steps []upgradeStep) {
	for _, step := range steps {
		if step.Skipped != "" {
			fmt.Printf("  %s: skipped: %s\n", step.File, step.Skipped)
			continue
		}
		fmt.Printf("  %s: %s\n", step.File, strings.Join(step.Details, ", "))
	}
}

func cmdStats() error {
	flagStats := flag.NewFlagSet("stats", flag.ExitOnError)
	format := flagStats.String("format", "table", "Output format: table or json")
	flagStats.Usage = func() {
		fmt.Println("Usage: dingles stats [--format table|json]")
		fmt.Println("\nOptions:")
		fmt.Println("  --format string   Output format: table or json (default \"table\")")
	}
	parseCommandArgs(flagStats, os.Args[2:])

	if err := requirePositionals(flagStats, 0, "no arguments"); err != nil {
		return err
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	debug("Fetching issue statistics")
	verbose("Counting issues by status")

	return cli.Stats(*format)
}

func cmdDep() error {
	if len(os.Args) < 3 {
		return fmt.Errorf("usage: dingles dep <add|remove> <child-id> <parent-id>")
	}

	subcmd := os.Args[2]

	switch subcmd {
	case "add":
		return cmdDepAdd()
	case "remove":
		return cmdDepRemove()
	default:
		return fmt.Errorf("unknown subcommand: %s (use 'add' or 'remove')", subcmd)
	}
}

func cmdDepAdd() error {
	flagDepAdd := flag.NewFlagSet("dep add", flag.ExitOnError)
	flagDepAdd.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")
	flagDepAdd.BoolVar(&flagSync, "sync", false, "Commit and push changes")
	flagDepAdd.BoolVar(&flagForce, "force", false, "Take the child over even if someone else holds it, or record a dependency on a ticket that does not exist")
	flagDepAdd.BoolVar(&flagIfUnassigned, "if-unassigned", false, "Refuse if the child already has an assignee")
	flagDepAdd.IntVar(&flagExpectVersion, "expect-version", 0, "Refuse unless the child is at this version")

	flagDepAdd.Usage = func() {
		fmt.Println("Usage: dingles dep add [options] <child-id> <parent-id>")
		fmt.Println("\nThe parent must be a ticket this repository holds, and a ticket")
		fmt.Println("cannot depend on itself. Adding a dependency it already has does")
		fmt.Println("nothing.")
		fmt.Println("\nOptions:")
		fmt.Println("  --if-unassigned         Refuse if the child already has an assignee")
		fmt.Println("  --expect-version int    Refuse unless the child is at this version")
		fmt.Println("  --commit                Auto-commit changes")
		fmt.Println("  --sync                  Commit and push changes")
		fmt.Println("  --force                 Take the child over even if someone else holds")
		fmt.Println("                          it, or record a dependency on a ticket that does")
		fmt.Println("                          not exist (or set allow_dangling_refs)")
	}

	parseCommandArgs(flagDepAdd, os.Args[3:])
	if err := validateExpectVersion(flagDepAdd); err != nil {
		return err
	}

	if err := requirePositionals(flagDepAdd, 2, "exactly two issue IDs (child and parent)"); err != nil {
		return err
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	childID := flagDepAdd.Arg(0)
	parentID := flagDepAdd.Arg(1)
	debug("Adding dependency: %s depends on %s", childID, parentID)
	verbose("Adding dependency: %s -> %s", childID, parentID)

	applyOwnershipGuard(cli, "")

	if err := cli.DepAdd(childID, parentID, flagAutoCommit, flagForce); err != nil {
		return err
	}

	info("Added dependency: %s depends on %s", childID, parentID)

	finishChange(cli)

	return nil
}

func cmdDepRemove() error {
	flagDepRemove := flag.NewFlagSet("dep remove", flag.ExitOnError)
	flagDepRemove.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")
	flagDepRemove.BoolVar(&flagSync, "sync", false, "Commit and push changes")
	flagDepRemove.BoolVar(&flagForce, "force", false, "Take the child over even if someone else holds it")
	flagDepRemove.BoolVar(&flagIfUnassigned, "if-unassigned", false, "Refuse if the child already has an assignee")
	flagDepRemove.IntVar(&flagExpectVersion, "expect-version", 0, "Refuse unless the child is at this version")

	flagDepRemove.Usage = func() {
		fmt.Println("Usage: dingles dep remove [options] <child-id> <parent-id>")
		fmt.Println("\nRemoving a dependency the ticket does not have does nothing, so this")
		fmt.Println("command can be re-run safely.")
		fmt.Println("\nOptions:")
		fmt.Println("  --if-unassigned         Refuse if the child already has an assignee")
		fmt.Println("  --expect-version int    Refuse unless the child is at this version")
		fmt.Println("  --commit                Auto-commit changes")
		fmt.Println("  --sync                  Commit and push changes")
		fmt.Println("  --force                 Take the child over even if someone else holds it")
	}

	parseCommandArgs(flagDepRemove, os.Args[3:])
	if err := validateExpectVersion(flagDepRemove); err != nil {
		return err
	}

	if err := requirePositionals(flagDepRemove, 2, "exactly two issue IDs (child and parent)"); err != nil {
		return err
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	childID := flagDepRemove.Arg(0)
	parentID := flagDepRemove.Arg(1)
	debug("Removing dependency: %s depends on %s", childID, parentID)
	verbose("Removing dependency: %s -> %s", childID, parentID)

	applyOwnershipGuard(cli, "")

	if err := cli.DepRemove(childID, parentID, flagAutoCommit, flagForce); err != nil {
		return err
	}

	info("Removed dependency: %s depends on %s", childID, parentID)

	finishChange(cli)

	return nil
}

func cmdTree() error {
	flagTree := flag.NewFlagSet("tree", flag.ExitOnError)
	closedFlag := flagTree.Bool("closed", false, "Include closed issues in the tree")
	allFlag := flagTree.Bool("all", false, "Alias for --closed")

	flagTree.Usage = func() {
		fmt.Println("Usage: dingles tree [options] [issue-id]")
		fmt.Println("\nOptions:")
		fmt.Println("  --closed   Include closed issues in the tree")
		fmt.Println("  --all      Alias for --closed")
	}
	parseCommandArgs(flagTree, os.Args[2:])

	if flagTree.NArg() > 1 {
		return requirePositionals(flagTree, 1, "at most one issue ID")
	}

	id := ""
	if flagTree.NArg() > 0 {
		id = flagTree.Arg(0)
	}

	includeClosed := *closedFlag || *allFlag

	cli, err := getCLI()
	if err != nil {
		return err
	}

	if id != "" {
		debug("Showing dependency tree for issue: %s", id)
		verbose("Showing dependency tree: %s", id)
	} else {
		debug("Showing full dependency tree")
		verbose("Showing dependency tree")
	}

	return cli.DepTree(id, includeClosed)
}

func cmdDelete() error {
	flagDelete := flag.NewFlagSet("delete", flag.ExitOnError)
	flagDelete.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")
	flagDelete.BoolVar(&flagForce, "force", false, "Delete it even if someone else holds it")
	flagDelete.BoolVar(&flagSync, "sync", false, "Commit and push changes")
	flagDelete.BoolVar(&flagIfUnassigned, "if-unassigned", false, "Refuse if the issue already has an assignee")
	flagDelete.IntVar(&flagExpectVersion, "expect-version", 0, "Refuse unless the issue is at this version")

	var refOpts store.ReferenceOptions
	flagDelete.BoolVar(&refOpts.UpdateDeps, "update-deps", false, "Drop the references other tickets hold into this one")
	flagDelete.BoolVar(&refOpts.AllowDanglingRefs, "allow-dangling-refs", false, "Delete it anyway, leaving those references broken")
	flagDelete.BoolVar(&refOpts.AllowOrphans, "allow-orphans", false, "Delete it even though children name it as their parent")

	flagDelete.Usage = func() {
		fmt.Println("Usage: dingles delete [options] <issue-id>")
		fmt.Println("\nOptions:")
		fmt.Println("  --if-unassigned         Refuse if the issue already has an assignee")
		fmt.Println("  --expect-version int    Refuse unless the issue is at this version")
		fmt.Println("  --update-deps           Drop the references other tickets hold into this one")
		fmt.Println("  --allow-dangling-refs   Delete it anyway, leaving those references broken")
		fmt.Println("  --allow-orphans         Delete it even though children name it as their parent")
		fmt.Println("  --commit                Auto-commit changes")
		fmt.Println("  --sync                  Commit and push changes")
		fmt.Println("  --force                 Delete it even if someone else holds it")
	}
	parseCommandArgs(flagDelete, os.Args[2:])
	if err := validateExpectVersion(flagDelete); err != nil {
		return err
	}

	if err := requirePositionals(flagDelete, 1, "exactly one issue ID"); err != nil {
		return err
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	issueID := flagDelete.Arg(0)
	debug("Deleting issue: %s", issueID)
	verbose("Deleting issue: %s", issueID)

	applyOwnershipGuard(cli, "")

	outcome, err := cli.DeleteWithOptions(issueID, flagAutoCommit, flagForce, refOpts)
	if err != nil {
		return err
	}

	info("Deleted issue %s", issueID)
	reportRemoval(outcome)

	finishChange(cli)

	return nil
}

// reportRemoval names what a removal did to the tickets that pointed at it: the
// rewrites it performed, and every reference it left broken on request.
func reportRemoval(outcome store.RemovalOutcome) {
	if len(outcome.Rewritten) > 0 {
		info("Rewrote %d ticket(s) so they no longer point at it: %s",
			len(outcome.Rewritten), strings.Join(outcome.Rewritten, ", "))
	}
	for _, dangling := range outcome.Dangling {
		warn("kept a broken reference: %s", dangling)
	}
}

func cmdCompact() error {
	flagCompact := flag.NewFlagSet("compact", flag.ExitOnError)
	flagCompact.BoolVar(&flagQuiet, "quiet", false, "Don't print info message")
	flagCompact.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")

	var opts store.RemovalOptions
	flagCompact.BoolVar(&opts.DryRun, "dry-run", false, "Show what would be removed without making changes")
	flagCompact.BoolVar(&opts.UpdateDeps, "update-deps", false, "Drop the references other tickets hold into the closed ones")
	flagCompact.BoolVar(&opts.AllowDanglingRefs, "allow-dangling-refs", false, "Remove them anyway, leaving those references broken")
	flagCompact.BoolVar(&opts.AllowOrphans, "allow-orphans", false, "Remove them even though children name them as parents")

	flagCompact.Usage = func() {
		fmt.Println("Usage: dingles compact [options]")
		fmt.Println("\nOptions:")
		fmt.Println("  --dry-run               Show what would be removed without making changes")
		fmt.Println("  --update-deps           Drop the references other tickets hold into the closed ones")
		fmt.Println("  --allow-dangling-refs   Remove them anyway, leaving those references broken")
		fmt.Println("  --allow-orphans         Remove them even though children name them as parents")
		fmt.Println("  --commit                Auto-commit changes")
		fmt.Println("  --quiet                 Don't print info message")
	}
	parseCommandArgs(flagCompact, os.Args[2:])

	if err := requirePositionals(flagCompact, 0, "no arguments"); err != nil {
		return err
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	debug("Compacting closed issues")
	verbose("Compacting closed issues")

	outcome, err := cli.CompactWithOptions(flagAutoCommit, opts)
	if err != nil {
		return err
	}

	if opts.DryRun {
		info("Would remove %d closed issue(s)", len(outcome.Removed))
	} else if !flagQuiet {
		info("Compacted %d closed issue(s)", len(outcome.Removed))
	}
	reportRemoval(outcome)

	if !opts.DryRun {
		finishChange(cli)
	}
	return nil
}

func cmdMerge() error {
	flagMerge := flag.NewFlagSet("merge", flag.ExitOnError)
	flagMerge.BoolVar(&flagDryRun, "dry-run", false, "Show what would be merged without making changes")
	flagMerge.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")

	flagMerge.Usage = func() {
		fmt.Println("Usage: dingles merge [source-branch] [options]")
		fmt.Println("\nArguments:")
		fmt.Println("  source-branch   Read the issues from that branch instead of the working tree")
		fmt.Println("\nOptions:")
		fmt.Println("  --commit        Auto-commit changes")
		fmt.Println("  --dry-run       Show what would be merged without making changes")
	}
	parseCommandArgs(flagMerge, os.Args[2:])

	if flagMerge.NArg() > 1 {
		flagMerge.Usage()
		return fmt.Errorf("unexpected argument(s): %s\nRun 'dingles merge --help' for valid options",
			strings.Join(flagMerge.Args()[1:], " "))
	}

	sourceBranch := flagMerge.Arg(0)
	debug("Merging issues from: %q", sourceBranch)
	verbose("Merging issues from: %q", sourceBranch)

	cli, err := getCLI()
	if err != nil {
		return err
	}

	outcome, err := cli.Merge(sourceBranch, flagDryRun, flagAutoCommit)
	if err != nil {
		return err
	}

	reportMerge(outcome, flagDryRun)
	if flagDryRun {
		return nil
	}

	finishChange(cli)
	return nil
}

// reportMerge says what the merge found in the source and what it wrote. A
// conflict is named individually because it is the one outcome the user has to
// act on: the merge leaves both sides alone rather than guessing.
func reportMerge(outcome store.MergeOutcome, dryRun bool) {
	verb := "Merged"
	if dryRun {
		verb = "Would merge"
	}

	where := outcome.Where
	if len(outcome.Layouts) > 0 {
		where += " (" + strings.Join(outcome.Layouts, " and ") + " layout)"
	}

	parts := []string{fmt.Sprintf("%d added", len(outcome.Added))}
	if len(outcome.Present) > 0 {
		parts = append(parts, fmt.Sprintf("%d already here", len(outcome.Present)))
	}
	if len(outcome.Conflicting) > 0 {
		parts = append(parts, fmt.Sprintf("%d conflicting", len(outcome.Conflicting)))
	}
	info("%s from %s: %s", verb, where, strings.Join(parts, ", "))

	for _, problem := range outcome.Problems {
		warn("%s", problem)
	}
	for _, id := range outcome.Conflicting {
		warn("%s is here and in the source with different content; it was left alone", id)
	}
}

// cmdHook runs one generated hook's check. Every path out of it is a clean
// exit unless the check has a verdict: a hook that fails because the repository
// is unusual (no git, no config, unreadable config) would block work it cannot
// understand, which is worse than saying nothing.
func cmdHook() error {
	name := ""
	if len(os.Args) > 2 {
		name = os.Args[2]
	}
	switch name {
	case "pre-push":
	case "pre-commit", "post-merge":
		// Intentional no-ops, documented in the scripts themselves.
		return nil
	default:
		return fmt.Errorf("unknown hook %q (known hooks: pre-commit, pre-push, post-merge)", name)
	}

	wd, err := os.Getwd()
	if err != nil {
		return nil
	}
	repoRoot, err := git.FindRepoRoot(wd)
	if err != nil {
		return nil
	}

	blocked, status := commands.HookBlocked(repoRoot)
	if !blocked {
		return nil
	}
	fmt.Fprintln(os.Stderr, commands.HookMessage(repoRoot, status))
	os.Exit(1)
	return nil
}

// installHook copies one generated hook into place. A destination that holds a
// hook dingles did not generate is left alone and reported: silently replacing
// husky's or the repository's own pre-commit hook would disable a check the user
// chose, which is not a decision an installer gets to make.
func installHook(src, dst, name string) (bool, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		if os.IsNotExist(err) {
			verbose("No %s hook to install", name)
			return false, nil
		}
		return false, fmt.Errorf("failed to read %s: %w", src, err)
	}

	if existing, err := os.ReadFile(dst); err == nil {
		if !isGeneratedHook(string(existing)) {
			info("Skipped %s: an existing hook dingles did not generate is installed", name)
			info("  to replace it yourself: rm %s && dingles hooks", dst)
			return false, nil
		}
	} else if !os.IsNotExist(err) {
		return false, fmt.Errorf("failed to inspect %s: %w", dst, err)
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return false, fmt.Errorf("failed to create hooks directory: %w", err)
	}
	if err := os.WriteFile(dst, data, 0755); err != nil {
		return false, fmt.Errorf("failed to write %s: %w", dst, err)
	}
	verbose("Installed %s", name)
	return true, nil
}

func cmdHooks() error {
	flagHooks := flag.NewFlagSet("hooks", flag.ExitOnError)
	flagHooks.BoolVar(&flagShared, "shared", false, "Install hooks in .dingles-hooks/ and configure git hooksPath")

	flagHooks.Usage = func() {
		fmt.Println("Usage: dingles hooks [options]")
		fmt.Println("\nOptions:")
		fmt.Println("  --shared   Install hooks in .dingles-hooks/ and configure git hooksPath")
	}
	parseCommandArgs(flagHooks, os.Args[2:])

	if err := requirePositionals(flagHooks, 0, "no arguments"); err != nil {
		return err
	}

	wd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get working directory: %w", err)
	}

	repoRoot, err := git.FindRepoRoot(wd)
	if err != nil {
		return fmt.Errorf("failed to find git repository: %w", err)
	}

	hooksSrcDir := filepath.Join(repoRoot, dinglesDir, "hooks")
	hooksDestDir := filepath.Join(repoRoot, ".dingles-hooks")

	if flagShared {
		verbose("Installing shared hooks to %s", hooksDestDir)

		if err := os.MkdirAll(hooksDestDir, 0755); err != nil {
			return fmt.Errorf("failed to create hooks directory: %w", err)
		}

		files := []string{"pre-commit", "pre-push", "post-merge"}
		for _, f := range files {
			src := filepath.Join(hooksSrcDir, f)
			dst := filepath.Join(hooksDestDir, f)

			installed, err := installHook(src, dst, f)
			if err != nil {
				return err
			}
			if !installed {
				continue
			}
		}

		err := exec.Command("git", "-C", repoRoot, "config", "core.hooksPath", ".dingles-hooks").Run()
		if err != nil {
			return fmt.Errorf("failed to configure git hooksPath: %w", err)
		}

		info("Installed shared hooks to .dingles-hooks/ (git hooksPath already set)")
		info("Commit the hooks: git add .dingles-hooks/ && git commit -m 'Add dingles git hooks'")
	} else {
		gitClient, err := git.New(repoRoot)
		if err != nil {
			return fmt.Errorf("failed to create git client: %w", err)
		}
		hooksDir, err := gitClient.HooksDir()
		if err != nil {
			return err
		}
		verbose("Installing hooks to %s", hooksDir)

		files := []string{"pre-commit", "pre-push", "post-merge"}
		for _, f := range files {
			src := filepath.Join(hooksSrcDir, f)
			dst := filepath.Join(hooksDir, f)

			if _, err := installHook(src, dst, f); err != nil {
				return err
			}
		}

		info("Installed hooks to %s", hooksDir)
	}

	return nil
}

func usage() error {
	fmt.Print(`dingles - Simple issue tracker for AI agents

Usage: dingles [options] <command> [command-options]

Global Options:
  --help        Show this help message
  --verbose     Show verbose/informational messages
  --debug       Show debug messages (most verbose)
  --no-git      Disable git integration
  --quiet       Suppress storage warnings and non-essential messages
  --mode        Override the configured storage mode (current or branch)

Commands:
  init              Initialize dingles (use --agents for AI setup)
  create            Create a new issue
  list              List all issues
  show              Show issue details
  update            Update an issue
  edit              Edit an issue in $EDITOR (alias of 'update --edit')
  close             Close an issue (alias of 'update --status closed')
  open              Reopen an issue (alias of 'update --status open')
  assign            Set who holds an issue ('assign <id> [user]', --none to clear)
  unassign          Unassign an issue (alias of 'assign --none')
  claim             Claim an issue (mark as in_progress)
  ready             List issues with no open dependencies
  status            Report issue-storage health (read-only)
  doctor            Repair issue-storage drift (--fix, --fix-branches)
  sync              Commit pending issue changes and push them
  fetch             Fetch issue changes from the remote
  config            Show the config schema and what this repository is missing
  stats             Show issue statistics
  dep               Add or remove dependencies
  tree              Show dependency tree
  delete            Delete an issue
  compact           Remove closed issues from issue storage
  merge             Merge issue files from another branch
  hooks             Install git hooks for dingles
  version           Show version information

Use "dingles <command> --help" for help on a specific command.

Examples:
  dingles init --agents
  dingles create --priority 0 "Important task"
  dingles list --status open
  dingles show ding-abc123
  dingles close --reason "Fixed" ding-abc123
  dingles dep add child-issue parent-issue
  dingles --verbose create "Task with details"

Environment variables:
  DINGLES_DIR       Override the .dingles directory location
`)
	return nil
}
