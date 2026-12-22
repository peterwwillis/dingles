# Design Document

## Goals

1. **Simplicity**: Minimal dependencies, pure Go implementation, no database server required
2. **Git Integration**: Issues stored as JSON files that can be committed, pushed, and pulled
3. **AI-Friendly**: Machine-readable output (JSON), easy to script and automate
4. **Dependency Tracking**: Issues can depend on other issues, with cycle detection
5. **Team-Ready**: Git hooks for sync, branch merging for collaboration

## Storage Modes

Dingles supports two storage modes. They share the same `.dingles/` directory
but differ in where issue data lives in git.

### Shared Structure

```
.dingles/
├── config.json    # Documented, editable configuration (created by init)
├── issues/        # Issue storage working copy (branch mode)
├── state.json     # Storage-branch sync state (branch mode, gitignored)
├── events.jsonl   # Issue event log (current mode)
└── hooks/         # Git hook scripts
```

### Current Mode (`storage_mode: "current"`, default)

**Storage**: `.dingles/events.jsonl` — an append-only event log where each line
is a JSON event, committed to the same branch as the code.

```
Repository:
  main branch:      code files... + .dingles/events.jsonl
  feature branch:   code files... + .dingles/events.jsonl
```

**Advantages**: full audit trail, issues tied to code history, one branch to
push, no branch bookkeeping.

### Branch Mode (`storage_mode: "branch"`)

**Storage**: one JSON file per issue, stored on a dedicated branch
(`issues_branch`, default `issues`).

```
Repository:
  main branch:      code files...                (no issue files)
  feature branch:   code files...                (no issue files)
  issues branch:    .dingles/issues/*.json       (issues-only history)
```

How it works:

- `init` creates the storage branch as an **issues-only (orphan) branch**, so it
  never inherits a copy of the code, and adds `.dingles/issues/` plus
  `.dingles/state.json` to `.gitignore`.
- `.dingles/issues/` is a **working copy** of that branch. Reads and writes stay
  plain file operations.
- Before each command, `refresh` syncs the working copy with the branch:
  - **hydration** — a fresh clone (or a machine that never synced) gets every
    issue file from the branch. No `git checkout` is involved: the branch is
    read with `git ls-tree`/`git cat-file`, so HEAD, the index and the working
    tree of your code branch are untouched.
  - **change detection** — `.dingles/state.json` records the storage-branch
    commit the working copy was last synced with. Files that still match it were
    not touched locally, so branch updates (including deletions made by
    `compact`) are applied to them. Files that *differ* hold uncommitted local
    work — an edit or a deletion — and are kept. A command never silently
    discards issue work.
- `refresh` protects local *edits*; `--commit` protects *deletions*. A missing
  file cannot say whether it was cleaned up or deliberately deleted, so before
  writing a tree the commit restores every branch issue the working copy does
  not have — unless `state.json` records that removal in `removed_paths`, which
  `delete` and `compact` write at the moment they apply. Without that ledger a
  working copy that lost files (a restored backup, a partially hydrated clone, a
  wiped cache) published its absence and deleted those tickets from the branch.
  Restores are reported through the usual finding channel, so a commit that had
  to repair can never look like a clean one. `doctor --fix` performs the same
  repair, in the one safe form: the files it writes back are the union of the
  branch with what is on disk, minus the ledger. A lost file, a local edit and a
  deliberate delete look identical on disk (each is simply not there) and differ
  only in what this working copy did, so the ledger decides which one it is —
  everything else is taken from the branch, and nothing the working copy still
  has is overwritten.
- A commit says what it did, and keeps what it shrinks. The tree it wrote is
  compared with the tree it replaced, and the message gains
  `issue files: added N, removed M` — the incident's fatal commit said
  `create issue ding-da756679` while deleting 92 tickets, so the counts are the
  only part of the history that describes a removal. When `M > 0` the replaced
  tip is kept as `refs/dingles/backup/<branch>-<timestamp>` before the branch
  moves, so a removal outlives a push. Those refs are never pruned automatically:
  an automatic cleanup would have discarded the incident's only surviving copy
  one commit after the damage, and a ref is cheap next to that.
