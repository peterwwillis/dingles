# Testing Plan for Dingles

## Philosophy

Every field, command, flag, storage mode, and edge case of Dingles must be verifiable in isolation. Tests must not pollute the host machine; they run inside a multi-stage Docker container.

## Test Architecture

Three layers:

| Layer | Scope | Tooling |
|-------|-------|---------|
| **Unit** | Functions, methods, and pure logic (types, store internals, git helpers) | `go test` with temporary directories |
| **Integration** | Store + real git repositories + CLI methods (no shell) | `go test` with programmatic git setup |
| **E2E** | Compiled binary invoked as a subprocess, real git remotes, shell-like workflows | `go test` with `os/exec` inside Docker |

## Docker Environment

Tests run in one image, pinned in `scripts/docker/test.Dockerfile`:

- base `golang:1.24-alpine` **by digest**, with `bash`, `git`, `python3` and `zip`
  pinned by version;
- built once, reused by every run (no package installs at test time);
- `scripts/docker-run` is the single entry point: it copies the tree with
  `.git` excluded onto a read-only mount, so the workspace is input, never scratch
  space;
- `OUT_DIR` mounts a writable `/out` for artifacts (coverage profiles, the
  instrumented e2e counters).

The repository's own `Dockerfile` (the published image) is a separate multi-stage
build and is not the test environment.

All git repos, remotes and `.dingles` directories are created inside `t.TempDir()`
or `mktemp -d` equivalents during test execution.

## Coverage

Coverage is measured per layer and merged, because the three layers cannot be
compared otherwise:

| Layer | Command | How it is measured |
|-------|---------|--------------------|
| Unit | `make test-cover-unit` | `go test -coverprofile` inside the git-enabled container, with `-coverpkg=./internal/...,./cmd/...` so a test in one package is credited to the package it exercises |
| Integration | `make test-cover-integration` | Same container, `./integration/...` only, same `-coverpkg` |
| E2E | `make test-cover-e2e` | `DINGLES_E2E_COVERAGE=1` builds the CLI with `-cover -coverpkg=...`; the subprocesses write counters to `GOCOVERDIR`, and `go tool covdata textfmt` turns them into a profile |
| All | `make test-cover` | The three profiles merged by `tools/covermerge` into `coverage.out`, plus `coverage.html` and a printed total |
| Floor | `make cover-check` | Unit coverage of `internal/...` against `COVERAGE_FLOOR` (default 70%) |

Measured 2026-11-23 on this repository (`go 1.24`, `golang:1.24-alpine`):

| Layer | `internal/...` | `cmd/dingles` |
|-------|----------------|---------------|
| unit | 77.6% | 7.6% (pure wiring helpers only) |
| integration | 23.3% | — |
| e2e | 74.1% | 80.5% |
| **merged** | **84.5%** | **80.9%** |

Merged total for the whole module: **83.2%** of 4,231 statements.

What the numbers do **not** mean:

- A subprocess suite reads 0% until it is instrumented. Before `make
test-cover-e2e` existed, every e2e test built its own binary and exec'd it, so
  the entire CLI was reported as 0.0% no matter what the suite exercised. That
  was a measurement bug, not missing tests.
- The e2e layer reaches 80.5% of `cmd/dingles` because the wiring there is
  exercised by real CLI invocations. The in-package tests in
  `cmd/dingles/main_test.go` cover the pure helpers (argument splitting, alias
  rewriting, the editor form contract, generated documentation) that a
  subprocess test can only observe indirectly. `main()` and the command bodies
  are deliberately e2e-only: there is nothing in them a unit test would pin down
  that an end-to-end run does not.
- Integration coverage of `internal/...` looks low because that layer only
  drives the store through a few entry points; the number is not a quality
  signal by itself.
- Coverage says a line ran, not that its result was checked. Every claim in the
  Coverage Matrix above is backed by an assertion, and that is what the gate
  protects.

The floor exists so a change that quietly stops testing `internal/` fails
visibly. It is deliberately below the current number (77.6% against a 70%
floor): it catches a real regression without failing on noise. Raise it when the
number has been stable, and never lower it to make a change pass.

## Coverage Matrix

### Issue Fields

Every field of an issue must be tested for creation, display, update, and persistence in **both** branch and JSONL modes.

