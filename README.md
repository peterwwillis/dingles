# Dingles

A simple, git-backed issue tracker for AI coding agents.

Dingles stores issues as JSON files in your git repository, making it easy for AI agents to create, track, and manage tasks without losing context between sessions.

## Features

- **Git-native**: Issues stored in git, synced like code
- **Two storage modes**: `current` (issues ride along your working branch) or `branch` (issues live on a dedicated branch, so your working branch stays clean)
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

# Find ready-to-work issues (no blockers, nothing held by somebody else)
dingles ready

# ...or ask the same question about a colleague
dingles ready --assignee alice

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
| `dingles show [--format json] <id>` | Show every field, plus comment IDs and missing-dependency warnings |
| `dingles update <id>` | Update an issue (fields, comments, `--status`) |
| `dingles edit <id>` | Edit an issue in $EDITOR (alias of `update --edit`) |
| `dingles close <id>` | Close an issue (alias of `update --status closed`) |
| `dingles open <id>` | Reopen an issue (alias of `update --status open`) |
| `dingles assign <id> [user]` | Set who holds an issue (`--none` to clear) |
| `dingles unassign <id>` | Unassign an issue (alias of `assign --none`) |
| `dingles claim <id>` | Claim an issue (assign to yourself, mark in_progress) |
| `dingles ready [--assignee <who>]` | List the work you can start: open, unblocked, and not held by somebody else |
| `dingles status [--format json] [--strict]` | Report issue-storage health (read-only) |
| `dingles doctor [--fix] [--fix-branches] [--upgrade]` | Repair issue-storage drift (including a working copy that is ahead of the storage branch); `--upgrade` plans an additive config/docs migration, `--upgrade --fix` applies it |
| `dingles sync` | Commit pending issue changes and push them |
| `dingles fetch` | Fetch issue changes from the remote now (reads never fetch) |
| `dingles config [--schema] [--check]` | Publish the config schema this build writes, and compare the repository's file with it |
| `dingles stats [--format json]` | Show statistics: total, open, in progress, blocked, closed |
| `dingles dep add/remove` | Manage dependencies |
| `dingles tree [--closed] [id]` | Show the ticket tree: children and blocked tickets nested, closed left out unless `--closed` |
| `dingles delete <id>` | Delete an issue (`--update-deps` / `--allow-dangling-refs` / `--allow-orphans` for the references pointing at it) |
| `dingles compact [--dry-run]` | Remove closed issues from history, with the same reference discipline |
| `dingles init --mode branch` | Store issues on a dedicated branch |
| `dingles merge [branch]` | Consolidate issues from both storage layouts into the configured mode |
| `dingles hooks [--shared]` | Install git hooks for dingles |

## Common Options

### Global Options

- `--help` - Show help
- `--verbose` - Show verbose messages
- `--debug` - Show debug messages (implies `--verbose`)
- `--quiet` - Suppress storage warnings and non-essential messages
- `--no-git` - Disable git integration
- `--mode current|branch` - Override the configured storage mode for one command

### Init Options

```bash
dingles init [options]

Options:
  --agents        Create or update AGENTS.md with dingles instructions for AI agents
  --mode string   Storage mode: current (default) or branch
                    current  issue files live on the branch you work on
                    branch   issue files live on a dedicated branch, keeping
                             your working branch clean
```

An existing `.dingles/config.json` is never reset: pass `--mode` explicitly to
switch storage mode. `--mode jsonl` is accepted as an alias for `current`.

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
  --force              Record a parent or dependency this clone cannot resolve
```

### List Options

```bash
dingles list [options]

Options:
  --status string       Filter: open, in_progress, blocked, closed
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
  --depends-on string   Comma-separated dependency IDs (an empty value clears them)
  --tags string         Comma-separated tags (an empty value clears them)
  --clear-description   Empty the description
  --clear-parent        Detach the issue from its parent
  --clear-depends-on    Remove every dependency
  --status string       New status (open, in_progress, blocked, closed)
  --reason string       Close reason (requires --status closed)
  --comment string      Add a progress comment
  --comment-file string Read comment from a file ('-' for stdin)
  --author string       Comment author (defaults to $USER)
  --if-unassigned       Refuse if the issue already has an assignee
  --expect-version int  Refuse unless the issue is at this version
  --commit              Auto-commit changes
  --force               Take the issue over even if someone else holds it,
                        or record a parent or dependency that does not exist
  --edit                Open editor to edit full issue
