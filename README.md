# Dingles

A simple, git-backed issue tracker for AI coding agents.

Dingles stores issues as JSON files in your git repository, making it easy for AI agents to create, track, and manage tasks without losing context between sessions.

## Features

- **Git-native**: Issues stored in `.dingles/issues/`, synced via git
- **Two modes**: Branch mode (separate issues branch) or JSONL mode (same branch as code)
- **Simple**: Pure Go, no external dependencies (no database server required)
- **Dependency tracking**: Issues can depend on other issues
- **AI-friendly**: Machine-readable JSON output, easy to script
- **Flexible**: Multiple output formats, verbose modes for debugging

## Installation

```bash
# Build from source
git clone https://codeberg.org/mutablecc/dingles.git
cd dingles
make build

# Or install to ~/.local/bin
make install
```

## Quick Start

```bash
# Initialize in your project
dingles init --agents

# Create an issue
dingles create "Build user authentication"

# List all issues
dingles list

# Find ready-to-work issues (no blockers)
dingles ready

# Close an issue
dingles close ding-abc123 --reason "Implemented"

# Change status (reopen a closed issue, or any other transition)
dingles update --status open ding-abc123
```

## Commands

| Command | Description |
|---------|-------------|
| `dingles init [--agents]` | Initialize dingles (use --agents for AI setup) |
| `dingles create <title>` | Create a new issue |
| `dingles list` | List all issues |
| `dingles show <id>` | Show issue details |
| `dingles update <id>` | Update an issue (fields, comments, `--status`) |
| `dingles edit <id>` | Edit an issue in $EDITOR (alias of `update --edit`) |
| `dingles close <id>` | Close an issue |
| `dingles claim <id>` | Claim an issue (mark in_progress) |
| `dingles ready` | List issues with no blockers |
| `dingles stats` | Show statistics |
| `dingles dep add/remove` | Manage dependencies |
| `dingles tree [id]` | Show dependency tree |
| `dingles delete <id>` | Delete an issue |
| `dingles compact` | Remove closed issues from history |
| `dingles merge <branch>` | Merge issues from another branch |
| `dingles hooks [--shared]` | Install git hooks for dingles |

## Common Options

### Global Options

- `--help` - Show help
- `--verbose` - Show verbose messages
- `--debug` - Show debug messages
- `--no-git` - Disable git integration

### Init Options

```bash
dingles init [options]

Options:
  --agents   Create or update AGENTS.md with dingles instructions for AI agents
```

### Create Options

```bash
dingles create [options] <title>

Options:
  --description string   Issue description
  --from-file string     Read the description from file ('-' for stdin)
  --type string         Issue type: task, bug, epic (default: task)
  --priority int        Priority 0-4, lower is higher (default: 1)
  --assignee string     Assignee name
  --parent string       Parent issue ID
  --depends-on string   Comma-separated dependency IDs
  --tags string         Comma-separated tags
  --commit             Auto-commit changes
```

### List Options

```bash
dingles list [options]

Options:
  --status string       Filter: open, in_progress, closed
  --type string         Filter: task, bug, epic
  --format string       Output: table, json (default: table)
```

### Update Options

```bash
dingles update [options] <issue-id>

Options:
  --title string        New title
  --description string  New description
  --from-file string    Read the new description from file ('-' for stdin)
  --assignee string     New assignee
  --priority int        New priority (0-4)
  --type string         New issue type (task, bug, epic)
  --parent string       New parent issue ID
  --depends-on string   Comma-separated dependency IDs
  --comment string      Add a progress comment
  --comment-file string Read comment from a file ('-' for stdin)
  --author string       Comment author (defaults to $USER)
  --commit              Auto-commit changes
  --force               Force operation (override conflicts)
  --edit                Open editor to edit full issue
```

### Close Options

```bash
dingles close [options] <issue-id>

Options:
  --reason string       Reason for closing
  --from-file string    Read the close reason from file ('-' for stdin)
  --commit              Auto-commit changes
  --sync                Commit and push changes
  --force               Force operation (override conflicts)
```