- Branch mode keeps a command log (`internal/audit`) at
  `$(git rev-parse --git-dir)/dingles-audit.jsonl`, one JSON line per store
  write (time, argv, directory, pid, build, event, detail). Every write is
  logged: `write` (ticket file written), `remove`, `commit`, `refresh`,
  `merge`, `repair`. It lives in the git
  directory because the thing it explains — the issue cache — is the thing a
  `git clean -xdf` deletes; a log inside the artifact it describes would be
  worthless in exactly the incident it exists for. It records commands, not
  ticket content, and a failure to write it never fails the command. Setting
  `disable_audit_log: true` turns it off (ADR 38).
- `--commit` / `auto_commit` writes the working copy to the storage branch with
  git plumbing: a throwaway index (`GIT_INDEX_FILE`), `git write-tree`,
  `git commit-tree` and `git update-ref`. The branch is never checked out, so
  committing issues cannot disturb the code branch's index or working tree.
- `--sync` / `auto_push` pushes `refs/heads/<issues_branch>` to the remote
  `Git.ResolveRemote` picks: `branch.<issues_branch>.pushRemote`, then
  `branch.<issues_branch>.remote` (unless it is `.`), then
  `remote.pushDefault`, then the repository's only remote, then `origin`. A
  repository with no remote is a supported local-only setup and every remote
  call is a silent no-op there. With several remotes and none of those keys set,
  the layout is *ambiguous*: the remote operation fails with the `git config`
  command that fixes it rather than guessing a destination. The push path
  fetches and fast-forwards the storage branch first (skipped when the command
  already fetched), and `dingles sync` fetches before its commit, so a commit
  made by a clone that is behind the remote still lands on the current tip
  (ADR 0040).
- `auto_fetch` fetches the storage branch from that same remote into its
  remote-tracking ref and fast-forwards the local ref when that is safe (a
  diverged local branch is left alone, never discarded). It runs only before a
  command that changes tickets (`create`, `update`/`edit`, `close`, `open`,
  `assign`, `unassign`, `claim`, `dep add|remove`, `delete`, `compact`,
  `merge`): reads and local repairs never touch the network, and `dingles
  fetch` is the explicit way to refresh on demand (ADR 0040). `Git.FetchResult`
  keeps "no remote", "the remote has no such branch yet" and "fetched"
  distinguishable, because collapsing them is what made a misconfigured remote
  look like nothing to do. The fetch itself is the existence check: an absent
  branch is the fetch's own "couldn't find remote ref" failure, not a second
  `ls-remote` round trip.
- Local first is the invariant: the commit to the storage branch happens (and
  succeeds) before any remote work and independently of it. A failed push or
  fetch is reported once, says the issue change *is* stored locally, and never
  fails the command; only an explicit `--sync` reports the failure as an error.
- Reads compare content addresses and fetch content only to write (ADR 0037).
  `git ls-tree` gives every issue file with the SHA of its content, so
  `refresh` does nothing when the branch tip equals `state.json`'s
  `synced_tip` (unless the working copy is fresh), `applySnapshot` and
  `restoreMissingFromBranch` fetch only the blobs they write, and the
  missing-file and pending-change checks compare paths and hashes instead of
  streaming every blob. A per-process memo of trees is keyed by commit SHA,
  never by a mutable ref name.
- A local parsed index of the tickets at one commit is cached in the git common
  directory, `$(git common dir)/dingles/index/<commit>.json`, shared by all
  worktrees and outside the working copy. Every read validates it (schema
  version, commit, entry paths against `ls-tree`): any mismatch is a miss that
  rebuilds from git and overwrites atomically, never an error. The view overlays
  local working-copy files by hash, is shared by `ListIssues` and `Health` for
  one process and is cleared by any write, and no write path reads the index —
  `Commit` still builds its tree from the working copy with the same guards.
  See ADR 0037.

**Advantages**: the working branch stays clean, issue history is separate from
code history, clones hydrate automatically, and local-only work never touches
the network.

### Mode Comparison