| Field | Create | View (table/json) | Update | Persist |
|-------|--------|-------------------|--------|---------|
| `id` | Generated `ding-` prefix + 8 hex chars | Displayed | Immutable | Correct in file/events |
| `title` | Positional arg, `--edit` | Displayed in list/show | `--edit`, direct arg | Correct after update |
| `description` | `--description`, `--from-file`, `--edit` | Displayed in `show` | `--description`, `--from-file`, `--edit` | Correct after update |
| `type` | `--type` (`task`/`bug`/`epic`) | Displayed in list/show | Must be updatable | Correct after update |
| `priority` | `--priority` (0-4) | Displayed | Must be updatable | Correct after update |
| `status` | Defaults to `open` | Displayed | `claim`, `close`, `update --status` | Correct after state change |
| `assignee` | `--assignee` | Displayed | `--assignee` | Correct after update |
| `parent` | `--parent` | Displayed in `show` | Must be updatable | Correct after update |
| `depends_on` | `--depends-on` | Displayed in `show`/`tree` | `dep add/remove`, `--depends-on` | Correct after update |
| `tags` | `--tags` | Displayed | `--tags` (empty value clears), `--edit` (emptying the section clears) | Correct after update |
| `comments` | `--comment`, `--comment-file`, `--from-file` (`claim`) | Displayed in `show` | `--comment`, `--comment-file` | Correct after comment add |
| `created_at` | Auto-set to UTC | Displayed | Immutable | Correct in file/events |
| `updated_at` | Auto-set to UTC | Displayed | Updated on every mutation | Correct after update |
| `closed_at` | Set by `close` | Displayed | Set via `close`/`update --status closed`, cleared on any transition out of `closed` | Correct after close |
| `closed_reason` | `--reason` on `close`/`update` | Displayed | Set via `close`/`update --status closed --reason`; re-closing rewrites it only when the reason differs; cleared on reopen | Correct after close |
| `version` | Starts at `1` | Internal | Incremented on every mutation | Correct after update |
| `hash` | SHA-256 of deterministic fields | Internal | Recalculated on every mutation | Correct after update |

### Commands & Flags

| Command | Flags to Test | Output Formats | Sync Flags |
|---------|---------------|----------------|------------|
| `init` | `--mode` (`current`/`branch`/`jsonl` alias), `--agents` | Text | N/A |
| `create` | `--description`, `--from-file`, `--type`, `--priority`, `--assignee`, `--parent`, `--depends-on`, `--tags`, `--edit`, `--commit`, `--sync`, `--force` | N/A | `--commit`, `--sync` |
| `list` | `--status`, `--type`, `--all`, `--format` | `table`, `json` | N/A |
| `show` | `--format` | `table`, `json` | N/A |
| `update` | `--title`, `--description`, `--from-file`, `--assignee`, `--priority`, `--type`, `--parent`, `--depends-on`, `--tags`, `--clear-description`, `--clear-parent`, `--clear-depends-on`, `--status`, `--reason`, `--comment`, `--comment-file`, `--author`, `--edit`, `--if-unassigned`, `--expect-version`, `--commit`, `--sync`, `--force` | N/A | `--commit`, `--sync` |
| `close` | every `update` flag, plus `--reason`; a contradicting `--status` is refused | N/A | `--commit`, `--sync` |
| `open` | every `update` flag; a contradicting `--status` is refused | N/A | `--commit`, `--sync` |
| `assign` | `--none`, `--if-unassigned`, `--expect-version`, `--commit`, `--sync`, `--force`; positionals are `<id> [user]` | N/A | `--commit`, `--sync` |
| `unassign` | every `assign` flag (alias of `assign --none`) | N/A | `--commit`, `--sync` |
| `claim` | `--assignee`, `--comment`, `--comment-file`, `--from-file`, `--author`, `--if-unassigned`, `--expect-version`, `--commit`, `--sync`, `--force` | N/A | `--commit`, `--sync` |
| `ready` | `--format`, `--quiet`, `--assignee` | `table`, `json` | N/A |
| `stats` | None | Text | N/A |
| `dep add` | `--commit`, `--sync` | N/A | `--commit`, `--sync` |
| `dep remove` | `--commit`, `--sync` | N/A | `--commit`, `--sync` |
| `tree` | `--all` | Text | N/A |
| `delete` | `--update-deps`, `--allow-dangling-refs`, `--allow-orphans`, `--if-unassigned`, `--expect-version`, `--commit`, `--sync`, `--force` | N/A | `--commit` |
| `compact` | `--dry-run`, `--update-deps`, `--allow-dangling-refs`, `--allow-orphans`, `--commit`, `--quiet` | Text | `--commit` |
| `merge` | `[source-branch]`, `--dry-run`, `--commit` | Text | `--commit` |
| `hooks` | `--shared` | Text | N/A |