```

An empty value means "unchanged" for every text field — `--description ""`
leaves the description alone — so emptying one is an explicit flag. The
`--edit` form is the other way to say it: it clears a field by emptying that
field's section, so the form and the flags reach the same store write. The two
halves of a field can't be combined: `--clear-description` with `--description`,
`--clear-parent` with `--parent`, or `--clear-depends-on` with `--depends-on` is
an error rather than a silent precedence rule.

### Assign Options

```bash
dingles assign [options] <issue-id> [user]

Options:
  --none                 Unassign the issue
  --if-unassigned        Refuse if the issue already has an assignee
  --expect-version int   Refuse unless the issue is at this version
  --commit               Auto-commit changes
  --sync                 Commit and push changes
  --force                Take the issue over even if someone else holds it
```

`dingles assign <id>` assigns to you, `dingles assign <id> alice` to alice, and
`dingles assign --none <id>` (or `dingles unassign <id>`) leaves it held by
nobody. Assigning changes the holder only: it never moves the status, so
assigning a closed ticket leaves it closed. `claim` is the combination — assign
to yourself *and* `update --status in_progress` — in one write.

### Claim Options

```bash
dingles claim [options] <issue-id>

Options:
  --assignee string      Who to assign it to (default: $USER)
  --comment string       Add a comment with the claim
  --comment-file string  Read comment from file ('-' for stdin)
  --from-file string     Same as --comment-file for claim
  --author string        Comment author (defaults to $USER)
  --if-unassigned        Refuse if the issue already has an assignee
  --expect-version int   Refuse unless the issue is at this version
  --commit               Auto-commit changes
  --sync                 Commit and push changes
  --force                Take the issue over even if someone else holds it
```

#### Ownership

A ticket someone else holds is never silently touched. Every operation on an
issue — claiming or starting it, closing it, editing a field, adding a comment,
adding or removing a dependency, deleting it — refuses when the issue's assignee
is set and differs from the acting identity (`--assignee` when given, otherwise
`$USER`), naming the current holder. `--force` is the deliberate override.

Two things are exempt, by decision: `assign` and `claim` *change* the holder,
which is what those commands are for (they still refuse a foreign holder
without `--force`), and a ticket nobody has assigned cannot be somebody else's.

- `--if-unassigned` refuses an issue that already has *any* assignee, even you —
  what a loop wants when it should only pick up free work.
- `--expect-version N` refuses unless the issue is still at version `N`, so a
  read, a decision and a write cannot straddle somebody else's change. `--force`
  does not relax it: the version is an assertion about state, not a claim of
  ownership. Versions start at 1, so `--expect-version 0` (the flag's own
  "absent" value) and any negative number are usage errors rather than a
  silently skipped check.
- Reporting (`show`, `tree`, `stats`, `status`, `ready`, `list`) is read-only and
  never guarded.
- `create` declares no guard: the ticket does not exist yet, so a comment typed
  into the create form belongs to the creation that just happened.

### Close and Open Options

`close` and `open` are aliases of `update` with the status preset, so they take
every `update` option and it means the same thing there:

```bash
dingles close [options] <issue-id>   # = update --status closed
dingles open  [options] <issue-id>   # = update --status open

Options (same as update, plus the close reason):
  --reason string         Reason for closing (recorded as closed_reason)
  --from-file string      Read the new description from file ('-' for stdin)
  --if-unassigned         Refuse if the issue already has an assignee
  --expect-version int    Refuse unless the issue is at this version
  --commit                Auto-commit changes
  --sync                  Commit and push changes
  --force                 Take the issue over even if someone else holds it
```

Because the alias already sets the status, a contradicting `--status`
(`close --status open`) is an error rather than a silent override; restating
the alias's own status is accepted as redundant. Re-closing a closed issue only
moves `closed_at` when `--reason` says something different from what is already
recorded.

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

# Claim comment from a file
dingles claim --from-file plan.md ding-abc123

# close is an alias of update, so --from-file there sets the description
dingles close --reason "Superseded" --from-file findings.md ding-abc123
```

Passing both the inline value and its file flag is an error, so content is
never silently dropped; a missing file aborts the command before anything is
written. Trailing newlines are trimmed so editor-written files do not append a
blank line.

### Status Transitions

