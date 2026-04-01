package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"peterw.io/dingles/internal/commands"
	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/store"
)

const (
	dinglesDir = ".dingles"
)

var (
	flagQuiet       bool
	flagVerbose     bool
	flagDebug       bool
	flagFormat      string
	flagNoGit       bool
	flagAutoCommit  bool
	flagPriority    int
	flagStatus      int
	flagType        string
	flagAssignee    string
	flagParent      string
	flagDependsOn   string
	flagTags        string
	flagDescription string
)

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

func parseGlobalFlagsAndFilter() (showHelp bool, helpCmd string) {
	var remaining []string
	seenCommand := false

	for i := 1; i < len(os.Args); i++ {
		arg := os.Args[i]

		if !seenCommand {
			switch arg {
			case "-h", "--help":
				if i == 1 || (i == 2 && (os.Args[1] == "-h" || os.Args[1] == "--help" || os.Args[1] == "-v" || os.Args[1] == "--verbose" || os.Args[1] == "-d" || os.Args[1] == "--debug" || os.Args[1] == "--no-git")) {
					showHelp = true
					continue
				}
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
			case "help":
				showHelp = true
				if len(os.Args) > 2 && !strings.HasPrefix(os.Args[2], "-") {
					helpCmd = os.Args[2]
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
		fmt.Print(`Usage: dingles init

Initialize dingles in the current directory. Creates the .dingles directory
and events.jsonl file for storing issues.

Example:
  dingles init
`)
	case "create":
		fmt.Print(`Usage: dingles create [options] <title>

Create a new issue with the given title.

Options:
  -description string   Issue description
  -type string         Issue type (task, bug, epic) (default "task")
  -priority int        Priority (0-4, lower is higher) (default 1)
  -assignee string     Assignee
  -parent string       Parent issue ID
  -depends-on string   Comma-separated dependency IDs
  -tags string         Comma-separated tags
  -commit              Auto-commit changes

Example:
  dingles create --priority 0 "Important task"
  dingles create -t bug "Fix login bug"
`)
	case "list":
		fmt.Print(`Usage: dingles list [options]

List all issues.

Options:
  -status string       Filter by status (open, in_progress, closed)
  -type string         Filter by type (task, bug, epic)
  -format string       Output format (table, json) (default "table")

Example:
  dingles list
  dingles list --status open
  dingles list -t bug -f json
`)
	case "show":
		fmt.Print(`Usage: dingles show [options] <issue-id>

Show detailed information about an issue.

Options:
  -format string   Output format (table, json) (default "table")

Example:
  dingles show ding-abc123
`)
	case "update":
		fmt.Print(`Usage: dingles update [options] <issue-id>

Update an existing issue.

Options:
  -description string   New description
  -assignee string      New assignee
  -priority int         New priority (0-4)
  -status int           New status (0=open, 1=in_progress, 2=closed)
  -depends-on string    Comma-separated dependency IDs
  -commit               Auto-commit changes

Example:
  dingles update --priority 0 ding-abc123
  dingles update --status 1 ding-abc123
`)
	case "close":
		fmt.Print(`Usage: dingles close [options] <issue-id>

Close an issue.

Options:
  -reason string   Reason for closing
  -commit          Auto-commit changes

Example:
  dingles close --reason "Fixed" ding-abc123
`)
	case "claim":
		fmt.Print(`Usage: dingles claim [options] <issue-id>

Claim an issue (marks it as in_progress and assigns it).

Options:
  -assignee string   Assignee (default: current user)
  -commit            Auto-commit changes

Example:
  dingles claim ding-abc123
  dingles claim --assignee john ding-abc123
`)
	case "ready":
		fmt.Print(`Usage: dingles ready [options]

List issues with no open dependencies (ready to work on).

Options:
  -format string   Output format (table, json) (default "table")
  -quiet           Don't print anything if no issues

Example:
  dingles ready
  dingles ready -f json
`)
	case "stats":
		fmt.Print(`Usage: dingles stats

Show statistics about issues (total, open, closed).

Example:
  dingles stats
`)
	case "dep":
		fmt.Print(`Usage: dingles dep <add|remove> <child-id> <parent-id> [options]

Add or remove dependencies between issues.

Subcommands:
  add     Add a dependency (child depends on parent)
  remove  Remove a dependency

Options:
  -commit   Auto-commit changes

Example:
  dingles dep add child-issue parent-issue
  dingles dep remove child-issue parent-issue
`)
	case "tree":
		fmt.Print(`Usage: dingles tree [options] [issue-id]

Show dependency tree. If issue-id is provided, shows the tree starting
from that issue. Otherwise, shows all top-level issues.

Example:
  dingles tree
  dingles tree ding-abc123
`)
	case "delete":
		fmt.Print(`Usage: dingles delete [options] <issue-id>

Delete an issue.

Options:
  -commit   Auto-commit changes

Example:
  dingles delete ding-abc123
`)
	case "compact":
		fmt.Print(`Usage: dingles compact

Compact the events file by removing closed issues. This keeps the
events file lean while preserving all open issues.

Example:
  dingles compact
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

func run() error {
	showHelp, helpCmd := parseGlobalFlagsAndFilter()

	if showHelp && helpCmd == "" {
		return usage()
	}

	if showHelp && helpCmd != "" {
		showCommandHelp(helpCmd)
		return nil
	}

	if len(os.Args) < 2 {
		return usage()
	}

	cmd := os.Args[1]

	switch cmd {
	case "help":
		return usage()
	case "init":
		return cmdInit()
	case "create":
		return cmdCreate()
	case "list":
		return cmdList()
	case "show":
		return cmdShow()
	case "update":
		return cmdUpdate()
	case "close":
		return cmdClose()
	case "claim":
		return cmdClaim()
	case "ready":
		return cmdReady()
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
	default:
		return fmt.Errorf("unknown command: %s", cmd)
	}
}

func getCLI() (*commands.CLI, error) {
	wd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("failed to get working directory: %w", err)
	}

	repoRoot, err := git.FindRepoRoot(wd)
	if err != nil {
		return nil, fmt.Errorf("failed to find git repository: %w", err)
	}

	dinglesPath := filepath.Join(repoRoot, dinglesDir)
	s, err := store.New(dinglesPath)
	if err != nil {
		return nil, fmt.Errorf("failed to create store: %w", err)
	}

	var g *git.Git
	if !flagNoGit {
		g, err = git.New(repoRoot)
		if err != nil {
			return nil, fmt.Errorf("failed to create git client: %w", err)
		}
	}

	cli := commands.New(s, g)
	cli.SetQuiet(flagQuiet)
	debug("CLI initialized with quiet=%v, verbose=%v, debug=%v", flagQuiet, flagVerbose, flagDebug)
	return cli, nil
}

func cmdInit() error {
	wd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get working directory: %w", err)
	}

	dinglesPath := filepath.Join(wd, dinglesDir)
	verbose("Creating .dingles directory at %s", dinglesPath)

	if err := os.MkdirAll(dinglesPath, 0755); err != nil {
		return fmt.Errorf("failed to create .dingles directory: %w", err)
	}

	eventsFile := filepath.Join(dinglesPath, "events.jsonl")
	debug("Creating events file at %s", eventsFile)

	f, err := os.Create(eventsFile)
	if err != nil {
		return fmt.Errorf("failed to create events file: %w", err)
	}
	f.Close()

	info("Initialized dingles in %s", dinglesPath)
	verbose("Events file created: %s", eventsFile)
	return nil
}

func cmdCreate() error {
	flagCreate := flag.NewFlagSet("create", flag.ExitOnError)
	flagCreate.StringVar(&flagDescription, "description", "", "Issue description")
	flagCreate.StringVar(&flagType, "type", "task", "Issue type (task, bug, epic)")
	flagCreate.IntVar(&flagPriority, "priority", 1, "Priority (0-4, lower is higher)")
	flagCreate.StringVar(&flagAssignee, "assignee", "", "Assignee")
	flagCreate.StringVar(&flagParent, "parent", "", "Parent issue ID")
	flagCreate.StringVar(&flagDependsOn, "depends-on", "", "Comma-separated dependency IDs")
	flagCreate.StringVar(&flagTags, "tags", "", "Comma-separated tags")
	flagCreate.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")

	flagCreate.Usage = func() {
		fmt.Println("Usage: dingles create [options] <title>")
		fmt.Println("\nOptions:")
		flagCreate.PrintDefaults()
	}
	flagCreate.Parse(os.Args[2:])

	title := flagCreate.Arg(0)
	if title == "" {
		flagCreate.Usage()
		return fmt.Errorf("title is required")
	}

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

	cli, err := getCLI()
	if err != nil {
		return err
	}

	debug("Creating issue: title=%q, type=%s, priority=%d", title, flagType, flagPriority)
	verbose("Creating issue: %s", title)

	issue, err := cli.Create(title, flagDescription, flagType, flagAssignee, flagParent, flagPriority, dependsOn, tags, flagAutoCommit)
	if err != nil {
		return err
	}

	info("Created issue %s", issue.ID)
	verbose("Issue ID: %s, Type: %s, Priority: P%d", issue.ID, issue.Type, issue.Priority)
	return nil
}

func cmdList() error {
	flagList := flag.NewFlagSet("list", flag.ExitOnError)
	status := flagList.String("status", "", "Filter by status (open, in_progress, closed)")
	issueType := flagList.String("type", "", "Filter by type (task, bug, epic)")
	flagFormat = "table"
	flagList.StringVar(&flagFormat, "format", "table", "Output format (table, json)")

	flagList.Usage = func() {
		fmt.Println("Usage: dingles list [options]")
		fmt.Println("\nOptions:")
		flagList.PrintDefaults()
	}
	flagList.Parse(os.Args[2:])

	cli, err := getCLI()
	if err != nil {
		return err
	}

	verbose("Listing issues (status=%q, type=%q, format=%s)", *status, *issueType, flagFormat)
	return cli.List(*status, *issueType, flagFormat)
}

func cmdShow() error {
	flagShow := flag.NewFlagSet("show", flag.ExitOnError)
	flagFormat = "table"
	flagShow.StringVar(&flagFormat, "format", "table", "Output format (table, json)")

	flagShow.Usage = func() {
		fmt.Println("Usage: dingles show [options] <issue-id>")
		fmt.Println("\nOptions:")
		flagShow.PrintDefaults()
	}
	flagShow.Parse(os.Args[2:])

	if flagShow.NArg() < 1 {
		flagShow.Usage()
		return fmt.Errorf("issue ID is required")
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
	flagUpdate.StringVar(&flagDescription, "description", "", "New description")
	flagUpdate.StringVar(&flagAssignee, "assignee", "", "New assignee")
	flagUpdate.IntVar(&flagPriority, "priority", -1, "New priority (0-4)")
	flagUpdate.IntVar(&flagStatus, "status", -1, "New status (0=open, 1=in_progress, 2=closed)")
	flagUpdate.StringVar(&flagDependsOn, "depends-on", "", "Comma-separated dependency IDs")
	flagUpdate.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")

	flagUpdate.Usage = func() {
		fmt.Println("Usage: dingles update [options] <issue-id>")
		fmt.Println("\nOptions:")
		flagUpdate.PrintDefaults()
	}
	flagUpdate.Parse(os.Args[2:])

	if flagUpdate.NArg() < 1 {
		flagUpdate.Usage()
		return fmt.Errorf("issue ID is required")
	}

	id := flagUpdate.Arg(0)

	cli, err := getCLI()
	if err != nil {
		return err
	}

	var statusPtr *int
	if flagStatus >= 0 {
		statusPtr = &flagStatus
		debug("Updating status to: %d", flagStatus)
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

	debug("Updating issue: %s", id)
	verbose("Updating issue: %s", id)

	issue, err := cli.Update(id, "", flagDescription, flagAssignee, statusPtr, nil, dependsOn, flagAutoCommit)
	if err != nil {
		return err
	}

	info("Updated issue %s", issue.ID)
	return nil
}

func cmdClose() error {
	flagClose := flag.NewFlagSet("close", flag.ExitOnError)
	reason := flagClose.String("reason", "", "Reason for closing")
	flagClose.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")

	flagClose.Usage = func() {
		fmt.Println("Usage: dingles close [options] <issue-id>")
		fmt.Println("\nOptions:")
		flagClose.PrintDefaults()
	}
	flagClose.Parse(os.Args[2:])

	if flagClose.NArg() < 1 {
		flagClose.Usage()
		return fmt.Errorf("issue ID is required")
	}

	issueID := flagClose.Arg(0)
	cli, err := getCLI()
	if err != nil {
		return err
	}

	debug("Closing issue: %s, reason: %q", issueID, *reason)
	verbose("Closing issue: %s", issueID)

	issue, err := cli.Close(issueID, *reason, flagAutoCommit)
	if err != nil {
		return err
	}

	info("Closed issue %s", issue.ID)
	return nil
}

func cmdClaim() error {
	flagClaim := flag.NewFlagSet("claim", flag.ExitOnError)
	flagClaim.StringVar(&flagAssignee, "assignee", "", "Assignee (default: current user)")
	flagClaim.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")

	flagClaim.Usage = func() {
		fmt.Println("Usage: dingles claim [options] <issue-id>")
		fmt.Println("\nOptions:")
		flagClaim.PrintDefaults()
	}
	flagClaim.Parse(os.Args[2:])

	if flagClaim.NArg() < 1 {
		flagClaim.Usage()
		return fmt.Errorf("issue ID is required")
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

	issue, err := cli.Claim(issueID, assignee, flagAutoCommit)
	if err != nil {
		return err
	}

	info("Claimed issue %s (assigned to %s)", issue.ID, issue.Assignee)
	return nil
}

func cmdReady() error {
	flagReady := flag.NewFlagSet("ready", flag.ExitOnError)
	flagFormat = "table"
	flagReady.StringVar(&flagFormat, "format", "table", "Output format (table, json)")
	flagReady.BoolVar(&flagQuiet, "quiet", false, "Don't print anything if no issues")

	flagReady.Usage = func() {
		fmt.Println("Usage: dingles ready [options]")
		fmt.Println("\nOptions:")
		flagReady.PrintDefaults()
	}
	flagReady.Parse(os.Args[2:])

	cli, err := getCLI()
	if err != nil {
		return err
	}

	debug("Fetching ready issues (format=%s, quiet=%v)", flagFormat, flagQuiet)
	verbose("Finding issues with no open dependencies")

	return cli.Ready(flagFormat)
}

func cmdStats() error {
	flagStats := flag.NewFlagSet("stats", flag.ExitOnError)
	flagStats.Usage = func() {
		fmt.Println("Usage: dingles stats")
	}
	flagStats.Parse(os.Args[2:])

	cli, err := getCLI()
	if err != nil {
		return err
	}

	debug("Fetching issue statistics")
	verbose("Counting issues by status")

	return cli.Stats()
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

	flagDepAdd.Parse(os.Args[3:])

	if flagDepAdd.NArg() < 2 {
		flagDepAdd.Usage()
		return fmt.Errorf("child and parent issue IDs are required")
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	childID := flagDepAdd.Arg(0)
	parentID := flagDepAdd.Arg(1)
	debug("Adding dependency: %s depends on %s", childID, parentID)
	verbose("Adding dependency: %s -> %s", childID, parentID)

	if err := cli.DepAdd(childID, parentID, flagAutoCommit); err != nil {
		return err
	}

	info("Added dependency: %s depends on %s", childID, parentID)
	return nil
}

func cmdDepRemove() error {
	flagDepRemove := flag.NewFlagSet("dep remove", flag.ExitOnError)
	flagDepRemove.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")

	flagDepRemove.Parse(os.Args[3:])

	if flagDepRemove.NArg() < 2 {
		flagDepRemove.Usage()
		return fmt.Errorf("child and parent issue IDs are required")
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	childID := flagDepRemove.Arg(0)
	parentID := flagDepRemove.Arg(1)
	debug("Removing dependency: %s depends on %s", childID, parentID)
	verbose("Removing dependency: %s -> %s", childID, parentID)

	if err := cli.DepRemove(childID, parentID, flagAutoCommit); err != nil {
		return err
	}

	info("Removed dependency: %s depends on %s", childID, parentID)
	return nil
}

func cmdTree() error {
	flagTree := flag.NewFlagSet("tree", flag.ExitOnError)

	flagTree.Usage = func() {
		fmt.Println("Usage: dingles tree [options] [issue-id]")
	}
	flagTree.Parse(os.Args[2:])

	var id string
	if flagTree.NArg() > 0 {
		id = flagTree.Arg(0)
	}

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

	return cli.DepTree(id)
}

func cmdDelete() error {
	flagDelete := flag.NewFlagSet("delete", flag.ExitOnError)
	flagDelete.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")

	flagDelete.Usage = func() {
		fmt.Println("Usage: dingles delete [options] <issue-id>")
		fmt.Println("\nOptions:")
		flagDelete.PrintDefaults()
	}
	flagDelete.Parse(os.Args[2:])

	if flagDelete.NArg() < 1 {
		flagDelete.Usage()
		return fmt.Errorf("issue ID is required")
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	issueID := flagDelete.Arg(0)
	debug("Deleting issue: %s", issueID)
	verbose("Deleting issue: %s", issueID)

	if err := cli.Delete(issueID, flagAutoCommit); err != nil {
		return err
	}

	info("Deleted issue %s", issueID)
	return nil
}

func cmdCompact() error {
	cli, err := getCLI()
	if err != nil {
		return err
	}

	debug("Compacting closed issues from events file")
	verbose("Compacting closed issues")

	if err := cli.Compact(); err != nil {
		return err
	}

	info("Compacted closed issues")
	return nil
}

func usage() error {
	fmt.Print(`dingles - Simple issue tracker for AI agents

Usage: dingles [options] <command> [command-options]

Global Options:
  -h, --help        Show this help message
  -v, --verbose     Show verbose/informational messages
  -d, --debug       Show debug messages (most verbose)
  --no-git          Disable git integration

Commands:
  init              Initialize dingles in the current directory
  create            Create a new issue
  list              List all issues
  show              Show issue details
  update            Update an issue
  close             Close an issue
  claim             Claim an issue (mark as in_progress)
  ready             List issues with no open dependencies
  stats             Show issue statistics
  dep               Add or remove dependencies
  tree              Show dependency tree
  delete            Delete an issue
  compact           Compact closed issues from events file

Use "dingles <command> --help" for help on a specific command.

Examples:
  dingles init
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
