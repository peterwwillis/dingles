package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"peterw.io/dingles/internal/commands"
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
	flagAgents      bool
	flagShared      bool
	flagEdit        bool
	flagSync        bool
	flagComment     string
	flagCommentFile string
	flagFromFile    string
	flagAuthor      string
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

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func hasUncommittedChanges(repoPath string) bool {
	args := []string{"-C", repoPath, "status", "--porcelain", ".dingles/"}
	cmd := exec.Command("git", args...)
	output, err := cmd.Output()
	if err != nil {
		return false
	}
	return len(strings.TrimSpace(string(output))) > 0
}

func syncChanges(repoPath, branch string) error {
	gitClient, err := git.New(repoPath)
	if err != nil {
		return fmt.Errorf("not a git repository: %w", err)
	}

	if err := gitClient.Commit("dingles: sync changes", []string{".dingles/"}); err != nil {
		return fmt.Errorf("failed to commit: %w", err)
	}

	if gitClient.HasRemote() {
		if err := gitClient.Push(branch); err != nil {
			return fmt.Errorf("failed to push: %w", err)
		}
	}

	return nil
}

func showSyncWarning(repoPath string) {
	fmt.Fprintf(stderr, "Warning: Issue changes are local. Run 'git add .dingles/ && git commit -m \"Update issues\"' to sync.\n")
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

func getIssuesBranch(repoPath string) string {
	configFile := filepath.Join(repoPath, ".dingles", "config.json")
	data, err := os.ReadFile(configFile)
	if err != nil {
		return "issues"
	}

	var cfg types.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return "issues"
	}

	if cfg.IssuesBranch != "" {
		return cfg.IssuesBranch
	}
	return "issues"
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

func parseIssueFromEditor(title, description, issueType, assignee, parent string, priority int, dependsOn, tags []string) (string, string, string, string, string, int, []string, []string, string, error) {
	descPlaceholder := description
	if descPlaceholder == "" {
		descPlaceholder = "<enter description>"
	}
	template := fmt.Sprintf(`# Edit issue below. Lines starting with '#' are comments.
# Delete a line to leave that field unchanged/empty.

title: %s

type: %s

priority: %d

assignee: %s

parent: %s

depends_on: %s

tags: %s

description: |
%s

comment:
<enter comment>
`, title, issueType, priority, assignee, parent, strings.Join(dependsOn, ", "), strings.Join(tags, ", "), descPlaceholder)

	content, err := editInEditor(template)
	if err != nil {
		return "", "", "", "", "", 0, nil, nil, "", err
	}

	newTitle := title
	newType := issueType
	newPriority := priority
	newAssignee := assignee
	newParent := parent
	newDependsOn := dependsOn
	newTags := tags
	newDescription := description
	if newDescription == "<enter description>" {
		newDescription = ""
	}
	newComment := ""

	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}

		if strings.HasPrefix(line, "title:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "title:"))
			if val != "" {
				newTitle = val
			}
		} else if strings.HasPrefix(line, "type:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "type:"))
			if val != "" {
				newType = val
			}
		} else if strings.HasPrefix(line, "priority:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "priority:"))
			if val != "" {
				if p, err := strconv.Atoi(val); err == nil {
					newPriority = p
				}
			}
		} else if strings.HasPrefix(line, "assignee:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "assignee:"))
			newAssignee = val
		} else if strings.HasPrefix(line, "parent:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "parent:"))
			newParent = val
		} else if strings.HasPrefix(line, "depends_on:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "depends_on:"))
			if val != "" {
				var deps []string
				for _, d := range strings.Split(val, ",") {
					d = strings.TrimSpace(d)
					if d != "" {
						deps = append(deps, d)
					}
				}
				newDependsOn = deps
			} else {
				newDependsOn = nil
			}
		} else if strings.HasPrefix(line, "tags:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "tags:"))
			if val != "" {
				var tgs []string
				for _, t := range strings.Split(val, ",") {
					t = strings.TrimSpace(t)
					if t != "" {
						tgs = append(tgs, t)
					}
				}
				newTags = tgs
			} else {
				newTags = nil
			}
		} else if strings.HasPrefix(line, "description:") {
			descStart := strings.Index(content, "description: |")
			if descStart == -1 {
				descStart = strings.Index(content, "description:|")
			}
			if descStart != -1 {
				descContent := content[descStart+len("description: |"):]
				newDescription = strings.TrimRight(descContent, " \n")
				newDescription = strings.TrimLeft(newDescription, "\n")
			}
		} else if strings.HasPrefix(line, "comment:") {
			cmtStart := strings.Index(content, "comment:")
			if cmtStart != -1 {
				cmtContent := content[cmtStart+len("comment:"):]
				cmtContent = strings.TrimSpace(cmtContent)
				if strings.HasPrefix(cmtContent, "|") {
					cmtContent = strings.TrimSpace(cmtContent[1:])
				}
				if cmtContent != "" && cmtContent != "<enter comment>" {
					newComment = cmtContent
				}
			}
		}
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

Initialize dingles in the current directory. Creates the .dingles directory
and events.jsonl file for storing issues.

Options:
  --agents   Create or update AGENTS.md with dingles instructions for AI agents
  --mode     Storage mode: "jsonl" or "branch" (default: branch)

Example:
  dingles init
  dingles init --agents
  dingles init --mode jsonl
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
  --status string       Filter by status (open, in_progress, closed)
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

Show detailed information about an issue.

Options:
  --format string   Output format (table, json) (default "table")

Example:
  dingles show ding-abc123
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
  --status string         New status (open, in_progress, closed)
  --depends-on string     Comma-separated dependency IDs
  --comment string        Add a comment
  --comment-file string   Read the comment from file ('-' for stdin)
  --author string         Comment author (defaults to $USER)
  --commit                Auto-commit changes
  --force                 Force operation (override conflicts)
  --edit                  Open editor to edit full issue

Example:
  dingles update --priority 0 ding-abc123
  dingles update --status in_progress ding-abc123
  dingles update --status open ding-abc123
  dingles update --edit ding-abc123
  dingles update --from-file design.md ding-abc123

Note: --from-file replaces the description; use --comment-file for comments.
`)
	case "close":
		fmt.Print(`Usage: dingles close [options] <issue-id>

Close an issue.

Options:
  --reason string     Reason for closing
  --from-file string  Read the close reason from file ('-' for stdin)
  --commit            Auto-commit changes
  --force             Force operation (override conflicts)

Example:
  dingles close --reason "Fixed" ding-abc123
  dingles close --from-file findings.md ding-abc123
`)
	case "reopen":
		fmt.Print(`Usage: dingles update --status open <issue-id>

The 'reopen' command has been removed. Issue state now goes through
'dingles update --status <status>', so any lifecycle transition is one
command: closed -> open, in_progress -> open, open -> in_progress, etc.

Example:
  dingles update --status open ding-abc123
`)
	case "claim":
		fmt.Print(`Usage: dingles claim [options] <issue-id>

Claim an issue (marks it as in_progress and assigns it).

Options:
  --assignee string      Assignee (default: current user)
  --comment string       Add a comment with the claim
  --comment-file string  Read comment from file ('-' for stdin)
  --from-file string     Read the claim comment from file ('-' for stdin)
  --author string        Comment author (defaults to $USER)
  --commit               Auto-commit changes
  --sync                 Commit and push changes
  --force                Force operation (override conflicts)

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
  --commit   Auto-commit changes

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
  --commit   Auto-commit changes
  --force    Force operation (override conflicts)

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
	case "merge":
		fmt.Print(`Usage: dingles merge <source-branch> [options]

Merge issues from another branch into the current branch. Uses hash-based
deduplication to avoid duplicate events.

Arguments:
  source-branch   Branch to merge from

Options:
  --dry-run       Show what would be merged without making changes

Example:
  dingles merge feature-x
  dingles merge feature-x --dry-run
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

func run() error {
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
		return cmdClose()
	case "reopen":
		// Removed in favour of a general status transition (ding-dc18dec7).
		return fmt.Errorf("'reopen' was removed: use 'dingles update --status open <issue-id>' instead")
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
	case "merge":
		return cmdMerge()
	case "hooks":
		return cmdHooks()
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

	configPath := filepath.Join(dinglesPath, "config.json")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("dingles not initialized. Run 'dingles init' first to initialize in this directory")
	}

	mode := types.ModeBranch
	if flagMode != "" {
		if flagMode == "jsonl" {
			mode = types.ModeJSONL
		}
	} else {
		data, err := os.ReadFile(configPath)
		if err == nil {
			var cfg types.Config
			if err := json.Unmarshal(data, &cfg); err == nil {
				mode = cfg.Mode
			}
		}
	}

	var g store.GitOps
	var gitClient *git.Git
	if !flagNoGit {
		gitClient, err = git.New(repoRoot)
		if err != nil {
			return nil, fmt.Errorf("failed to create git client: %w", err)
		}
		g = &gitOpsAdapter{gitClient}
	}

	s, err := store.New(dinglesPath, mode, g)
	if err != nil {
		return nil, fmt.Errorf("failed to create store: %w", err)
	}

	cli := commands.New(s, gitClient)
	cli.SetQuiet(flagQuiet)
	debug("CLI initialized with quiet=%v, verbose=%v, debug=%v", flagQuiet, flagVerbose, flagDebug)
	return cli, nil
}

type gitOpsAdapter struct {
	git *git.Git
}

func (a *gitOpsAdapter) Pull(branch string) error {
	checkArgs := []string{"-C", a.git.RepoPath(), "remote"}
	cmd := exec.Command("git", checkArgs...)
	if out, err := cmd.Output(); err != nil || len(strings.TrimSpace(string(out))) == 0 {
		debug("No remote configured, skipping pull")
		return nil
	}

	refCheckArgs := []string{"-C", a.git.RepoPath(), "ls-remote", "--heads", "origin", branch}
	cmd = exec.Command("git", refCheckArgs...)
	if out, err := cmd.Output(); err != nil || len(strings.TrimSpace(string(out))) == 0 {
		debug("Branch %s does not exist on remote, skipping pull", branch)
		return nil
	}

	args := []string{"-C", a.git.RepoPath(), "pull", "origin", branch}
	cmd = exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (a *gitOpsAdapter) Push(branch string) error {
	checkArgs := []string{"-C", a.git.RepoPath(), "remote"}
	cmd := exec.Command("git", checkArgs...)
	if out, err := cmd.Output(); err != nil || len(strings.TrimSpace(string(out))) == 0 {
		debug("No remote configured, skipping push")
		return nil
	}

	branchExistsArgs := []string{"-C", a.git.RepoPath(), "rev-parse", "--verify", branch}
	cmd = exec.Command("git", branchExistsArgs...)
	if out, err := cmd.Output(); err != nil || len(strings.TrimSpace(string(out))) == 0 {
		debug("Branch %s does not exist locally, skipping push", branch)
		return nil
	}

	args := []string{"-C", a.git.RepoPath(), "push", "-u", "origin", branch}
	cmd = exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (a *gitOpsAdapter) HasLocalChanges(branch string) (bool, error) {
	return false, nil
}

func (a *gitOpsAdapter) Branch() (string, error) {
	return a.git.Branch()
}

func (a *gitOpsAdapter) Fetch(branch string) error {
	checkArgs := []string{"-C", a.git.RepoPath(), "remote"}
	cmd := exec.Command("git", checkArgs...)
	if out, err := cmd.Output(); err != nil || len(strings.TrimSpace(string(out))) == 0 {
		debug("No remote configured, skipping fetch")
		return nil
	}

	refCheckArgs := []string{"-C", a.git.RepoPath(), "ls-remote", "--heads", "origin", branch}
	cmd = exec.Command("git", refCheckArgs...)
	if out, err := cmd.Output(); err != nil || len(strings.TrimSpace(string(out))) == 0 {
		debug("Branch %s does not exist on remote, skipping fetch", branch)
		return nil
	}

	args := []string{"-C", a.git.RepoPath(), "fetch", "origin", branch}
	cmd = exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (a *gitOpsAdapter) MergeFrom(branch string) error {
	args := []string{"-C", a.git.RepoPath(), "merge", branch}
	cmd := exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (a *gitOpsAdapter) RepoPath() string {
	return a.git.RepoPath()
}

// flagNeedsValue reports whether flag f must be followed by a value when not
// given as --flag=value. Boolean flags never consume the next argument; all
// other kinds do (mirroring the flag package's own parsing rule).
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
	flagInit.StringVar(&flagMode, "mode", "branch", "Storage mode: jsonl or branch")
	flagInit.Usage = func() {
		fmt.Println("Usage: dingles init [options]")
		fmt.Println("\nOptions:")
		fmt.Println("  --agents   Create or update AGENTS.md with dingles instructions")
		fmt.Println("  --mode     Storage mode: jsonl or branch (default: branch)")
	}
	parseCommandArgs(flagInit, os.Args[2:])

	if err := requirePositionals(flagInit, 0, "no arguments"); err != nil {
		return err
	}

	wd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get working directory: %w", err)
	}

	dinglesPath := filepath.Join(wd, dinglesDir)
	configFile := filepath.Join(dinglesPath, "config.json")

	if flagAgents && fileExists(configFile) {
		return updateAgentsFile(wd, dinglesPath)
	}

	verbose("Creating .dingles directory at %s", dinglesPath)

	if err := os.MkdirAll(dinglesPath, 0755); err != nil {
		return fmt.Errorf("failed to create .dingles directory: %w", err)
	}

	debug("Creating config file at %s", configFile)

	mode := types.ModeBranch
	if flagMode == "jsonl" {
		mode = types.ModeJSONL
	}

	issuesDir := filepath.Join(dinglesPath, "issues")
	verbose("Creating issues directory at %s", issuesDir)
	if err := os.MkdirAll(issuesDir, 0755); err != nil {
		return fmt.Errorf("failed to create issues directory: %w", err)
	}

	if mode == types.ModeBranch {
		if err := setupIssuesBranch(wd, "issues"); err != nil {
			warn("Failed to setup issues branch (dingles will still work, changes stay local): %v", err)
		}
	}

	config := types.Config{
		Mode:         mode,
		IssuesBranch: "issues",
		AutoSync:     false,
	}

	configData, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if err := os.WriteFile(configFile, configData, 0644); err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}
	verbose("Config file written: %s", configFile)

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

	hooksDir := filepath.Join(dinglesPath, "hooks")
	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		return fmt.Errorf("failed to create hooks directory: %w", err)
	}

	hookScripts := []string{"pre-commit", "pre-push", "post-merge"}
	for _, hook := range hookScripts {
		dst := filepath.Join(hooksDir, hook)
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			data, err := getDefaultHook(hook)
			if err != nil {
				continue
			}
			if err := os.WriteFile(dst, []byte(data), 0755); err != nil {
				continue
			}
			verbose("Created hook: %s", hook)
		}
	}

	info("Initialized dingles in %s", dinglesPath)
	info("Mode: %s, Auto-sync: false", mode)

	if flagAgents {
		if err := updateAgentsFile(wd, dinglesPath); err != nil {
			return fmt.Errorf("failed to update AGENTS.md: %w", err)
		}
	}

	return nil
}

func setupIssuesBranch(repoPath, branchName string) error {
	gitClient, err := git.New(repoPath)
	if err != nil {
		return fmt.Errorf("not a git repository: %w", err)
	}

	if gitClient.BranchExists(branchName) {
		verbose("Issues branch '%s' already exists (internal storage only, no need to check it out)", branchName)
		return nil
	}

	currentBranch, err := gitClient.Branch()
	if err != nil {
		return fmt.Errorf("failed to get current branch: %w", err)
	}

	verbose("Creating issues branch '%s' (internal storage only)", branchName)
	if err := gitClient.CreateBranch(branchName); err != nil {
		return fmt.Errorf("failed to create branch: %w", err)
	}

	if err := gitClient.Checkout(currentBranch); err != nil {
		return fmt.Errorf("failed to checkout back to '%s': %w", currentBranch, err)
	}

	info("Created issues branch '%s' (internal storage; keep working on your current branch)", branchName)
	return nil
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
		"and every other transition — including reopening — is\n" +
		"`dingles update --status <open|in_progress|closed>`. Set priority with\n" +
		"`dingles update --priority`, reassign with `dingles claim --assignee`.\n\n" +
		"<!-- END DINGLES INTEGRATION -->\n"
}

func getDingablesReadme() string {
	return "# Issue Tracking with dingles\n\n" +
		"**IMPORTANT**: This project uses **dingles** for ALL issue tracking. Do NOT use markdown TODOs, task lists, or other tracking methods.\n\n" +
		"## Quick Start\n\n" +
		"- `dingles ready` - Check for ready work\n" +
		"- `dingles create --commit --description \"Details\" --priority 0 \"Title\"` - Create issue and commit to Git\n" +
		"- `dingles claim <id>` - Claim an issue\n" +
		"- `dingles update --comment \"progress update\" <id>` - Add a progress comment\n" +
		"- `dingles close --reason \"Done\" <id>` - Close issue when done\n" +
		"- `dingles update --status open <id>` - Change status (also in_progress, closed)\n\n" +
		"## Issue Types\n\n" +
		"- `task` - General work item (default)\n" +
		"- `bug` - Bug report\n" +
		"- `epic` - Large feature with subtasks\n\n" +
		"## Priorities\n\n" +
		"- `0` (P0) - Critical\n" +
		"- `1` (P1) - High\n" +
		"- `2` (P2) - Medium (default)\n" +
		"- `3` (P3) - Low\n" +
		"- `4` (P4) - Backlog\n\n" +
		"## Workflow\n\n" +
		"1. `dingles ready` - Find unblocked issues\n" +
		"2. `dingles claim <id>` - Claim your task\n" +
		"3. Work on it, adding progress comments: `dingles update --comment \"Found root cause\" <id>`\n" +
		"4. `dingles close --commit --reason \"Done\" <id>` - Complete\n\n" +
		"## Useful Commands\n\n" +
		"- `dingles list` - List all issues\n" +
		"- `dingles show <id>` - Show details (includes comments)\n" +
		"- `dingles update --comment \"text\" <id>` - Add a comment\n" +
		"- `dingles update --comment-file path <id>` - Add comment from file ('-' reads stdin)\n" +
		"- `dingles create --from-file path \"Title\"` / `dingles update --from-file path <id>` - Long description from a file\n" +
		"- `dingles close --from-file path <id>` / `dingles claim --from-file path <id>` - Close reason or claim comment from a file\n" +
		"- `dingles update --author ai --comment \"text\" <id>` - Add comment as AI agent\n" +
		"- `dingles stats` - Statistics\n" +
		"- `dingles update --status open <id>` - Set any status (open, in_progress, closed)\n" +
		"- `dingles tree` - Dependency tree\n" +
		"- `dingles dep add <child> <parent>` - Add dependency\n\n" +
		"## Rules\n\n" +
		"- Use dingles for ALL task tracking\n" +
		"- Create issues when discovering new work.\n" +
		"- Change issue state with `claim` (in_progress), `close` (closed), or `dingles update --status <status>` for any other transition. Set priority with `dingles update --priority`.\n" +
		"- Use `dingles ready` before asking \"what should I work on?\"\n" +
		"- Use `--depends-on` to link discovered work and prevent duplicating effort.\n" +
		"- Add progress comments as work proceeds with `dingles update --comment`.\n" +
		"- Closed issues still accept comments: use `dingles update --comment \"lesson\" <id>` to record post-close context without reopening.\n" +
		"- Reopen a closed issue when work must resume: `dingles update --status open <id>`.\n" +
		"- Always close issues when finished.\n" +
		"- Do NOT create markdown TODO lists\n" +
		"- **Never read or handle dingles jsonl files directly. Only use the dingles cli tool.**\n" +
		"- **Never check out or switch to any dingles-related branch (e.g. an \"issues\" branch).**\n" +
		"  Issues are managed only through the `dingles` CLI from your normal working branch.\n"
}

func getDefaultHook(name string) (string, error) {
	hooks := map[string]string{
		"pre-commit": `#!/bin/bash
# pre-commit hook for dingles
# Auto-commits changes when auto_sync is enabled

set -e

CONFIG_FILE=".dingles/config.json"
ISSUES_DIR=".dingles/issues"
EVENTS_FILE=".dingles/events.jsonl"

cd "$(git rev-parse --show-toplevel)"

if [ ! -f "$CONFIG_FILE" ]; then
    exit 0
fi

AUTO_SYNC=$(grep -o '"auto_sync"[[:space:]]*:[[:space:]]*\(true\|false\)' "$CONFIG_FILE" | grep -o 'true\|false')

if [ "$AUTO_SYNC" != "true" ]; then
    exit 0
fi

MODE=$(grep -o '"mode"[[:space:]]*:[[:space:]]*"[^"]*"' "$CONFIG_FILE" | sed 's/.*"\([^"]*\)"$/\1/')
if [ -z "$MODE" ]; then
    MODE="branch"
fi

DINGLES_BIN="${DINGLES_BIN:-dingles}"

if ! command -v "$DINGLES_BIN" &> /dev/null; then
    exit 0
fi

if [ "$MODE" = "branch" ]; then
    if [ -d "$ISSUES_DIR" ] && [ -n "$(find "$ISSUES_DIR" -type f -name '*.json' 2>/dev/null)" ]; then
        git add "$ISSUES_DIR/" 2>/dev/null || true
        git commit -m "dingles: auto-commit issues" 2>/dev/null || true
    fi
else
    if [ -f "$EVENTS_FILE" ] && [ -s "$EVENTS_FILE" ]; then
        git add "$EVENTS_FILE" 2>/dev/null || true
        git commit -m "dingles: auto-commit events" 2>/dev/null || true
    fi
fi

exit 0
`,
		"pre-push": `#!/bin/bash
# pre-push hook for dingles
# Checks for uncommitted dingles changes before push

set -e

CONFIG_FILE=".dingles/config.json"
ISSUES_DIR=".dingles/issues"
EVENTS_FILE=".dingles/events.jsonl"

cd "$(git rev-parse --show-toplevel)"

if [ ! -f "$CONFIG_FILE" ]; then
    exit 0
fi

MODE=$(grep -o '"mode"[[:space:]]*:[[:space:]]*"[^"]*"' "$CONFIG_FILE" | sed 's/.*"\([^"]*\)"$/\1/')
if [ -z "$MODE" ]; then
    MODE="branch"
fi

UNCOMMITTED=""

if [ "$MODE" = "branch" ]; then
    if [ -d "$ISSUES_DIR" ]; then
        UNCOMMITTED=$(git status --porcelain "$ISSUES_DIR/" 2>/dev/null | grep -v "^??" || true)
    fi
else
    if [ -f "$EVENTS_FILE" ]; then
        UNCOMMITTED=$(git status --porcelain "$EVENTS_FILE" 2>/dev/null | grep -v "^??" || true)
    fi
fi

if [ -n "$UNCOMMITTED" ]; then
    echo "error: dingles changes are uncommitted. Commit them before pushing."
    echo "Run: git add $ISSUES_DIR && git commit -m 'Update issues'"
    exit 1
fi

exit 0
`,
		"post-merge": `#!/bin/bash
# post-merge hook for dingles
# Pulls latest issues when auto_sync is enabled
# NOTE: this only syncs .dingles/issues/ from the internal storage branch.
# It never switches the working branch, so agents should keep working on their
# current branch and never check out the issues branch manually.

set -e

CONFIG_FILE=".dingles/config.json"
ISSUES_BRANCH="issues"

cd "$(git rev-parse --show-toplevel)"

if [ ! -f "$CONFIG_FILE" ]; then
    exit 0
fi

AUTO_SYNC=$(grep -o '"auto_sync"[[:space:]]*:[[:space:]]*\(true\|false\)' "$CONFIG_FILE" | grep -o 'true\|false')

if [ "$AUTO_SYNC" != "true" ]; then
    exit 0
fi

MODE=$(grep -o '"mode"[[:space:]]*:[[:space:]]*"[^"]*"' "$CONFIG_FILE" | sed 's/.*"\([^"]*\)"$/\1/')
if [ -z "$MODE" ]; then
    MODE="branch"
fi

if [ "$MODE" = "branch" ]; then
    if git rev-parse --verify "$ISSUES_BRANCH" >/dev/null 2>&1; then
        git fetch origin "$ISSUES_BRANCH" 2>/dev/null || true
        git checkout "$ISSUES_BRANCH" -- .dingles/issues/ 2>/dev/null || true
        git checkout - 2>/dev/null || true
    fi
fi

exit 0
`,
	}
	h, ok := hooks[name]
	if !ok {
		return "", fmt.Errorf("unknown hook: %s", name)
	}
	return h, nil
}

func updateAgentsFile(repoPath, dinglesPath string) error {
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
	if err := os.WriteFile(readmeFile, []byte(getDingablesReadme()), 0644); err != nil {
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

	if flagEdit {
		newTitle, newType, newAssignee, newParent, newDescription, newPriority, newDependsOn, newTags, _, err := parseIssueFromEditor(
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

	info("Created issue %s", issue.ID)
	verbose("Issue ID: %s, Type: %s, Priority: P%d", issue.ID, issue.Type, issue.Priority)

	if flagSync {
		wd, _ := os.Getwd()
		branch := getIssuesBranch(wd)
		if err := syncChanges(wd, branch); err != nil {
			warn("Sync failed: %v", err)
		} else {
			info("Changes synced")
		}
	} else {
		wd, _ := os.Getwd()
		if hasUncommittedChanges(wd) {
			showSyncWarning(wd)
		}
	}

	return nil
}

func cmdList() error {
	flagList := flag.NewFlagSet("list", flag.ExitOnError)
	status := flagList.String("status", "", "Filter by status (open, in_progress, closed)")
	issueType := flagList.String("type", "", "Filter by type (task, bug, epic)")
	all := flagList.Bool("all", false, "Include closed items")
	flagFormat = "table"
	flagList.StringVar(&flagFormat, "format", "table", "Output format (table, json)")

	flagList.Usage = func() {
		fmt.Println("Usage: dingles list [options]")
		fmt.Println("\nOptions:")
		fmt.Println("  --status string   Filter by status (open, in_progress, closed)")
		fmt.Println("  --type string     Filter by type (task, bug, epic)")
		fmt.Println("  --all             Include closed items")
		fmt.Println("  --format string   Output format (table, json)")
	}
	parseCommandArgs(flagList, os.Args[2:])

	if err := requirePositionals(flagList, 0, "no arguments"); err != nil {
		return err
	}

	if *status != "" && !types.Status(*status).IsValid() {
		return fmt.Errorf("invalid --status value %q (valid values: open, in_progress, closed)", *status)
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
	flagUpdate.StringVar(&flagStatus, "status", "", "New status (open, in_progress, closed)")
	flagUpdate.StringVar(&flagDependsOn, "depends-on", "", "Comma-separated dependency IDs")
	flagUpdate.StringVar(&flagComment, "comment", "", "Add a comment to the issue")
	flagUpdate.StringVar(&flagCommentFile, "comment-file", "", "Read comment from file ('-' for stdin)")
	flagUpdate.StringVar(&flagAuthor, "author", "", "Comment author (defaults to $USER)")
	flagUpdate.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")
	flagUpdate.BoolVar(&flagForce, "force", false, "Force operation (override conflicts)")
	flagUpdate.BoolVar(&flagEdit, "edit", false, "Open editor to edit full issue")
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
		fmt.Println("  --status string         New status (open, in_progress, closed)")
		fmt.Println("  --depends-on string     Comma-separated dependency IDs")
		fmt.Println("  --comment string        Add a comment (also allowed on closed issues)")
		fmt.Println("  --comment-file string   Read comment from file ('-' for stdin)")
		fmt.Println("  --author string         Comment author (defaults to $USER)")
		fmt.Println("  --commit                Auto-commit changes")
		fmt.Println("  --sync                  Commit and push changes")
		fmt.Println("  --force                 Force operation (override conflicts)")
		fmt.Println("  --edit                  Open editor to edit full issue")
	}
	// The globals start at zero values; the FlagSet registrations below seed
	// the sentinel defaults (-1 priority, "" type) so only explicitly
	// passed flags register as changes. parseCommandArgs extracts the
	// positional issue ID first so flag order never matters.
	flagPriority = -1
	flagType = ""
	flagStatus = ""
	parseCommandArgs(flagUpdate, os.Args[2:])

	if err := requirePositionals(flagUpdate, 1, "exactly one issue ID"); err != nil {
		return err
	}

	if flagStatus != "" && !types.Status(flagStatus).IsValid() {
		return fmt.Errorf("invalid --status value %q (valid values: open, in_progress, closed)", flagStatus)
	}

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

	commentBody, err := textFromFlags(flagComment, flagCommentFile, "--comment", "--comment-file")
	if err != nil {
		return err
	}
	commentBody = strings.TrimSpace(commentBody)

	author := flagAuthor
	if author == "" {
		author = os.Getenv("USER")
		if author == "" {
			author = "unknown"
		}
	}

	if flagEdit {
		existing, err := cli.GetIssue(id)
		if err != nil {
			return err
		}

		newTitle, newType, newAssignee, newParent, newDescription, newPriority, newDependsOn, _, editComment, err := parseIssueFromEditor(
			existing.Title, existing.Description, string(existing.Type), existing.Assignee, existing.Parent, int(existing.Priority), existing.DependsOn, existing.Tags,
		)
		if err != nil {
			return err
		}

		flagType = newType
		flagAssignee = newAssignee
		flagParent = newParent
		flagDescription = newDescription
		flagPriority = newPriority
		if flagPriority >= 0 {
			priorityPtr = &flagPriority
		}
		if flagDependsOn == "" && newDependsOn != nil {
			dependsOn = newDependsOn
		}
		if editComment != "" {
			commentBody = editComment
		}
		if _, err := cli.Update(id, newTitle, flagDescription, flagAssignee, flagParent, flagType, priorityPtr, dependsOn, flagStatus, commentBody, author, flagAutoCommit, flagForce); err != nil {
			return err
		}
		info("Updated issue %s", id)
		if flagSync {
			wd, _ := os.Getwd()
			branch := getIssuesBranch(wd)
			if err := syncChanges(wd, branch); err != nil {
				warn("Sync failed: %v", err)
			} else {
				info("Changes synced")
			}
		}
		return nil
	}

	debug("Updating issue: %s", id)
	verbose("Updating issue: %s", id)

	issue, err := cli.Update(id, flagTitle, flagDescription, flagAssignee, flagParent, flagType, priorityPtr, dependsOn, flagStatus, commentBody, author, flagAutoCommit, flagForce)
	if err != nil {
		return err
	}

	info("Updated issue %s", issue.ID)

	if flagSync {
		wd, _ := os.Getwd()
		branch := getIssuesBranch(wd)
		if err := syncChanges(wd, branch); err != nil {
			warn("Sync failed: %v", err)
		} else {
			info("Changes synced")
		}
	} else {
		wd, _ := os.Getwd()
		if hasUncommittedChanges(wd) {
			showSyncWarning(wd)
		}
	}

	return nil
}

func cmdClose() error {
	flagClose := flag.NewFlagSet("close", flag.ExitOnError)
	reason := flagClose.String("reason", "", "Reason for closing")
	flagClose.StringVar(&flagFromFile, "from-file", "", "Read the close reason from file ('-' for stdin)")
	flagClose.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")
	flagClose.BoolVar(&flagForce, "force", false, "Force operation (override conflicts)")
	flagClose.BoolVar(&flagSync, "sync", false, "Commit and push changes")

	flagClose.Usage = func() {
		fmt.Println("Usage: dingles close [options] <issue-id>")
		fmt.Println("\nOptions:")
		fmt.Println("  --reason string     Reason for closing")
		fmt.Println("  --from-file string  Read the close reason from file ('-' for stdin)")
		fmt.Println("  --commit            Auto-commit changes")
		fmt.Println("  --sync              Commit and push changes")
		fmt.Println("  --force             Force operation (override conflicts)")
	}
	parseCommandArgs(flagClose, os.Args[2:])

	if err := requirePositionals(flagClose, 1, "exactly one issue ID"); err != nil {
		return err
	}

	closeReason, err := textFromFlags(*reason, flagFromFile, "--reason", "--from-file")
	if err != nil {
		return err
	}

	issueID := flagClose.Arg(0)
	cli, err := getCLI()
	if err != nil {
		return err
	}

	debug("Closing issue: %s, reason: %q", issueID, closeReason)
	verbose("Closing issue: %s", issueID)

	issue, err := cli.Close(issueID, closeReason, flagAutoCommit, flagForce)
	if err != nil {
		return err
	}

	info("Closed issue %s", issue.ID)

	if flagSync {
		wd, _ := os.Getwd()
		branch := getIssuesBranch(wd)
		if err := syncChanges(wd, branch); err != nil {
			warn("Sync failed: %v", err)
		} else {
			info("Changes synced")
		}
	} else {
		wd, _ := os.Getwd()
		if hasUncommittedChanges(wd) {
			showSyncWarning(wd)
		}
	}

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
	flagClaim.BoolVar(&flagForce, "force", false, "Force operation (override conflicts)")
	flagClaim.BoolVar(&flagSync, "sync", false, "Commit and push changes")

	flagClaim.Usage = func() {
		fmt.Println("Usage: dingles claim [options] <issue-id>")
		fmt.Println("\nOptions:")
		fmt.Println("  --assignee string      Assignee (default: current user)")
		fmt.Println("  --comment string       Add a comment with the claim")
		fmt.Println("  --comment-file string  Read comment from file ('-' for stdin)")
		fmt.Println("  --from-file string     Read the claim comment from file ('-' for stdin)")
		fmt.Println("  --author string        Comment author (defaults to $USER)")
		fmt.Println("  --commit               Auto-commit changes")
		fmt.Println("  --sync                 Commit and push changes")
		fmt.Println("  --force                Force operation (override conflicts)")
	}
	parseCommandArgs(flagClaim, os.Args[2:])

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
		author = os.Getenv("USER")
		if author == "" {
			author = "unknown"
		}
	}

	issue, err := cli.Claim(issueID, assignee, commentBody, author, flagAutoCommit, flagForce)
	if err != nil {
		return err
	}

	info("Claimed issue %s (assigned to %s)", issue.ID, issue.Assignee)

	if flagSync {
		wd, _ := os.Getwd()
		branch := getIssuesBranch(wd)
		if err := syncChanges(wd, branch); err != nil {
			warn("Sync failed: %v", err)
		} else {
			info("Changes synced")
		}
	} else {
		wd, _ := os.Getwd()
		if hasUncommittedChanges(wd) {
			showSyncWarning(wd)
		}
	}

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
		fmt.Println("  --format string   Output format (table, json)")
		fmt.Println("  --quiet           Don't print anything if no issues")
	}
	parseCommandArgs(flagReady, os.Args[2:])

	if err := requirePositionals(flagReady, 0, "no arguments"); err != nil {
		return err
	}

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
	flagDepAdd.BoolVar(&flagSync, "sync", false, "Commit and push changes")

	parseCommandArgs(flagDepAdd, os.Args[3:])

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

	if err := cli.DepAdd(childID, parentID, flagAutoCommit, flagForce); err != nil {
		return err
	}

	info("Added dependency: %s depends on %s", childID, parentID)

	if flagSync {
		wd, _ := os.Getwd()
		branch := getIssuesBranch(wd)
		if err := syncChanges(wd, branch); err != nil {
			warn("Sync failed: %v", err)
		} else {
			info("Changes synced")
		}
	} else {
		wd, _ := os.Getwd()
		if hasUncommittedChanges(wd) {
			showSyncWarning(wd)
		}
	}

	return nil
}

func cmdDepRemove() error {
	flagDepRemove := flag.NewFlagSet("dep remove", flag.ExitOnError)
	flagDepRemove.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")
	flagDepRemove.BoolVar(&flagSync, "sync", false, "Commit and push changes")

	parseCommandArgs(flagDepRemove, os.Args[3:])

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

	if err := cli.DepRemove(childID, parentID, flagAutoCommit, flagForce); err != nil {
		return err
	}

	info("Removed dependency: %s depends on %s", childID, parentID)

	if flagSync {
		wd, _ := os.Getwd()
		branch := getIssuesBranch(wd)
		if err := syncChanges(wd, branch); err != nil {
			warn("Sync failed: %v", err)
		} else {
			info("Changes synced")
		}
	} else {
		wd, _ := os.Getwd()
		if hasUncommittedChanges(wd) {
			showSyncWarning(wd)
		}
	}

	return nil
}

func cmdTree() error {
	flagTree := flag.NewFlagSet("tree", flag.ExitOnError)
	allFlag := flagTree.Bool("all", false, "Include closed items in tree")

	flagTree.Usage = func() {
		fmt.Println("Usage: dingles tree [options] [issue-id]")
		fmt.Println("\nOptions:")
		fmt.Println("  --all   Include closed items in tree")
	}
	parseCommandArgs(flagTree, os.Args[2:])

	if flagTree.NArg() > 1 {
		return requirePositionals(flagTree, 1, "at most one issue ID")
	}

	id := ""
	if flagTree.NArg() > 0 {
		id = flagTree.Arg(0)
	}

	all := *allFlag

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

	return cli.DepTree(id, all)
}

func cmdDelete() error {
	flagDelete := flag.NewFlagSet("delete", flag.ExitOnError)
	flagDelete.BoolVar(&flagAutoCommit, "commit", false, "Auto-commit changes")
	flagDelete.BoolVar(&flagForce, "force", false, "Force operation (override conflicts)")

	flagDelete.Usage = func() {
		fmt.Println("Usage: dingles delete [options] <issue-id>")
		fmt.Println("\nOptions:")
		fmt.Println("  --commit   Auto-commit changes")
		fmt.Println("  --force    Force operation (override conflicts)")
	}
	parseCommandArgs(flagDelete, os.Args[2:])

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

	if err := cli.Delete(issueID, flagAutoCommit, flagForce); err != nil {
		return err
	}

	info("Deleted issue %s", issueID)
	return nil
}

func cmdCompact() error {
	flagCompact := flag.NewFlagSet("compact", flag.ExitOnError)
	flagCompact.BoolVar(&flagQuiet, "quiet", false, "Don't print info message")

	flagCompact.Usage = func() {
		fmt.Println("Usage: dingles compact [options]")
	}
	parseCommandArgs(flagCompact, os.Args[2:])

	if err := requirePositionals(flagCompact, 0, "no arguments"); err != nil {
		return err
	}

	cli, err := getCLI()
	if err != nil {
		return err
	}

	debug("Compacting closed issues from events file")
	verbose("Compacting closed issues")

	if err := cli.Compact(); err != nil {
		return err
	}

	if !flagQuiet {
		info("Compacted closed issues")
	}
	return nil
}

func cmdMerge() error {
	flagMerge := flag.NewFlagSet("merge", flag.ExitOnError)
	flagMerge.BoolVar(&flagDryRun, "dry-run", false, "Show what would be merged without making changes")

	flagMerge.Usage = func() {
		fmt.Println("Usage: dingles merge <source-branch> [options]")
		fmt.Println("\nArguments:")
		fmt.Println("  source-branch   Branch to merge from")
		fmt.Println("\nOptions:")
		fmt.Println("  --dry-run       Show what would be merged without making changes")
	}
	parseCommandArgs(flagMerge, os.Args[2:])

	if err := requirePositionals(flagMerge, 1, "exactly one source branch"); err != nil {
		return err
	}

	sourceBranch := flagMerge.Arg(0)
	debug("Merging from branch: %s", sourceBranch)
	verbose("Merging issues from branch: %s", sourceBranch)

	cli, err := getCLI()
	if err != nil {
		return err
	}

	merged, skipped, err := cli.Merge(sourceBranch, flagDryRun)
	if err != nil {
		return err
	}

	if flagDryRun {
		info("Dry run complete: would merge %d issues, skip %d existing", merged, skipped)
	} else {
		info("Merged %d issues from %s (skipped %d existing)", merged, sourceBranch, skipped)
	}
	return nil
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

			if _, err := os.Stat(src); err == nil {
				data, err := os.ReadFile(src)
				if err != nil {
					return fmt.Errorf("failed to read %s: %w", src, err)
				}
				if err := os.WriteFile(dst, data, 0755); err != nil {
					return fmt.Errorf("failed to write %s: %w", dst, err)
				}
				verbose("Installed %s", f)
			}
		}

		err := exec.Command("git", "-C", repoRoot, "config", "core.hooksPath", ".dingles-hooks").Run()
		if err != nil {
			return fmt.Errorf("failed to configure git hooksPath: %w", err)
		}

		info("Installed shared hooks to .dingles-hooks/")
		info("Configure git hooksPath: git config core.hooksPath .dingles-hooks")
		info("Commit the hooks: git add .dingles-hooks/ && git commit -m 'Add dingles git hooks'")
	} else {
		hooksDir := filepath.Join(repoRoot, ".git", "hooks")
		verbose("Installing hooks to %s", hooksDir)

		files := []string{"pre-commit", "pre-push", "post-merge"}
		for _, f := range files {
			src := filepath.Join(hooksSrcDir, f)
			dst := filepath.Join(hooksDir, f)

			if _, err := os.Stat(src); err == nil {
				data, err := os.ReadFile(src)
				if err != nil {
					return fmt.Errorf("failed to read %s: %w", src, err)
				}

				if _, err := os.Stat(dst); err == nil {
					backup := dst + ".backup-" + strings.ReplaceAll(time.Now().Format("20060102150405"), ":", "")
					if err := os.Rename(dst, backup); err != nil {
						return fmt.Errorf("failed to backup existing hook: %w", err)
					}
					verbose("Backed up existing %s to %s", f, backup)
				}

				if err := os.WriteFile(dst, data, 0755); err != nil {
					return fmt.Errorf("failed to write %s: %w", dst, err)
				}
				verbose("Installed %s", f)
			}
		}

		info("Installed hooks to .git/hooks/")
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

Commands:
  init              Initialize dingles (use --agents for AI setup)
  create            Create a new issue
  list              List all issues
  show              Show issue details
  update            Update an issue
  edit              Edit an issue in $EDITOR (alias of 'update --edit')
  close             Close an issue
  claim             Claim an issue (mark as in_progress)
  ready             List issues with no open dependencies
  stats             Show issue statistics
  dep               Add or remove dependencies
  tree              Show dependency tree
  delete            Delete an issue
  compact           Compact closed issues from events file
  merge             Merge issues from another branch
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