Any status change is a single `update` invocation:

```bash
dingles update --status <open|in_progress|blocked|closed> [options] <issue-id>
```

`claim`, `close` and `open` remain the shorthands for "start work", "finish
work" and "this came back", and each is the `update` call with the status
preset. `blocked` is set with `dingles update --status blocked <id>`: it is a
normal status with no extra metadata, excluded from `ready` and counted by
`stats`. `assign` is the exception that is not a transition at all: it changes
who holds the ticket and nothing else. Entering `closed` stamps `closed_at` and
records `--reason`; leaving `closed` clears both.

Closed is a state, not a lock: an issue can be edited, commented on, and have
dependencies added or removed after it closes, and none of that needs
`--force` or quietly reopens it. A typo in a title, a lesson recorded after
the fact, and a dependency discovered late are all normal, and an issue that
has to be reopened to be annotated loses the fact that its work finished.

### Delete and Compact Options

Removing a ticket is the one operation that can break references held by
*other* tickets, so both commands that remove one refuse to do it silently:

```bash
dingles delete [options] <issue-id>
dingles compact [options]

Options (both commands):
  --update-deps           Drop the references other tickets hold into these
  --allow-dangling-refs   Remove them anyway, leaving those references broken
  --allow-orphans         Remove them even though children name them as parents
  --commit                Auto-commit changes
  --sync                  Commit and push changes  (delete only)
  --force                 Delete it even if someone else holds it  (delete only)
  --dry-run               Show what would be removed without making changes  (compact only)
  --quiet                 Don't print the summary line  (compact only)
```

A ticket another ticket depends on, or a parent that children name, is refused
with the tickets that would break and the flags that would settle it:

```console
$ dingles delete ding-abc123
tickets still depend on this one: ding-def456 (depends on ding-abc123)
  --update-deps drops those references
  --allow-dangling-refs removes it anyway, leaving them broken
  --force does not override this
```

`--force` is deliberately not one of the escape hatches: it settles *who* may
delete a ticket, never *what happens* to the references into it. The three
answers are distinct and each is reported by the run that takes it — `Rewrote
1 ticket(s) so they no longer point at it: ding-def456`, or `kept a broken
reference: ding-def456 depends on ding-abc123` for the deliberate case, which
`doctor` then reports as `dangling-dependency`.

`compact` removes closed tickets and follows the same rules, so it cannot be
used to launder a delete that would have been refused. Its `--dry-run` prints
the plan (what would be removed, what would be rewritten) and changes nothing.

```bash
# Drop the references and keep every ticket consistent
dingles delete --update-deps ding-abc123
dingles compact --update-deps

# Leave the references broken on purpose (doctor will report them)
dingles delete --allow-dangling-refs ding-abc123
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

`dep add` checks that the ticket it names exists, and says so by name if it
does not (a typo and a ticket living on another branch or remote look exactly
alike, so the refusal also prints the two ways to mean it). `create` and
`update` validate the references they set — `--parent` and `--depends-on` — the
same way, and a ticket may never be its own parent or its own dependency:

```bash
# The parent is on another branch, another clone, or not synced yet
dingles dep add --force $TASK $PARENT_ON_ANOTHER_REMOTE

# Every dangling dependency in this repository is intended, so stop asking
jq '.allow_dangling_refs = true' .dingles/config.json > cfg && mv cfg .dingles/config.json
```

`dep remove` is idempotent: removing a dependency that is already absent — or
was never there — succeeds without changing the issue, so scripts can re-run
it. A ticket cannot depend on itself, and `--force` does not make that
possible.

### What Counts as Ready

A ticket is ready for you when all four are true: it is `open` (claimed or
blocked work is not work to start), no dependency of it is still open, every
dependency it names exists, and nobody else holds it. `--assignee` asks the same question about a
named person; the default is you, the same identity the ownership guards use.

Tickets hidden because a dependency does not exist are reported on stderr, with
the commands that repair them — they can never become workable on their own:

```text
warning: 1 ticket(s) are not ready: they depend on tickets that do not exist
  code: missing-dependency
  ding-abc123 depends on ding-ffffffff
  fix: dingles list shows ding-abc123; dingles dep remove ding-abc123 ding-ffffffff drops the dangling dependency