**Ownership is not a transition** (`e2e/assign_test.go`): `assign <id>` gives the
ticket to `$USER`, `assign <id> <user>` to that user, `--none`/`unassign` leaves
it held by nobody, and none of them moves the status — assigning a closed ticket
keeps it closed, and unassigning an `in_progress` ticket keeps it in progress.
The identity that has to pass the guard is the *caller's*, not the target's: the
holder may hand its ticket to somebody else, while taking a foreign ticket still
needs `--force`. `--none` together with a user, and a wrong positional count, are
usage errors.

**Clearing a list field** (`e2e/tags_test.go`): `--tags ""` reaches the store
and clears, while an `update` that never mentions `--tags` leaves the list
alone — the flag's *presence* is the signal, not its value. The `--edit` form
carries the same information: emptying the tags section clears it, and a saved
but untouched form is still a no-op rather than an empty version bump.

### Storage Modes

- **Current Mode (default)**
  - `.dingles/events.jsonl` append-only log.
  - `config.json` with `storage_mode: current`.
  - Events for `create`, `update`, `delete`.
  - State reconstructed by replaying events.
  - `Compact()` rewrites file with only open issues as `create` events.
  - `--commit` commits `.dingles/`; `--sync` commits and pushes the *working*
    branch (never an `issues` branch).

- **Branch Mode (`init --mode branch`)**
  - `.dingles/issues/` directory structure (`<hash1>/<hash2>/<id>.json`), a
    working copy of the storage branch.
  - `config.json` with `storage_mode: branch`, `issues_branch: issues`.
  - `issues` branch created as an issues-only (orphan) branch on `init`; the
    branch is never checked out.
  - `.dingles/issues/` and `.dingles/state.json` are gitignored, so the working
    branch stays clean.
  - Hydration: a working copy without an `issues/` directory (fresh clone) is
    populated from `refs/heads/<issues_branch>`, falling back to
    `refs/remotes/origin/<issues_branch>` with no network access.
  - Local work is never discarded: files that differ from the recorded sync
    state (`.dingles/state.json`) — including local deletions — are preserved.
  - A commit never propagates the *absence* of an issue. Branch files missing
    from the working copy are restored before the tree is written, unless
    `state.json` records the removal in `removed_paths` (written by `delete` and
    `compact`). `TestCommitRestoresIssuesLostFromWorkingCopy`
    (`internal/store/branch_git_test.go`) deletes files behind dingles' back and
    asserts the branch keeps them plus an `incomplete-issue-working-copy`
    finding, while `TestBranchStoreRefreshKeepsLocalDeletion` guards the opposite
    direction (a local deletion is still preserved, not re-hydrated).
  - `--commit` commits to the storage branch via a temporary index; the working
    branch's HEAD, index and working tree are untouched.
  - A commit reports what it did, and keeps what it shrank. `describeCommit`
    appends `issue files: added N, removed M` to every message (the incident's
    commit said `create issue ...` while deleting 92 tickets), and a commit that
    removes files writes `refs/dingles/backup/<branch>-<timestamp>` at the tip it
    replaced first, refusing the removal if it cannot. Covered by
    `TestCommitMessageNamesTheIssueDelta` and `TestCommitKeepsTheTipItShrinks`
    (`internal/store/branch_commit_guardrails_test.go`), which also assert that an
    add-only commit leaves no backup ref, and end to end by
    `TestDinglesE2E_CommitRecordsDeltaAndKeepsBackup` (`e2e/health_test.go`).
  - `doctor --fix` rebuilds an incomplete working copy, and only rebuilds what is
    unaccounted for: a lost file is restored, a local edit is not overwritten, and
    a file the ledger records as deliberately removed stays removed (its ledger
    entry included, so the next commit still propagates the delete).
    `TestRepairRestoresIncompleteWorkingCopy`
    (`internal/store/repair_incomplete_test.go`) stages all three cases in one
    working copy, and `TestDinglesE2E_DoctorFixRestoresIncompleteWorkingCopy`
    covers the status finding, the repair, and the finding disappearing.
  - Branch mode keeps an audit log in the git directory, one JSON line per store
    write: `TestBranchStoreKeepsAnAuditLog` asserts the log lives outside the
    issue working copy (so `git clean -xdf` cannot take it) and that its entries
    carry who/when/where plus the commit counts and backup ref.
  - `status` and `doctor` end with a note that the issue working copy is a
    gitignored cache and not a backup.
  - `--sync`/`auto_push` pushes `refs/heads/<issues_branch>`.
  - `auto_fetch` fetches and fast-forwards the storage branch first; a diverged
    local branch is left alone.
  - `MergeFromBranch` with hash-based deduplication (`--dry-run` and real).
  - `Compact()` removes closed issue files and records the deletions on commit.

