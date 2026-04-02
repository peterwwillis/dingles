# Design Document

## Goals

1. **Simplicity**: Minimal dependencies, pure Go implementation, no database server required
2. **Git Integration**: Issues stored in a text file that can be committed, pushed, and pulled
3. **AI-Friendly**: Machine-readable output (JSON), easy to script and automate
4. **Dependency Tracking**: Issues can depend on other issues, with cycle detection
5. **Team-Ready**: Git hooks for sync, branch merging for collaboration

## Architecture

### Storage Modes

Dingles supports two storage modes:

#### JSONL Mode (`--mode jsonl`)
Issues are stored as events in `.dingles/events.jsonl`. Each line is a JSON object.

#### Branch Mode (`--mode branch`) (Default)
Issues are stored in a dedicated git branch (`.dingles/issues`). Each issue is a separate JSON file, allowing for easier merging and conflict resolution.

Both modes use an append-only event log format that makes it easy to:
- Track history and changes
- Sync via git
- Reconstruct state at any point

### Issue Structure

```json
{
  "type": "create",
  "issue": {
    "id": "ding-abc12345",
    "title": "Fix authentication bug",
    "description": "Users cannot log in with special characters",
    "type": "bug",
    "priority": 0,
    "status": "open",
    "assignee": "agent-1",
    "parent": "ding-xyz98765",
    "depends_on": ["ding-abc11111"],
    "tags": ["security", "urgent"],
    "created_at": "2026-04-01T12:00:00Z",
    "updated_at": "2026-04-01T12:00:00Z",
    "closed_at": null,
    "closed_reason": null
  },
  "timestamp": "2026-04-01T12:00:00Z"
}
```

### Types

- **task**: General work item
- **bug**: Bug report
- **epic**: Large feature or project

### Priorities

- **P0**: Critical, do first
- **P1**: High priority
- **P2**: Medium priority
- **P3**: Low priority
- **P4**: Very low priority

### Statuses

- **open**: Issue is waiting to be worked on
- **in_progress**: Issue is being worked on
- **closed**: Issue is complete

### Dependencies

Issues can depend on other issues. An issue with open dependencies will not appear in the `ready` list until all dependencies are closed.

Circular dependencies are detected and prevented at creation time.

## Components

### Store (`internal/store`)

The store layer handles:
- Creating, reading, updating, deleting issues
- Appending events to the JSONL file (or branch files)
- Replaying events to reconstruct current state
- Detecting circular dependencies
- Compacting closed issues
- Merging issues from other branches

### Git (`internal/git`)

The git layer provides:
- Finding the repository root
- Committing changes with a message
- Checking for uncommitted changes
- Stashing changes
- Branch operations (for branch storage mode)

### CLI (`cmd/dingles` and `internal/commands`)

The CLI layer provides the user interface:
- Parsing command-line arguments
- Coordinating with the store
- Formatting output (table or JSON)
- Handling verbose/debug modes
- Installing git hooks

### Git Hooks (`.dingles/hooks/`)

Dingles includes shell scripts for git hooks that ensure issues stay synced:
- **pre-commit**: Flushes pending changes before commit
- **pre-push**: Blocks push if there are uncommitted changes to events file
- **post-merge**: Syncs issues after git pull/merge

Hooks can be installed locally (`.git/hooks/`) or shared (`.dingles-hooks/` with `core.hooksPath`).

## Workflow

### Basic Workflow

1. **Initialize**: `dingles init` creates `.dingles/` directory with events.jsonl and hooks
2. **Create Issues**: `dingles create "Task name"`
3. **Work**: Use `dingles ready` to find issues with no blockers
4. **Claim**: `dingles claim <id>` to assign and mark in-progress
5. **Complete**: `dingles close <id> --reason "Fixed"`
6. **Commit**: `dingles close --commit <id>` to auto-commit changes

### Dependency Workflow

1. Create parent issue: `dingles create "Build API"`
2. Create child issue: `dingles create "Write API docs"`
3. Add dependency: `dingles dep add <child-id> <parent-id>`
4. Child now shows in `ready` only after parent is closed

### Git Workflow

For teams using git:

1. Initialize in repo root: `dingles init --agents`
2. Install hooks: `dingles hooks` (or `dingles hooks --shared` for teams)
3. Commit `.dingles/` to git
4. Use `--commit` flag for auto-commits, or manually commit changes
5. Pull changes to sync issues from other agents
6. Use `dingles merge <branch>` to merge issues from feature branches

### Hook Installation

```bash
# Local hooks (not version controlled)
dingles hooks

# Shared hooks (committed to repo)
dingles hooks --shared
# Then: git add .dingles-hooks/ && git commit -m "Add dingles hooks"
```

The hooks prevent:
- Committing with un-synced issue changes
- Pushing stale issues to remote
- Stale local issues after pull/merge

## Design Decisions

### Why JSONL over SQLite?

SQLite (used by beads) requires CGO and a separate binary. JSONL is plain text that:
- Works anywhere git works
- Is human-readable
- Merges cleanly
- Requires no external dependencies

### Why Events Instead of Current State?

Storing events (append-only log) provides:
- Complete audit trail
- Easy sync via git
- No locking required
- Can reconstruct state at any point

### Why Not Dolt?

Dolt provides SQL and branching, but adds complexity. For a simple issue tracker, plain JSONL with git's built-in versioning is sufficient.

## Future Considerations

- Branch-based issue isolation (separate branch for issues)
- Web interface
- Server mode for multi-user access
- Issue search and filtering improvements
- Integration with other tools (Jira, GitHub Issues)