| Aspect | Current mode | Branch mode |
|--------|--------------|-------------|
| Storage | `.dingles/events.jsonl` | `.dingles/issues/*.json` (working copy) |
| Format | Append-only event log | Current-state snapshots |
| Git home | Same branch as code | Dedicated `issues_branch` |
| Working branch | Contains the event log | Contains no issue files |
| History | Full event audit trail | Separate branch history |
| Merge | Git line-based | Hash-based deduplication (`dingles merge`) |
| Across modes | `dingles merge` imports the other layout's tickets | Same, in the other direction |
| Network | Only with `--sync` / `auto_push` / `auto_fetch` / `dingles fetch` | Same |
| Use case | Issues tied to code history | Clean code/issues separation |

### Configuration

`init` writes `.dingles/config.json` from the `types.Config` schema. The file is
both the live configuration and its own documentation: a `_documentation`
object explains each option and the alternatives, and the file stays valid
JSON.

```json
{
  "_documentation": { "schema_version": "...", "storage_mode": "...", "issues_branch": "...", "auto_commit": "...", "auto_fetch": "...", "auto_push": "...", "disable_audit_log": "...", "fail_on_newer_schema": "..." },
  "schema_version": 2,
  "storage_mode": "current",
  "issues_branch": "issues",
  "auto_commit": false,
  "auto_fetch": false,
  "auto_push": false,
  "disable_audit_log": false,
  "fail_on_newer_schema": false
}
```

| Option | Default | Meaning |
|--------|---------|---------|
| `schema_version` | `2` | Format version of the file. Absent or lower predates this build; higher was written by a newer one. Compared three ways by `Config.SchemaPosition`, so `NeedsRewrite` (older) and `SchemaAhead` (newer) can never be confused. No command rewrites an existing file |
| `storage_mode` | `current` | `current` or `branch` |
| `issues_branch` | `issues` | Branch used in branch mode (any name) |
| `auto_commit` | `false` (`true` on a brand-new branch-mode repository) | Commit after every mutating command. Branch mode defaults to committing because the issue files there are a gitignored cache; current mode defaults to leaving them to the working-tree commit the user already makes |
| `auto_fetch` | `false` | Fetch + refresh before each command that changes a ticket (reads and local repairs never fetch; `dingles fetch` refreshes on demand) |
| `auto_push` | `false` | Push after committing |
| `disable_audit_log` | `false` | `true` turns off the branch-mode command log (`dingles-audit.jsonl`); ticket storage is unaffected |
| `fail_on_newer_schema` | `false` | `true` makes a `schema_version` newer than this build a fatal error instead of a warning |

Pre-2.1 config files (`"mode"`, `"auto_sync"`) are decoded by
`Config.UnmarshalJSON`: `mode` maps onto `storage_mode` (`jsonl` → `current`) and
`auto_sync: true` onto `auto_commit` (never onto `auto_push` — an upgrade must
not start pushing).

`init` writes `config.json` only when it is absent, and `--mode` writes exactly
one key: `types.UpdateConfigJSON` sets it in the parsed document and writes it
back, so options this build does not know are preserved.

`dingles doctor --upgrade` is the one command that migrates an existing file, and
`types.UpgradeConfigJSON` defines it as an **additive** rewrite: missing
documented keys are added at their effective values, `mode`/`auto_sync` are
dropped after mapping, `_documentation` is refreshed, and every existing value and
unknown key is preserved. Without `--fix` it only prints the plan; with `--fix` it
keeps the previous file as `config.json.bak`. A file whose `schema_version` is
ahead is refused rather than downgraded. Nothing rewrites a config *implicitly*:
`--fix` alone never does, which is what `CONFIG_REPAIRS.md` guarantees.

### Why Two Modes?

- **Current mode**: issues share the code's commit history and there is only one
  branch to push.
- **Branch mode**: clean separation between code and issue tracking, including a
  working branch that never mentions issues.

The default is `current` because it needs no git plumbing and keeps issue data
next to the work it describes; isolation is one `dingles init --mode branch`
away.

### Sync Behavior

Nothing is committed or pushed unless asked:

- `--commit` commits issue changes now.
- `--sync` commits and pushes.
- `auto_commit` / `auto_push` in the config do the same without the flag.
- `dingles fetch` fetches issue changes from the remote and updates the local
  issue files; read-only commands never touch the network (ADR 0040).
- In branch mode the commit target is the storage branch; in current mode it is
  the working branch, so `--sync` pushes the branch the code lives on.

A warning is printed whenever issue changes are still local.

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

In current mode, each change is appended to `.dingles/events.jsonl` as an event:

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
- **blocked**: Issue cannot proceed right now
- **closed**: Issue is complete

State is a plain field with no one-way doors: every transition is allowed and
goes through a single write path.

- `claim` sets `in_progress` (and the assignee)
- `close` sets `closed` with a reason
- `dingles update --status <open|in_progress|blocked|closed>` sets any status,
  which covers `closed -> open` (reopen), `in_progress -> open` (back to the
  backlog), `open -> blocked`, and everything in between. `blocked` carries no
  metadata of its own and is never listed by `ready`

The write path keeps close metadata consistent with the lifecycle: entering
`closed` stamps `closed_at` and records `closed_reason`, and every transition
out of `closed` clears both. Closed is a state, not a lock: a non-status edit of
a closed issue is an ordinary edit that needs no `--force` and leaves the status
and close metadata alone. The record of finished work must not be destroyed to
annotate it.

`blocked` is a fifth lifecycle state (decision 39): `list` and `tree` show
blocked tickets by default (they are not closed; `tree` marks them `!`), and
`stats` reports total, open, in progress, blocked and closed.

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
- Appending events to `.dingles/events.jsonl` (current mode)
- Hydrating from and committing to the storage branch (branch mode)
- Reading branch-mode tickets through the commit-keyed local index, with local
  working-copy edits overlaid fresh (ADR 0037)
- Detecting circular dependencies
- Compacting closed issues
- Merging issues from other branches

Two implementations:
- `JSONLStore`: event log on the working branch (current mode)
- `BranchStore`: issue files, storage-branch hydration and commits (branch mode)

Both take a `*git.Git` (nil disables git integration for tests) and expose
`Commit`, `Push` and `HasPendingChanges` so the CLI can honour `--commit`,
`--sync` and the `auto_*` config options uniformly.

### Git (`internal/git`)

The git layer provides:
- Finding the repository root and reading branch state
- Committing changes with a message
- Checking for uncommitted changes (`PendingPaths`)
- Remote detection and the current branch name
- Storage-branch plumbing: `SnapshotBranch` (read a branch's files without
  checking it out), `CommitToBranch` (commit through a temporary index),
  `CreateOrphanBranch`, `FetchBranch`, `FastForwardBranch`, `PushBranch`
- Content-address helpers (ADR 0037): `TreeOf` (path → blob SHA from
  `ls-tree`), lazy `Blobs`, `HashFiles` via `git hash-object`, `CommonDir` from
  `git rev-parse --path-format=absolute --git-common-dir`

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

- **pre-commit**: nothing to flush — issue storage commits happen through the CLI
- **pre-push**: in current mode, blocks the push while `.dingles/events.jsonl` has uncommitted changes
- **post-merge**: nothing to do — the next command refreshes the issue working copy

Hooks can be installed locally (the directory `git rev-parse --git-path hooks`
reports, normally `.git/hooks/`) or shared (`.dingles-hooks/` with `core.hooksPath`).

## Storage Invariants And Health

Branch mode rests on one invariant: **`.dingles/issues/` is a cache of the
storage branch, not data of its own.** Everything else follows from it — the
working copy is ignored by git, never committed to a code branch, and refreshed
from the branch when its tip moved (content addressed, ADR 0037).

Sixteen conditions can break that invariant, and they can do it silently: one real
repository ran for months with branch mode active, the storage branch correct,
and 115 issue files committed to code branches with nothing in `.gitignore` to
stop the next `git add -A`. The CLI said nothing, because nothing checked.

So the store owns one detector, `Health()`, and the three ways findings surface
are renderers over it: the per-command warning, `dingles status`, and
`dingles doctor`. They cannot disagree about what is wrong, because there is
only one answer.