- **Config**
  - `init` writes a documented config (`_documentation` block) that stays valid
    JSON.
  - Re-running `init` keeps the existing config; `--mode` switches the mode.
  - Legacy `mode`/`auto_sync` keys still load (`jsonl` → `current`,
    `auto_sync: true` → `auto_commit`), and the commit-only mapping is reported
    as `legacy-auto-sync` unless `auto_push` is set explicitly.
  - Remote resolution (`branch.<branch>.pushRemote`, `branch.<branch>.remote`,
    `remote.pushDefault`, the only remote, `origin`) and its local-first
    behaviour, including no remote, a non-`origin` remote, and an ambiguous
    layout.
  - An invalid `storage_mode` is a fatal, explanatory error.

- **Cross-Mode Consistency**
  - Identical CLI behavior regardless of mode.
  - `getCLI()` reads the mode from `config.json`; `--mode` overrides it.

### Storage Health (`status`, `doctor`)

- **`git.RemoteDivergence`** (`internal/git/health_test.go`): equal, ahead only,
  behind only, and diverged (asymmetric counts, so a swapped ahead/behind
  mapping fails). No remote and a remote that was never fetched both report
  0/0 — neither is a finding.
- **`remote-divergence` finding** (`internal/store/health_test.go`): a storage
  branch that disagrees with `origin/<issues_branch>` produces the finding with
  `SeverityInfo`, its message carries both counts, and `HealthReport.Warnings()`
  stays empty (the per-command warning does not nag about unpushed commits). A
  storage branch the remote has never seen is not a finding at all.
- **`storage_mode: current`**: `status` prints the mode and no storage-branch
  line and says "No problems found."; `doctor` says "Nothing to repair.";
  `status --format json` omits `storage_branch` entirely.
- **`--no-git`**: git-backed checks are skipped rather than failed, so `status`
  and `doctor` still render a report and exit 0.
- **Repair boundaries** (`e2e/boundary_test.go`): an unparseable issue file is
  reported as `corrupt-issue-data`, `doctor --fix` leaves the bytes untouched and
  lists it under "Remaining", `doctor` still exits 0, and `status --strict` exits
  1 while the healthy tickets keep working. A `schema-ahead` config is skipped
  with "never rewrites" and is byte-identical afterwards, so a future visit to
  config repair cannot quietly start rewriting the file.
- **git units** (`internal/git/ignore_test.go`, `internal/git/repair_test.go`):
  ignore-entry appending is idempotent, preserves the existing bytes, normalizes
  the trailing slash, separates a missing final newline, and creates a missing
  file (an empty call creates nothing). `UntrackPaths` keeps the file on disk,
  errors on a path that is not tracked, and is a no-op with no paths.
  `BackupRef` names `refs/dingles/backup/<name>-<timestamp>`, is unique per call,
  refuses a blank name or commit and a commit that does not exist, and
  `sanitizeRefPart` keeps a single safe ref component (falling back to `repair`
  when a name is nothing but forbidden characters).
- The remote cases use a local bare origin, so no test needs the network or
  depends on timing.

### Commit, Push and Exit Codes (`e2e/persist_test.go`)

- **Failed push is a warning** (`TestDinglesE2E_SyncPushFailureIsAWarning`): a
  bare origin whose `pre-receive` hook rejects every push makes
  `create --commit --sync` exit 0, print the issue normally, and report the push
  on stderr with git's own reason. The commit it was asked for is proven to have
  landed by reading the `issues` branch (`ls-tree` carries the issue file, the
  last commit is a `dingles:` one) rather than by trusting the message.
