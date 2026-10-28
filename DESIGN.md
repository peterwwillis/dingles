# Design Document

## Goals

1. **Simplicity**: Minimal dependencies, pure Go implementation, no database server required
2. **Git Integration**: Issues stored as JSON files that can be committed, pushed, and pulled
3. **AI-Friendly**: Machine-readable output (JSON), easy to script and automate
4. **Dependency Tracking**: Issues can depend on other issues, with cycle detection
5. **Team-Ready**: Git hooks for sync, branch merging for collaboration

## Storage Modes

Dingles supports two storage modes that share the same `.dingles/` directory structure but differ in git sync behavior.

### Shared Structure

Both modes use:
```
.dingles/
├── config.json    # Configuration (always created on init)
└── issues/        # Issue JSON files
```

### Branch Mode (`--mode branch`) - Default

**Storage**: `.dingles/issues/*.json` - One JSON file per issue containing the current state.

**Git Integration**: Issues are synced to a dedicated `issues` branch, separate from code branches (main, feature, etc.).

> **Note for AI agents**: the `issues` branch is internal dingles storage. Do not check it
> out or switch to it; always use the `dingles` CLI from your normal working branch.

```
Repository:
  main branch:           code files...
  feature branch:        code files...
  issues branch:         .dingles/issues/*.json  (separate commit history)
```

**Advantages**:
- Clean separation between code and issues
- Issues don't clutter code branch history
- Easier to review issues separately from code
- Hash-based merge deduplication for cross-branch sync

**Configuration**:
```json
{
  "mode": "branch",
  "issues_branch": "issues",
  "auto_sync": false
}
```

### JSONL Mode (`--mode jsonl`)

**Storage**: `.dingles/events.jsonl` - Append-only event log where each line is a JSON event.

**Git Integration**: Issues are committed to the same branch as code (main, feature, etc.).

```
Repository:
  main branch:           code files... + .dingles/events.jsonl
  feature branch:        code files... + .dingles/events.jsonl
```

**Event Log Format**:
```json
{"type":"create","issue":{...},"timestamp":"..."}
{"type":"update","issue":{...},"timestamp":"..."}
```

**Advantages**:
- Full audit trail of all changes
- Issues tied to same commit history as code
- No separate branch management
- Human-readable change history

**Configuration**:
```json
{
  "mode": "jsonl",
  "issues_branch": "issues",
  "auto_sync": false
}
```

### Mode Comparison

| Aspect | Branch Mode | JSONL Mode |
|--------|------------|------------|
| Storage | `.dingles/issues/*.json` | `.dingles/events.jsonl` |
| Format | Current state snapshots | Append-only event log |
| Git | Dedicated `issues` branch | Same branch as code |
| History | Git commit history | Full event audit trail |
| Merge | Hash-based deduplication | Git line-based |
| Use case | Clean code/issues separation | Issues tied to code history |

### Sync Behavior

By default (`auto_sync: false`), changes are local and users must sync manually:

```bash
# Branch mode - sync to dingles storage branch (internal; no manual checkout needed)
git add .dingles/issues/
git commit -m "Update issues"
git push origin issues

# JSONL mode - sync to same branch
git add .dingles/events.jsonl
git commit -m "Update issues"
git push
```

With `--sync` flag, changes are auto-committed and pushed.

### Why Two Modes?

- **Branch mode**: For projects wanting clean separation between code and issue tracking
- **JSONL mode**: For projects wanting issues in the same commit history as code changes

Both modes store issues in `.dingles/issues/` for read operations; JSONL mode additionally maintains an event log in `.dingles/events.jsonl` for history.

### Issue Structure

Issues are stored as JSON files in `.dingles/issues/`:

```json
{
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
  "comments": [
    {
      "id": "cmt-a1b2c3d4",
      "author": "agent-1",
      "body": "Found root cause in auth.go:42",
      "created_at": "2026-04-01T14:00:00Z"
    }
  ],
  "created_at": "2026-04-01T12:00:00Z",
  "updated_at": "2026-04-01T14:00:00Z",
  "closed_at": null,
  "closed_reason": null,
  "version": 2,
  "hash": "abc123..."
}
```