| Code | Severity | Meaning |
|------|----------|---------|
| `tracked-issue-cache` | warning | `.dingles/issues` or `.dingles/state.json` tracked on the working branch |
| `missing-ignore-entries` | warning | no ignore rule covers the working copy, so `git add -A` stages it |
| `legacy-config` | warning | `config.json` predates `schema_version: 2` |
| `schema-ahead` | warning | `config.json` was written by a newer dingles: this build may ignore options it does not know, and must never rewrite the file |
| `missing-storage-branch` | warning | branch mode configured, storage branch absent: any issues exist only locally |
| `stray-event-log` | warning | `events.jsonl` present in branch mode, left over from current mode |
| `other-mode-tickets` | warning | tickets exist in the other storage layout (`.dingles/events.jsonl` in branch mode, `.dingles/issues/` in current mode) that this store does not have; `doctor --fix` moves them across |
| `storage-branch-has-code` | info | the storage branch tip still carries non-issue files (a pre-2.1 branch); the next commit trims it |
| `pending-issue-changes` | info | the working copy has changes not on the storage branch. In branch mode these exist only in the gitignored cache; `dingles sync` or `dingles doctor --fix` commits them |
| `incomplete-issue-working-copy` | warning | the working copy is missing issue files the storage branch still has; the next `--commit` restores them instead of deleting those tickets, and `doctor --fix` rebuilds them |
| `remote-divergence` | info | the storage branch is ahead of or behind its remote-tracking ref on the resolved remote |
| `legacy-auto-sync` | warning | `config.json` sets the pre-2.1 `auto_sync: true`, which this build maps onto `auto_commit` only: the key promised a push and nothing pushes |
| `dangling-dependency` | warning | an issue depends on an ID that does not exist (or on itself), so it can never be ready; the fix is a runnable `dingles dep remove` |
| `unknown-parent` | warning | an issue names a parent that does not exist, so it never appears under a tree root; `--fix` clears the pointer |
| `corrupt-issue-data` | warning | the store could not read something back (unparseable issue file, unknown event type, hash mismatch): every listing is silently missing it, and **no repair touches it** — dingles will not guess what it said |
| `missing-git-identity` | warning | git has no `user.name`/`user.email`, so a commit dingles is about to make would fail |

Each finding also carries the explanation a reader needs to act: `Meaning` (what
was observed, in user terms), `Consequence` (what it costs while it is true),
`Expected` (this is a normal consequence of the current configuration, not a
fault), `CausedBy` (the config key/value responsible), `Actions` (copy-pasteable
remedies, one-off and permanent) and `DocsRef`. They live in one table keyed by
code (`internal/store/findingmeta.go`), so a code cannot exist without them: a
missing entry fails a unit test. `Expected` is what stops a documented default —
`auto_push: false`, `allow_dangling_refs: true` — from reading like an error.

`dingles status --format json` publishes every one of those fields per finding:

```json
{
  "code": "remote-divergence",
  "severity": "info",
  "message": "storage branch \"issues\" is 37 ahead and 0 behind its remote",
  "meaning": "37 ticket changes exist only on this machine; the remote does not have them",
  "consequence": "teammates cannot see changes you have not pushed, and you cannot see changes you have not fetched",
  "expected": true,
  "caused_by": "auto_push: false",
  "actions": [
    {"label": "commit and push the storage branch", "command": "dingles sync", "scope": "one-off"},
    {"label": "push automatically after every commit", "config_edit": "auto_push: true", "scope": "permanent"}
  ],
  "docs_ref": "DESIGN.md"
}
```

Severity decides who says what. The per-command warning prints the **warnings**
once per process on stderr, one line each, ending with "see `dingles status`",
and never changes the exit code; `status` prints every finding, with
meaning/consequence/actions, and exits successfully whenever it produced the
report; `doctor` repairs.

`doctor --fix` never prints "Nothing to repair." above a non-empty `Remaining:`
list: a pass with no automatic repairs says "No automatic repair available."
instead, and `Remaining:` summarises how many findings need a decision and how
many are expected for this configuration.

### Repairs