```

Tickets held by somebody else are hidden without a warning: a colleague's claim
is work in progress, not a problem to report.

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

### Trees

```bash
# Every open ticket, with children and blocked tickets nested beneath
# their parent; a ticket drawn twice becomes "→ ding-x (see above)"
dingles tree

# Include closed tickets (--all is the old alias)
dingles tree --closed

# One ticket's corner of the forest; a non-existent id is an error
dingles tree ding-abc123
```

### Filter and Format

```bash
# List only open bugs
dingles list --type bug --status open

# Get JSON for scripting
dingles list --format json

# Show verbose output
dingles --verbose list

# One ticket, every field, with comment IDs
dingles show ding-abc123

# The same ticket as one JSON document: its fields plus `depends_on`, so a
# stream decoder reads a single value and then EOF
dingles show --format json ding-abc123

# A ticket whose dependency was deleted: the ticket still prints, and the
# missing dependency is a warning on stderr (exit code stays 0)
dingles show ding-abc123
```

## File Structure

```
.
├── .dingles/
│   ├── config.json      # Documented, editable configuration
│   ├── issues/          # Issue storage working copy (branch mode)
│   ├── state.json       # Storage-branch sync state (branch mode, gitignored)
│   ├── events.jsonl     # Issue event log (current mode)
│   └── hooks/           # Git hook scripts
├── .dingles-hooks/      # Shared hooks (if using --shared)
└── .git/               # Git repository
```

**Current mode** (default) keeps issues on the branch you are working on.
**Branch mode** keeps them on a dedicated branch (`issues` by default) and leaves
your working branch free of issue files — `.dingles/issues/` is a gitignored
working copy of that branch.

> **For AI agents**: the storage branch is internal dingles storage. You never need to
> `git checkout issues` or switch branches to read or update issues — always use the
> `dingles` CLI from your normal working branch.

## Git Integration

Dingles finds the git repository root and stores issues according to the
configured storage mode. Nothing happens on the network unless you ask for it:
an explicit remote command (`dingles fetch`, `dingles sync`, `--sync`), or a
command that changes a ticket with `auto_fetch` enabled. Read-only commands
never fetch.

For **current mode**, issue changes are committed with the code on your working
branch:

```bash
dingles create --commit "New issue"     # commit .dingles/ with the code
dingles create --sync "New issue"       # commit and push the working branch
```

For **branch mode**, issue changes are committed to the storage branch only. The
branch is written through git plumbing, so it is never checked out and your
working tree, index and HEAD are untouched:

```bash
dingles create --commit "New issue"     # commit to the issues branch
dingles create --sync "New issue"       # commit and push the issues branch
```

Committing never deletes a ticket just because its file is gone from
`.dingles/issues/`. A missing file cannot distinguish a cleanup from a
deliberate delete, so the commit restores every issue the storage branch has and
the working copy lost, and says so on stderr. Deliberate deletions still
propagate: `delete` and `compact` record the removal, and that record is what the
next commit acts on. See
[`incomplete-issue-working-copy`](#storage-health) for the warning that reports
the condition.

Every commit also says what it changed, and keeps what it shrinks:

```bash
git log --format=%B issues
# dingles: create issue ding-1a2b3c4d
#
# issue files: added 1, removed 0
```

A commit that removed something names the tip it replaced, and that tip is kept
under `refs/dingles/backup/<branch>-<timestamp>` — local only, never pushed:

```
issue files: added 0, removed 1
previous tip kept as refs/dingles/backup/issues-20261116T110301.123456789
```

Those refs are not pruned automatically: an automatic cleanup would have thrown
away the only surviving copy in the incident this guards against, one commit
after the damage. List and drop them when you trust the branch again:

```bash
git for-each-ref refs/dingles/backup     # what is kept
# when you no longer need the way back:
git for-each-ref --format='delete %(refname)' refs/dingles/backup | git update-ref --stdin
```

Branch mode also keeps a command log, outside the issue cache, at
`$(git rev-parse --git-dir)/dingles-audit.jsonl`: one JSON line per store write,
with time, argv, working directory, pid, the dingles build and what the write
touched (`write`, `remove`, `commit`, `refresh`, `merge`, `repair`). It is
local-only and
never pushed, and it is the only record of *which command* did something once the
working copy is gone — see
[the 2026-11-11 postmortem](docs/postmortem/2026-11-11-issue-branch-data-loss.md)
for why that matters. It records the arguments of the command that wrote, so
treat it like shell history. Set `disable_audit_log: true` in the config to turn
it off.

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

The generated `.dingles/README.md` carries a stamp naming the dingles version
that wrote it (`Generated by dingles vX.Y.Z`, or `dev` for a build without an
injected version). That stamp is the generator's version — not the config schema
version and not the tickets' version. If `dingles version` reports a different
version than the stamp, the installed binary's `dingles <command> --help` is
authoritative; to refresh the generated files deliberately, run
`dingles init --agents` with the intended binary (check `dingles version` first).
Regeneration rewrites `.dingles/README.md` and the marked block in `AGENTS.md`,
and leaves your own `AGENTS.md` text outside that block untouched.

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

Issues live on the git remote like code, and read-only commands never fetch:

```bash
# Bring remote ticket changes into this clone
dingles fetch