In JSONL mode, each change is also appended to `.dingles/events.jsonl` as an event:

```json
{
  "type": "create",
  "issue": {...},
  "timestamp": "2026-04-01T12:00:00Z",
  "hash": "abc123..."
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

State is a plain field with no one-way doors: every transition is allowed and
goes through a single write path.

- `claim` sets `in_progress` (and the assignee)
- `close` sets `closed` with a reason
- `dingles update --status <open|in_progress|closed>` sets any status, which
  covers `closed -> open` (reopen) and `in_progress -> open` (back to the
  backlog) as well as everything in between

The write path keeps close metadata consistent with the lifecycle: entering
`closed` stamps `closed_at` and records `closed_reason`, and every transition
out of `closed` clears both. A non-status edit of a closed issue still demands
`--force`; an explicit `--status` does not, because it is the sanctioned way
out of the closed state.

### Dependencies

Issues can depend on other issues. An issue with open dependencies will not appear in the `ready` list until all dependencies are closed.

Circular dependencies are detected and prevented at creation time.

### Comments

Issues can accumulate comments as work progresses. Comments are append-only and can be added via the `update` command:

```bash
# Simple comment
dingles update --comment "Found root cause in auth.go:42" ding-abc123

# Comment from a file ('-' reads stdin)
dingles update --comment-file findings.txt ding-abc123
printf 'long note\n' | dingles update --comment-file - ding-abc123

# With author identification (useful for AI agents)
dingles update --author ai --comment "Analysis complete: parser.go line 42" ding-abc123
```

Each comment has:
- `id`: Unique identifier (`cmt-` prefix)
- `author`: Who made the comment (defaults to `$USER`)
- `body`: The comment text
- `created_at`: Timestamp of when the comment was added

Comments are displayed in `dingles show <id>` output and are included in JSON format output. They are stored as part of the issue's JSON and included in hash calculations for merge deduplication.

### Long Text Input

Every long text field has a file form, because agents routinely pass text that
shell quoting and argument-length limits cannot carry:

| Field | Inline flag | File flag |
|-------|-------------|-----------|
| description (`create`, `update`) | `--description` | `--from-file` |
| comment (`update`) | `--comment` | `--comment-file` |
| comment (`claim`) | `--comment` | `--from-file`, `--comment-file` |
| close reason (`close`) | `--reason` | `--from-file` |

`-` as the file path reads stdin. Inline and file forms are mutually exclusive
(an error, never a silent precedence rule); a missing file aborts before any
write; trailing newlines are trimmed so editor-written files do not append a
blank line. `update` has two long fields, so `--from-file` there means the
description and `--comment-file` means the comment.

## Components

### Store (`internal/store`)

The store layer handles:
- Creating, reading, updating, deleting issues
- Writing issue files to `.dingles/issues/`
- Appending events to `.dingles/events.jsonl` (JSONL mode)
- Syncing with git branch (branch mode)
- Detecting circular dependencies
- Compacting closed issues
- Merging issues from other branches

Two implementations:
- `JSONLStore`: Handles events log + git operations
- `BranchStore`: Handles issue files + dedicated branch sync

### Git (`internal/git`)

The git layer provides:
- Finding the repository root
- Committing changes with a message
- Checking for uncommitted changes
- Stashing changes
- Branch operations (create, checkout, push, pull)
- Remote detection

### CLI (`cmd/dingles` and `internal/commands`)

The CLI layer provides the user interface:
- Parsing command-line arguments
- Coordinating with the store
- Formatting output (table or JSON)
- Handling verbose/debug modes
- Installing git hooks
- Sync warnings for unsynced changes

### Git Hooks (`.dingles/hooks/`)

Dingles includes shell scripts for git hooks that ensure issues stay synced. Hooks are mode-aware and check `config.json` to determine behavior:

- **pre-commit**: (when `auto_sync: true`) Auto-commits changes
- **pre-push**: Checks for uncommitted changes, blocks if found
- **post-merge**: (when `auto_sync: true`) Pulls latest from issues branch (internal storage; no manual checkout needed)

Hooks can be installed locally (`.git/hooks/`) or shared (`.dingles-hooks/` with `core.hooksPath`).

## Workflow

### Basic Workflow

1. **Initialize**: `dingles init` creates `.dingles/` directory with config, issues dir, and hooks
2. **Create Issues**: `dingles create "Task name"`
3. **Work**: Use `dingles ready` to find issues with no blockers
4. **Claim**: `dingles claim <id>` to assign and mark in-progress
5. **Complete**: `dingles close <id> --reason "Fixed"` (reopen later with `dingles update --status open <id>`)
6. **Sync**: `git push` to sync changes (or use `--sync` flag)

### Dependency Workflow

1. Create parent issue: `dingles create "Build API"`
2. Create child issue: `dingles create "Write API docs"`
3. Add dependency: `dingles dep add <child-id> <parent-id>`
4. Child now shows in `ready` only after parent is closed

### Git Workflow

For teams using git:

1. Initialize in repo root: `dingles init --agents`
2. Install hooks: `dingles hooks` (or `dingles hooks --shared` for teams)
3. Commit `.dingles/` to git (or use `--sync` flag)
4. Use `--sync` flag for auto-commit+push, or manually sync
5. Pull changes to sync issues from other agents
6. Use `dingles merge <branch>` to merge issues from feature branches

### Sync Behavior

By default, changes are local. Use `--sync` to auto-commit and push:

```bash
# Create and sync immediately
dingles create "New feature" --sync