- **Failed commit is an error** (`TestDinglesE2E_AutoCommitFailureIsAnError`):
  `auto_commit: true` with `--no-git` exits 1 with "issue change saved locally
  but not committed" and the reason, and the issue is still listable — so the
  "change landed, commit did not" distinction is asserted, not assumed. This is
  the config path; `--commit` is covered at unit level.
- **`status` fails only when it cannot report**
  (`TestDinglesE2E_StatusFailsOnlyWhenItCannotReport`): `config.json` replaced by
  a directory makes `status` exit 1 and name the file. A directory is used
  rather than `chmod 000` so the case is a failure for every user, root included.
- **`-q` is `--quiet`** (`TestDinglesE2E_QuietShorthandSilencesDrift`): on the
  drifted fixture both spellings silence the drift warning while the command's
  own output survives, so a typo in the global flag case cannot pass unnoticed.

### Git Integration & Hooks

- **Hook Installation**
  - Local: copies to `.git/hooks/` with backup of existing hooks.
  - Shared: copies to `.dingles-hooks/`, sets `core.hooksPath`.

- **Hook Behavior (mode-aware)**
  - `pre-commit`: no-op (issue commits go through the CLI).
  - `pre-push`: in current mode, blocks the push while the event log is
    uncommitted; branch mode has nothing to check.
  - `post-merge`: no-op (the next command refreshes the issue working copy).