# Commit pending changes and push them
dingles sync
```

`dingles fetch` fetches the storage branch, fast-forwards the local branch when
that is safe, and updates the local issue files without overwriting uncommitted
local edits. `dingles sync` fetches before it commits, so a clone that is behind
the remote still pushes as a fast-forward. With `auto_fetch: true`, a command
that changes a ticket fetches before it writes, so its ownership, version and
reference checks see fresh tickets.

In current mode issues live on the working branch: `dingles fetch` updates its
remote-tracking ref, and bringing the changes into the working tree is ordinary
git (`git pull`).

## Git Hooks

Dingles includes git hooks to ensure issues stay synced with your commits and pushes:

- **pre-commit**: nothing to flush — issue storage commits happen through the CLI
- **pre-push**: in current mode, blocks the push while `.dingles/events.jsonl` has uncommitted changes
- **post-merge**: nothing to do — the next command refreshes the issue working copy

### Install Hooks

```bash
# Install hooks to the git hooks directory (local only)
dingles hooks

# Install to .dingles-hooks/ and configure git hooksPath (for teams)
dingles hooks --shared
```

The `--shared` option is useful for teams because the hooks are stored in `.dingles-hooks/` which can be committed to the repository, ensuring all team members have the same hooks.

**If the repository already has hooks** — a pre-commit that runs your test or
docs gates, say — `dingles hooks` leaves any hook it did not generate alone and
reports it rather than replacing it, and its hooks install into the directory
git reports (`git rev-parse --git-path hooks`), so a linked worktree or a
configured `core.hooksPath` is honoured; `--shared` goes further by setting
`core.hooksPath` to `.dingles-hooks`, which bypasses `.git/hooks` entirely.
Dingles' own hooks are inert by design (`exit 0`, except the current-mode
pre-push check),
because dingles writes and commits issue changes itself — so in a repository
with its own hooks, the usual answer is not to install these at all.

### Hook Behavior

The hooks are deliberately small, because dingles writes issue changes as
commands run and commits them itself when configured to:

- **pre-commit**: nothing to flush — issue storage commits happen through the CLI
- **pre-push**: in current mode, blocks the push while `.dingles/events.jsonl` has uncommitted changes
- **post-merge**: nothing to do, because the next command refreshes the issue working copy

## Environment Variables

- `DINGLES_DIR` - Override the `.dingles` directory location
- `USER` - Used as the default assignee for `claim` and `assign`, and as the acting identity for the ownership guard

## Configuration

`dingles init` writes `.dingles/config.json`. The file is the live
configuration *and* its own documentation: it carries a `_documentation` block
that explains every option and the alternatives, and it stays valid JSON so
tools like `jq` keep working. Edit the values and the next command picks them
up.

```json
{
  "_documentation": {
    "schema_version": "Format version of this file (currently 2). …",
    "storage_mode": "\"current\" (default) keeps issue files on the branch you work on. …",
    "issues_branch": "Branch that stores issue files when storage_mode is \"branch\" (default \"issues\"). …",
    "auto_commit": "true commits issue changes to their git home after every command …",
    "auto_fetch": "true fetches the storage branch from the remote and refreshes the local issue files before each command that changes an issue …",
    "auto_push": "true pushes issue commits to the remote …",
    "allow_dangling_refs": "true lets a dependency name an issue this clone cannot see (another branch, another remote) …",
    "disable_audit_log": "true turns off the branch-mode command log (dingles-audit.jsonl) …",
    "fail_on_newer_schema": "true makes a config from a newer dingles a fatal error …"
  },
  "schema_version": 2,
  "storage_mode": "current",
  "issues_branch": "issues",
  "auto_commit": false,
  "auto_fetch": false,
  "auto_push": false,
  "allow_dangling_refs": false,
  "disable_audit_log": false,
  "fail_on_newer_schema": false
}
```

### Config Options

| Option | Default | Description |
|--------|---------|-------------|
| `schema_version` | `2` | Format version of the file. A file without it predates the current format (`legacy-config`); a file with a *higher* number was written by a newer dingles (`schema-ahead`). dingles never rewrites an existing `config.json`, in either direction |
| `storage_mode` | `current` | `current`: issue files live on the branch you work on. `branch`: they live on a dedicated branch |
| `issues_branch` | `issues` | Branch that stores issue files when `storage_mode` is `branch` |
| `auto_commit` | `false` (branch mode: `true` on a new repository) | Commit issue changes after every command that changes an issue. `dingles init --mode branch` sets it to `true`, because in branch mode the issue files are a gitignored cache: an uncommitted ticket exists nowhere durable |
| `auto_fetch` | `false` | Fetch the storage branch from the remote and refresh the issue files before each command that changes a ticket (`create`, `update`, `claim`, `delete`, …). Reads and local repairs never fetch; `dingles fetch` refreshes on demand |
| `auto_push` | `false` | Push after `auto_commit` (requires a remote) |
| `allow_dangling_refs` | `false` | `true` lets `create`, `update` and `dep add` record a parent or dependency whose target this clone cannot see (a ticket on another branch or remote) without `--force` on every command; `doctor --fix` then leaves those references alone instead of pruning them |
| `disable_audit_log` | `false` | `true` turns off the branch-mode command log (`$(git dir)/dingles-audit.jsonl`); ticket storage is unaffected |
| `fail_on_newer_schema` | `false` | `true` turns a `schema_version` newer than this binary into a fatal error instead of a warning: the binary refuses to run against a configuration it does not fully understand |

`dingles init` writes `config.json` only when the file is absent; it never
regenerates an existing one. The one exception is `--mode current|branch`, which
changes that single key in place and leaves every other key — including options
this build does not know — exactly as it was. It refuses to edit a file whose
`schema_version` is newer than the binary and says so.

A config from before 2.1 (`mode` / `auto_sync`) keeps working: `mode` maps onto
`storage_mode`, `auto_sync: true` onto `auto_commit`. `dingles status` reports it
as `legacy-config`; an `auto_sync: true` is also reported as `legacy-auto-sync`,
because the key promised a push this binary no longer performs — add
`"auto_push": true` next to `auto_commit` to get it back. A config written by a
newer dingles is reported as `schema-ahead` (a warning on every command, or an
error with `fail_on_newer_schema`).

Two commands make the difference between "older" and "newer" actionable:

- `dingles config --schema` prints every key this build writes, with its type,
  allowed values, default and meaning; `dingles config --check` compares the
  repository's file with that schema (present, missing, unknown and legacy keys).
- `dingles doctor --upgrade` prints the additive migration it would perform, and
  `dingles doctor --upgrade --fix` applies it: missing keys are added at their
  effective values, `mode`/`auto_sync` are dropped after mapping, `_documentation`
  is refreshed, every existing value and unknown key is preserved, and the old
  file is kept as `config.json.bak`. A `schema-ahead` file is refused, never
  downgraded.

Nothing rewrites a config *implicitly*: `--upgrade` is the explicit opt-in. See
[CONFIG_REPAIRS.md](CONFIG_REPAIRS.md) for the specific config problems dingles
can and cannot fix, and why.

### Storage Modes

**Current mode (default)**: Issues stored in `.dingles/events.jsonl` as an
append-only event log, committed to the same branch as code. Full audit trail,
one branch to push. It works on plain files in a directory that is not a git
repository; only the git-backed options (`--commit`, `--sync`, `auto_commit`)
need git.

**Branch mode**: One JSON file per issue, stored on a dedicated `issues` branch
(created as an issues-only branch). Your working branch never contains issue
files; `.dingles/issues/` is a gitignored working copy that dingles refreshes
from the storage branch and commits back to it. Clones hydrate automatically —
no `git checkout issues` needed, ever.

See [DESIGN.md](DESIGN.md) for the details.

### Moving Between Modes

The two modes keep their issues in different files under the same directory —
`events.jsonl` for current mode, `issues/` for branch mode — so switching modes
leaves a store the newly configured mode cannot see. `init --mode` warns about
this, and `doctor --fix` moves the stranded tickets into the configured store:

```bash
dingles init --mode branch
dingles doctor --fix          # moves tickets stranded in the other layout
dingles merge --dry-run       # or merge from a chosen source, reporting conflicts
```

`merge` is the general tool for tickets filed in the other mode (on this branch
or another):

With no argument the source is the working tree; with a branch it is that
branch's `.dingles` tree, read out of git without checking anything out. A merge
adds and never overwrites: a ticket both sides hold with the same content counts
as "already here", and one they disagree about is reported as a conflict with
both copies left untouched. The source's own integrity findings — an
unparseable event line or issue file — are printed as warnings, so a merge
cannot quietly drop a ticket it failed to read.

### Storage Health

Because the issue working copy is a cache of the storage branch, dingles checks
that it is treated like one. A real repository had branch mode active, the
storage branch correct, and 115 issue files committed to code branches with
nothing in `.gitignore` — silently, for months. Now:

```bash
dingles status             # read-only: mode, branch, every finding with its fix
dingles status --format json
dingles status --strict    # CI: the same report, but exit 1 when it has findings
dingles doctor             # the findings as a repair plan; changes nothing
dingles doctor --fix       # untrack the cache, add the .gitignore entries, remove
                           # a leftover events.jsonl