### Long Text from a File

Every long text field can be read from a file instead of a command-line
argument, and `-` reads stdin. This avoids shell quoting problems and
argument-length limits — the usual failure mode for agents piping in
multi-paragraph descriptions:

```bash
# Description from a file / stdin
dingles create --from-file description.md "Refactor parser"
cat description.md | dingles create --from-file - "Refactor parser"

# Update the description (comments use --comment-file)
dingles update --from-file description.md ding-abc123
dingles update --comment-file findings.md ding-abc123

# Close reason / claim comment from a file
dingles close --from-file findings.md ding-abc123
dingles claim --from-file plan.md ding-abc123
```

Passing both the inline value and its file flag is an error, so content is
never silently dropped; a missing file aborts the command before anything is
written. Trailing newlines are trimmed so editor-written files do not append a
blank line.

### Status Transitions

Any status change is a single `update` invocation:

```bash
dingles update --status <open|in_progress|closed> [options] <issue-id>
```

`claim` and `close` remain the shorthands for "start work" and "finish work"
(they also set the assignee / close reason). Entering `closed` stamps
`closed_at`, leaving `closed` clears `closed_at` and `closed_reason`. An
explicit `--status` is allowed on a closed issue without `--force`; editing
other fields of a closed issue still requires `--force`.

## Examples

### Create Issues with Dependencies

```bash
# Create a parent epic
dingles create --priority 0 --type epic "Build new API"

# Create child tasks
dingles create "Design API endpoints"
dingles create "Implement API endpoints"

# Add dependencies (child depends on parent)
EPIC=$(dingles list --format json | jq -r '.[0].id')
TASK=$(dingles list --format json | jq -r '.[1].id')
dingles dep add $TASK $EPIC
```

### AI Agent Workflow

```bash
# Start new session - find ready work
dingles ready

# Claim an issue
dingles claim ding-abc123

# Do the work...

# Update with progress comments
dingles update --comment "Found root cause in auth.go:42" ding-abc123
dingles update --comment "Fixed by adding input validation" ding-abc123

# Close when done
dingles close ding-abc123 --reason "Implemented feature X"
```

### Filter and Format

```bash
# List only open bugs
dingles list --type bug --status open

# Get JSON for scripting
dingles list --format json

# Show verbose output
dingles --verbose list
```

## File Structure

```
.
├── .dingles/
│   ├── config.json      # Configuration (mode, issues_branch, auto_sync)
│   ├── issues/          # Issue JSON files (used by both modes)
│   ├── events.jsonl     # Event log (JSONL mode only)
│   └── hooks/           # Git hook scripts
├── .dingles-hooks/      # Shared hooks (if using --shared)
└── .git/               # Git repository
```

In **branch mode** (default), issues are synced to the `issues` branch.
In **JSONL mode**, issues are committed to the same branch as code.

> **For AI agents**: the `issues` branch is internal dingles storage. You never need to
> `git checkout issues` or switch branches to read or update issues — always use the
> `dingles` CLI from your normal working branch.

## Git Integration

Dingles automatically detects the git repository root and stores issues based on the configured mode.

For **branch mode**, issues are synced to the `issues` branch (internal storage; you do not need to check it out):

```bash
# Sync changes to dingles storage branch (internal; no manual checkout needed)
dingles create --sync "New issue"
dingles close ding-abc123 --reason "Done" --sync

# Or manually
git add .dingles/issues/
git commit -m "Update issues"
git push origin issues
```

For **JSONL mode**, issues are committed to the same branch:

```bash
git add .dingles/events.jsonl
git commit -m "dingles: update issues"
git push
```

## AI Agent Setup

When you run `dingles init --agents`, it creates or updates an `AGENTS.md` file in your project with instructions for AI agents. This tells AI coding agents (like Claude Code, Copilot, etc.) to use dingles for task tracking instead of markdown TODO lists.