- **Guard Flags (`--if-unassigned`, `--expect-version`, `--force`)**
  - `--if-unassigned` is registered on `claim`, `update` and `close`; each has a
    refusal (assigned ticket) and an allow (unassigned ticket) case.
  - `close --if-unassigned` refuses even the holder's own ticket, and `--force`
    closes it anyway.
  - `--expect-version` is a compare-and-swap on all three: the current version is
    accepted, a stale one is refused naming both versions, and `--force` does
    **not** relax it.
  - A matching `--expect-version` never licenses touching another holder's
    ticket: the ownership check is not short-circuited by the version check.
  - `--expect-version 0` (the flag's own "absent" value) and any negative number
    are usage errors, not silently skipped checks — asserted on all six commands
    that register the flag (`close`, `claim`, `update`, `delete`, `dep add`,
    `dep remove`), with a state check that nothing moved.
  - `close` takes `--assignee` like any update option now (it is an alias of
    `update --status closed`), but the e2e cases deliberately keep using `$USER`
    as the identity, so no case depends on the developer's own username.

- **Lifecycle Aliases (`close`, `open`)**
  - Both are `update` with the status preset: they accept update's flags with
    update's meaning (`close --from-file` sets the description), and the write
    path is shared, so `close --edit` still ends closed.
  - A contradicting `--status` (`close --status open`) is a usage error; the
    same status restated is accepted.
  - Re-closing with the same reason leaves `closed_at` where it was; a different
    `--reason` replaces `closed_reason`.

- **Remote Scenarios**
  - No remote: commands succeed silently, nothing is fetched or pushed.
  - Remote without a storage branch: commands succeed, `auto_fetch`/`auto_push`
    are no-ops.
  - Full remote: `auto_fetch` hydrates new issues; `auto_push`/`--sync` pushes
    the storage branch or the working branch, depending on the mode.

### Dependency System

- **Reference validation at write time** (`internal/store/references_test.go`,
  `e2e/references_test.go`): `create --parent`, `create --depends-on` and
  `update --parent`/`--depends-on` naming a ticket that does not exist are
  refused, naming the missing ID and both escapes; a refused write leaves the
  ticket untouched (no file, no version bump). `--force` and
  `allow_dangling_refs` both let the reference through. A ticket may not be its
  own parent, `--force` included. Only the references a write *sets* are
  checked, so a ticket that already carries a dangling edge can still be edited
  and commented on. `doctor --fix` under `allow_dangling_refs` reports the
  findings as skipped and leaves the references in place.
- **Removal keeps the references honest** (`internal/store/refdiscipline_test.go`,
  `e2e/refdiscipline_test.go`): `delete` and `compact` refuse to remove a ticket
  another ticket depends on, or a parent children name, until the run says what
  happens to those references — `--update-deps` rewrites the surviving tickets
  (one version bump, hash recomputed), `--allow-dangling-refs` keeps the edges
  and names each one, and `--allow-orphans` covers children. `--force` does not
  override this. `compact --dry-run` reports the same plan and writes nothing, and
  both rules hold in `current` and `branch` modes.
- **`show --format json` is one document** (`e2e/dependency_test.go`): a ticket
  with dependencies decodes as a single JSON value that a stream decoder reads
  to EOF, with `depends_on` inside the ticket object and no second document
  after it.
- Add/remove dependencies.
- `ready` excludes issues with open dependencies, issues whose dependencies do
  not exist (reported on stderr with the repair commands), and issues held by
  somebody else (silently; `--assignee` asks for a named person).
- Circular dependency detection prevents creation of cycles.
- `tree` displays hierarchy and respects `--all`.

### Clearing Fields

- **Explicit clearing** (`internal/store/clear_fields_test.go`,
  `e2e/clear_flags_test.go`): `--clear-description`, `--clear-parent` and
  `--clear-depends-on` empty their field, while `--description ""` leaves it
  alone and writes nothing; `--depends-on ""` clears like `--tags ""`; a clear
  flag combined with a value for the same field (`--clear-parent --parent x`) is
  refused; and emptying a section in the `--edit` form clears the same field the
  flags do.

### Merge Across Storage Modes

- **Consolidation** (`internal/store/mode_merge_test.go`,
  `e2e/mode_merge_test.go`): both layouts are read from one path —
  `events.jsonl` replayed, `issues/**/*.json` unmarshalled — and only what the
  store lacks is imported, as it was (`title` and `version` survive). Content
  both sides agree on counts as "already here", content they disagree about is
  reported as conflicting and left untouched, a disagreement *inside* the source
  is reported without importing either copy, `--dry-run` writes nothing, and
  `merge <branch>` reads that branch's `.dingles` tree without checking it out.
  Files that are not issues (config.json, state.json) are ignored, and an
  unparseable event line or issue file is reported rather than skipped silently.

### Edge Cases & Error Handling

- Missing required arguments (title, issue ID).
- Invalid values (`priority` outside 0-4, `status` outside 0-2).
- Operations on nonexistent issues.
- Operations on closed issues: edits, comments, and dependency changes land
  without `--force` and leave the status closed (closed is a state, not a lock).
- Duplicate dependency addition (idempotent), and `dep remove` of an absent
  dependency (a no-op that does not bump the version).
- `dep add` naming a ticket that does not exist, with `--force`, and under
  `allow_dangling_refs`; a ticket depending on itself (refused with or without
  `--force`).
- Empty issue list operations (`list`, `ready`, `stats`, `tree`).
- Re-initializing with a different `--mode` updates `config.json`; without
  `--mode` an existing config is kept as-is.

## Test Execution

### Locally (during development)

```bash
go test ./...
```

### The gate (pinned image)

```bash
make build          # scripts/gate.sh: gofmt, go vet, unit + integration + e2e, build
```

Everything runs inside the image pinned in `scripts/docker/test.Dockerfile`
(base digest plus pinned `bash`, `git`, `python3`, `zip`). The image is built once
on first use and needs no network per run; a missing Docker daemon, missing image
and failed image build are hard failures with setup guidance, never a fallback to
the host toolchain.

Each test layer runs as `go test -json | go run ./tools/testjson`, which fails the
gate on:

- any test that skipped and is not listed in `scripts/test-skip-allowlist.txt`
  (per-test name plus a reason);
- a layer that produced no test events at all.

Packages with no test files are listed, not failed. The allowlist is deliberately
short (empty today): "git is not installed" is not a reason in this image, so if
you add a git-backed test, it must appear as `PASS`, not `SKIP`.

`make test-unit`, `make test-integration` and `make test-e2e` run one layer
without the skip policy, for a quick loop. `make test-unit-offline` runs the
no-git smoke image (`scripts/docker-test`); git-backed tests skip there, which is
why it is not the gate. `make test-cover` reports coverage; see
[Coverage](#coverage) for what each layer measures and what the numbers do not
mean.

## Adding New Tests

When adding a feature:
1. Add a unit test for the pure logic.
2. Add an integration test exercising the store interface with a real git repo.
3. Add an E2E test invoking the compiled binary.
4. Update this document if new fields, commands, or flags are introduced.

## Known Gaps

There is no conflict resolution for two machines editing the same issue in
branch mode: the storage branch is authoritative only for files the working copy
has not touched, and an uncommitted local edit (or deletion) wins and is
reported as a pending change. `dingles merge` consolidates the two storage
layouts into the configured one, and reports an issue the two disagree about
rather than picking a side — it does not resolve that disagreement for you.