dingles doctor --fix --fix-branches
                           # also create/trim the storage branch; the old tip is
                           # kept as refs/dingles/backup/<branch>-<timestamp>
```

What a repair will *not* do is as important as what it will. It never rewrites
an existing `config.json`, in either direction: a `schema-ahead` file is reported
(`schema-ahead: skipped: not repaired ...`) and left byte-for-byte alone, because
regenerating it would drop every key this build does not know (see
[CONFIG_REPAIRS.md](CONFIG_REPAIRS.md)). It never touches issue data it cannot
parse either: an unreadable issue file is reported as `corrupt-issue-data` and
left on disk for you to repair by hand — `doctor` still exits 0, since a report
is not a failure, while `status --strict` (the CI door) exits 1.

Ordinary commands warn once on stderr when a finding that can pollute the
repository is present, and `--quiet` silences that warning. `doctor` never
pushes. One repair is deliberately withheld: when `allow_dangling_refs` is on,
dangling dependencies and unknown parents are reported as
`not repaired: allow_dangling_refs is on, so unresolvable references are
intended` and left in place — pruning them would delete exactly the references
the option was set to keep. See [DESIGN.md](DESIGN.md#storage-invariants-and-health)
for the full list of findings and repairs.

`incomplete-issue-working-copy` reports the one dangerous difference between the
working copy and the storage branch: issue files that exist on the branch but not
locally. Left alone, the next `--commit` would republish that absence and delete
the tickets from the store (it happened: 92 of 124). The commit restores them
first and reports the repair instead of performing it silently, `doctor --fix`
rebuilds them from the branch, and `status --strict` fails on the condition, so
CI sees it too. Two things the repair never touches: a file the working copy
still has (whatever was in it may be uncommitted work), and a file `delete` or
`compact` removed on purpose
(`state.json` records those, and that record is what makes a deliberate delete
propagate). The finding names the files it would restore. Every `status` and
`doctor` run in branch mode also ends with a note that the issue cache is not a
backup: a directory dingles keeps in `.gitignore` is exactly what
`git clean -xdf` deletes, and afterwards only the branch can say what was there.

### Sync Behavior

In **current mode** nothing is committed or pushed automatically by default: the
issues become part of your next commit. In **branch mode** a new repository sets
`auto_commit: true`, because the issue files there are a gitignored cache — an
uncommitted ticket would exist nowhere durable. Whatever the mode, a warning is
printed whenever issue changes are still local, and in branch mode that warning
spells out that `.dingles/issues` is one `git clean -xdf` away from gone.

```bash
# One-off commit / commit+push
dingles create "New issue" --commit
dingles close ding-abc123 --reason "Done" --sync

