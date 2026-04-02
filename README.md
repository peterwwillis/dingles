# Dingles

A simple, git-backed issue tracker for AI coding agents.

Dingles stores issues as JSON Lines (JSONL) in your git repository, making it easy for AI agents to create, track, and manage tasks without losing context between sessions.

## Features

- **Git-native**: Issues stored in `.dingles/events.jsonl`, committed like any code
- **Simple**: Pure Go, no external dependencies (no database server required)
- **Dependency tracking**: Issues can depend on other issues
- **AI-friendly**: Machine-readable JSON output, easy to script
- **Flexible**: Multiple output formats, verbose modes for debugging

## Installation

```bash
# Build from source
git clone https://github.com/peterwillis/dingles.git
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
```

## Commands

| Command | Description |
|---------|-------------|
| `dingles init [--agents]` | Initialize dingles (use --agents for AI setup) |
| `dingles create <title>` | Create a new issue |
| `dingles list` | List all issues |
| `dingles show <id>` | Show issue details |
| `dingles update <id>` | Update an issue |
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
  --description string   New description
  --assignee string     New assignee
  --priority int        New priority (0-4)
  --status int         New status (0=open, 1=in_progress, 2=closed)
  --depends-on string   Comma-separated dependency IDs
  --commit             Auto-commit changes
```

### Close Options

```bash
dingles close [options] <issue-id>

Options:
  --reason string       Reason for closing
  --commit             Auto-commit changes
```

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
│   ├── events.jsonl    # All issue events (commit this)
│   └── hooks/          # Git hook scripts (used by dingles hooks)
├── .dingles-hooks/     # Shared hooks (if using --shared)
└── .git/               # Git repository
```

## Git Integration

Dingles automatically detects the git repository root and stores issues in `.dingles/events.jsonl`.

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

### Auto-commit

Use the `--commit` flag to automatically commit changes:

```bash
dingles create --commit "Add new feature"
dingles close --commit ding-abc123 --reason "Done"
```

### Manual Commit

```bash
git add .dingles/events.jsonl
git commit -m "dingles: update issues"
```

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

- **pre-commit**: Runs `dingles compact --quiet` to ensure closed issues are compacted before commit
- **pre-push**: Checks for uncommitted changes to `.dingles/events.jsonl` and blocks the push if there are any
- **post-merge**: Runs `dingles compact --quiet` after pull/merge to sync local state

## Environment Variables

- `DINGLES_DIR` - Override the `.dingles` directory location
- `USER` - Used as default assignee for `claim` command

## Configuration

Dingles stores no configuration files. All options are passed via command-line flags.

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