`doctor --fix` performs the repairs that touch only the index, `.gitignore` and
files dingles owns:

- append the ignore entries, then untrack the cache (`git rm -r --cached`); the
  files stay on disk because they *are* the cache
- remove a leftover `events.jsonl`, untracking it first when git tracks it
- clear the unresolvable references behind `dangling-dependency` and
  `unknown-parent`, naming each edge it drops
- restore the issue files the working copy lost, minus the ones it removed on
  purpose, and report how many

Findings it declines are as deliberate as the ones it performs:
`corrupt-issue-data` names a file and says *repair it by hand*, because a repair
that rewrote unparseable data would be inventing content; the command still
exits 0, since a report is not a failure. `status --strict` is the exit-code
door for CI.

The `incomplete-issue-working-copy` repair is the one that has to be careful
rather than declined, because the files it must tell apart are identical on
disk: a file the working copy lost, one it edited and one it deleted on purpose
are all simply absent or different. What distinguishes them is not the disk but
the record of what this working copy did, so the repair restores the branch
files nothing accounts for and leaves everything else alone — a removed file
stays removed (the ledger says so, and the delete still propagates) and a file
that is still there is never rewritten (it may hold uncommitted work). Restoring
what is unaccounted for is safe in the only direction that matters: the branch
is the complete copy, and the working copy is a cache of it.

`status` and `doctor` also describe what the cache is not: every branch-mode run
ends with a note that `.dingles/issues` is gitignored, that `git clean -xdf`
deletes it and that afterwards only the branch can say what was there. Nothing
else in the tool would have told the incident's user that the routine cleanup
they ran was a backup deletion.

`config.json` is **not** in that list. Both config findings — `legacy-config`
and `schema-ahead` — are reported and declined: a repair that regenerated the
file would drop every key this build does not know, and for a newer file it would
also downgrade the declared version. `CONFIG_REPAIRS.md` records the specific
config problems with specific safe responses; `--mode` (in `init`) is the only
write, and it changes one key.

`doctor --fix --fix-branches` adds the ref surgery, behind an explicit flag
because a moved ref is shared with every clone that fetches it:

- create a missing storage branch by committing the working copy to it, as an empty parentless commit when there are no issues yet (ADR 42)
- trim a storage branch that still carries code, with a normal commit on top of
  the old tip — history is preserved — and the old tip saved as
  `refs/dingles/backup/<branch>-<timestamp>`

`doctor` never pushes. Sharing issues stays an explicit `--sync` / `auto_push`
decision; a health check that moves a remote ref is not a health check.

Both `status` and `doctor` are read-only when they are not repairing, by
construction: they use git queries only (`ls-files`, `check-ignore`, `ls-tree`,
`rev-list`) and never refresh, commit or write, so running `status` from an agent
loop is a handful of git calls.

## Workflow

### Basic Workflow

1. **Initialize**: `dingles init` creates `.dingles/` directory with config, issues dir, and hooks
2. **Create Issues**: `dingles create "Task name"`
3. **Work**: Use `dingles ready` to find issues with no blockers
4. **Claim**: `dingles claim <id>` to assign and mark in-progress
5. **Complete**: `dingles close <id> --reason "Fixed"` (reopen later with `dingles update --status open <id>`)
6. **Sync**: `git push` to sync code (current mode includes the issue log), or
   use `--commit` / `--sync` to have dingles commit its issue storage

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
6. Use `dingles merge [branch]` to consolidate tickets from the other storage
   layout, or from a feature branch's `.dingles` tree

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
- Pushing code while the current-mode event log is uncommitted
- Stale local issues: branch-mode refreshes happen on every command

## Design Decisions

### Why JSON Files Over SQLite?

SQLite (used by beads) requires CGO and a separate binary. JSON files:
- Work anywhere git works
- Are human-readable
- Merge cleanly (especially in branch mode)
- Require no external dependencies
- Can be edited directly if needed

### Why Events in Current Mode?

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
- Solo developers may prefer current mode (one branch, one push)
- Teams may want clean separation via branch mode
- Some want automatic commit/fetch/push, others prefer manual control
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