```bash
dingles init --agents
```

The generated `AGENTS.md` includes:
- How to use dingles commands
- Issue types and priorities
- Workflow instructions for AI agents
- Important rules (use dingles, not TODOs)

### Sync Flags

- `--commit`: Auto-commit changes to local git
- `--sync`: Auto-commit and push changes (to the dingles storage branch in branch mode)

```bash
dingles create --sync "New issue"
dingles close ding-abc123 --reason "Done" --sync
```

### Progress Comments

```bash
# Add a comment with findings
dingles update --comment "Root cause is a race condition in worker.go" ding-abc123

# Add a comment from a file (for longer notes)
dingles update --comment-file findings.txt ding-abc123

# ...or from stdin ('-' reads stdin for every *-file flag)
printf 'long note\n' | dingles update --comment-file - ding-abc123

# Claim an issue and record that work started in the same call

dingles claim --comment "Starting implementation" ding-abc123

# Or claim first, then comment separately
dingles claim ding-abc123
dingles update --comment "Starting implementation" ding-abc123

# AI agents should identify themselves
dingles update --author ai --comment "Analyzed the call stack, issue is in parser.go:42" ding-abc123

### Sharing Issues

Issues sync via git like any code:

```bash
# After pulling changes
git pull

# Your local issues are automatically updated
dingles list
```

## Git Hooks

Dingles includes git hooks to ensure issues stay synced with your commits and pushes:

- **pre-commit**: Flushes pending changes before commit
- **pre-push**: Blocks push if there are uncommitted dingles changes
- **post-merge**: Syncs issues after git pull/merge

### Install Hooks

```bash
# Install hooks to .git/hooks/ (local only)
dingles hooks

# Install to .dingles-hooks/ and configure git hooksPath (for teams)
dingles hooks --shared
```

The `--shared` option is useful for teams because the hooks are stored in `.dingles-hooks/` which can be committed to the repository, ensuring all team members have the same hooks.

### Hook Behavior

Hooks are mode-aware and check `config.json` to determine behavior:

- **pre-commit**: When `auto_sync: true`, auto-commits changes to issues
- **pre-push**: Checks for uncommitted changes in `.dingles/issues/` (branch mode) or `.dingles/events.jsonl` (JSONL mode)
- **post-merge**: When `auto_sync: true`, pulls latest from issues branch (internal storage; no manual checkout needed)

## Environment Variables

- `DINGLES_DIR` - Override the `.dingles` directory location
- `USER` - Used as default assignee for `claim` command

## Configuration

Dingles stores configuration in `.dingles/config.json`:

```json
{
  "mode": "branch",
  "issues_branch": "issues",
  "auto_sync": false
}
```

### Config Options

| Option | Default | Description |
|--------|---------|-------------|
| `mode` | `branch` | Storage mode: `branch` or `jsonl` |
| `issues_branch` | `issues` | Branch name for issues (branch mode) |
| `auto_sync` | `false` | Auto-sync changes on every operation |

### Storage Modes

**Branch Mode (default)**: Issues stored in `.dingles/issues/*.json`, synced to a dedicated `issues` branch. Clean separation between code and issues.

**JSONL Mode**: Issues stored in `.dingles/events.jsonl` as an append-only event log, committed to the same branch as code. Full audit trail of changes.

See [DESIGN.md](DESIGN.md) for detailed comparison.

### Sync Behavior

By default (`auto_sync: false`), changes are local. Use `--sync` flag to commit and push:

```bash
dingles create "New issue" --sync
dingles close ding-abc123 --reason "Done" --sync
```

Without `--sync`, a warning is shown if local changes exist.

## Exit Codes

- `0` - Success
- `1` - Error

## Help

```bash
# Global help
dingles --help

# Command help
dingles create --help
dingles list --help

# Verbose output for debugging
dingles --verbose <command>
dingles --debug <command>
```

## Design

See [DESIGN.md](DESIGN.md) for technical details.

## License

MIT