# Update and sync
dingles close ding-abc123 --reason "Done" --sync

# Manual sync (alternative)
git add .dingles/issues/
git commit -m "Update issues"
git push origin issues
```

### Hook Installation

```bash
# Local hooks (not version controlled)
dingles hooks

# Shared hooks (committed to repo)
dingles hooks --shared
# Then: git add .dingles-hooks/ && git commit -m "Add dingles hooks"
```

The hooks prevent:
- Committing with un-synced issue changes (when `auto_sync: true`)
- Pushing stale issues to remote
- Stale local issues after pull/merge

## Design Decisions

### Why JSON Files Over SQLite?

SQLite (used by beads) requires CGO and a separate binary. JSON files:
- Work anywhere git works
- Are human-readable
- Merge cleanly (especially in branch mode)
- Require no external dependencies
- Can be edited directly if needed

### Why Events in JSONL Mode?

Storing events (append-only log) provides:
- Complete audit trail
- Easy sync via git
- No locking required
- Can reconstruct state at any point
- Full history of changes

### Why Branch Mode?

Branch mode provides clean separation:
- Issues don't clutter code branch history
- Easier to review issues separately
- Team members can update issues without touching code
- Natural isolation for issue tracking workflow

### Why Configurable?

Different teams have different workflows:
- Solo developers may prefer simple JSONL mode
- Teams may want clean separation via branch mode
- Some want auto-sync, others prefer manual control
- Configurable `issues_branch` allows team conventions

### Why Sync Warnings?

Without warnings, users might forget to sync:
- Changes get lost if local repo is corrupted
- Team members don't see updates
- Conflicts accumulate

Warnings ensure users are aware of sync status without forcing auto-sync behavior.

## Future Considerations

- [x] Branch-based issue isolation (separate branch for issues) - Implemented as branch mode
- [ ] Web interface
- [ ] Server mode for multi-user access
- [ ] Issue search and filtering improvements
- [ ] Integration with other tools (Jira, GitHub Issues)
- [ ] Issue templates
- [ ] Due dates and reminders
- [x] Issue comments/threading