# Standalone: commit and push whatever is pending
dingles sync

# Or make it automatic in .dingles/config.json
# "auto_commit": true, "auto_push": false, "auto_fetch": false
```

`dingles sync` is the standalone form of `--sync` for both modes. It is the
command to run when the warning says a change is still local, and the one
`dingles doctor --fix` also performs when it repairs `pending-issue-changes`.
In branch mode it fetches the storage branch and fast-forwards it when that is
safe before committing, so the commit can be pushed as a fast-forward.

In branch mode, `refresh` never overwrites an uncommitted local edit (including
a local deletion): the storage branch is authoritative only for files you have
not touched. `auto_fetch` only affects commands that change a ticket, and an
explicit `dingles fetch` (or `dingles sync`, `--sync`, `auto_push`) fetches
even with `auto_fetch` off. Read-only commands never touch the network.

#### Which remote

The local step never depends on a remote: committing to the storage branch (or
the working branch in current mode) happens, and succeeds, on a repository with
no remote, a remote that is not called `origin`, or a remote that is
unreachable. Only the sharing step is optional.

The remote is resolved in one order: `branch.<storage_branch>.pushRemote`, then
`branch.<storage_branch>.remote` (unless it is `.`), then `remote.pushDefault`,
then the repository's only remote, then `origin`. So a repository whose only
remote is called `backup` or `upstream` pushes and fetches there without any
configuration. A repository with several remotes and none of those keys set is
treated as ambiguous: the push fails with the `git config branch.<branch>.remote
<remote>` command that resolves it, rather than sending tickets to a remote you
never named.

A failed fetch or push never fails the command. It is reported once on stderr,
says the issue change *is* stored on this machine, and names the retry
(`--sync`). A repository with no remote is silent: that is a supported setup.

## Exit Codes

- `0` - The command did what it was asked to do
- `1` - The command errored

Findings are not errors. `status` exits 0 whenever it produced its report, even
when there is plenty to report, and the storage warning on stderr never changes
the exit code of a command that succeeded. `status --strict` is the single
opt-in exception, for CI that wants findings to fail the job: it prints the
whole report first (JSON stays parseable) and then exits 1. What *is* an error is a commit the
command was asked to make (`--commit`, `--sync` or `auto_commit`) that could not
be made: the change is stored locally, the branch does not have it, and the
command says so instead of warning and exiting 0. The other half of the rule is
that a failed *push* is only a warning: the commit it was asked for did land, so
`--commit --sync` still exits 0 and reports the push on stderr.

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

See [DESIGN.md](DESIGN.md) for technical details. Tests, coverage per layer
(unit, integration, e2e) and the coverage floor are in [TESTING.md](TESTING.md#coverage);
`make test-cover` measures them and `make cover-check` enforces the floor.


## Versioning & Releases

Dingles uses conventional commits and a per-version workflow:

- Every commit subject follows `<type>[(scope)][!]: description` — `feat:` bumps
  the minor version, `fix:` the patch, `!` marks a major (breaking) bump, and
  every other type bumps the patch version. `scripts/hooks/commit-msg`
  rejects subjects it cannot classify, so nothing has to be guessed later
  (install once per clone: `scripts/install-hooks.sh`).
- `scripts/publish.sh` ships everything pending in one convergent run: it
  audits the repo, cuts a **local** candidate (`## vX.Y.Z` section in
  [CHANGELOG.md](CHANGELOG.md), release commit, annotated tag), gates and
  cross-builds it in a throwaway worktree at that exact commit, records an
  expected-artifact manifest, pushes `main` and the tag atomically and re-reads
  both, creates or reconciles the Codeberg release, verifies or uploads every
  asset by content, and publishes `dingles-manifest.json` last — thirteen assets
  in total. Re-running it continues where it stopped, resumes a local candidate,
  completes a partly published release, and never publishes twice.
- `--plan` previews (exit 2 when part of the plan is unknown), `--check` reports
  pending work with a documented 0/1/2 status, `--repair` fixes drift such as a
  release commit whose tag is missing or a release missing assets, and
  `--retrofit` records the manifest for a release published before manifests
  existed — from the bytes actually on the forge, never from a rebuild.
- Published tags and assets are immutable: a mismatch is reported as drift, never
  force-pushed, moved or overwritten.
- The lower-level `scripts/bump.sh` (cut only) and `scripts/release.sh vX.Y.Z`
  (publish an already-pushed tag) still exist when you want to stop halfway.

See [RELEASING.md](RELEASING.md) for the full process.

## License

MIT
