# Changelog

## Unreleased

### Breaking changes

- `dingles init` now defaults to `storage_mode: "current"` (`ding-39d77a20`):
  issue files live on the branch you work on. Isolated issue storage is opt-in
  with `dingles init --mode branch`. Previously the default was the (only
  partly implemented) `branch` mode.
- `.dingles/config.json` uses the new option names (`ding-39d77a20`):
  `storage_mode` (`current`|`branch`), `issues_branch`, `auto_commit`,
  `auto_fetch`, `auto_push`. Existing files with `mode`/`auto_sync` are still
  read: `jsonl` maps onto `current`, and `auto_sync: true` maps onto
  `auto_commit` (never onto `auto_push`). Re-running `dingles init` rewrites the
  file in the new, documented form and keeps your values.
- `--sync` in `current` mode now pushes the branch the code lives on
  (`ding-39d77a20`). It previously tried to push an `issues` branch that current
  mode never writes to.
- `update --status` is back (`ding-dc18dec7`): status is now a first-class
  field, so `dingles update --status open <id>` moves an issue to open from any
  state — including the `in_progress -> open` move that previously had no
  command at all.
- `reopen` is gone (`ding-dc18dec7`). Use `dingles update --status open <id>`
  instead; the removed command prints that replacement as an error. `claim` and
  `close` are unchanged shorthands for the two common transitions.
  Entering `closed` stamps `closed_at`, leaving `closed` clears
  `closed_at`/`closed_reason`, and an explicit `--status` works on a closed
  issue without `--force`.

### Features

- Isolated issue storage actually isolates (`ding-39d77a20`): with
  `storage_mode: "branch"` (or `dingles init --mode branch`) issue files live on
  a dedicated branch, created as an issues-only branch. `dingles init` adds
  `.dingles/issues/` and `.dingles/state.json` to `.gitignore`, so the working
  branch never contains issue files. The branch is read and written through git
  plumbing (`ls-tree`/`cat-file`, a temporary index, `commit-tree`,
  `update-ref`) and is **never checked out**; HEAD, the index and the working
  tree stay untouched.
- Clones hydrate automatically (`ding-39d77a20`): the first command in a fresh
  clone pulls the issue files out of the storage branch (or an already-fetched
  `origin/<branch>`, with no network access), so `git checkout issues` is never
  needed.
- `auto_commit`, `auto_fetch` and `auto_push` (`ding-39d77a20`): commit issue
  changes after every command, fetch + refresh the storage branch first, and
  push afterwards. All default to `false`; refetching never discards a diverged
  local branch, and refreshing never overwrites an uncommitted local edit or
  deletion.
- `.dingles/config.json` documents itself (`ding-39d77a20`): a `_documentation`
  block explains every option and its alternatives while the file stays valid
  JSON for tooling.
- `--from-file` for long text fields (`ding-575cba86`): `create` and `update`
  read the description from a file, `close` reads the close reason, and `claim`
  reads its comment. `-` reads stdin, so `cat notes.md | dingles create
  --from-file - "Title"` works without shell quoting. Inline and file forms are
  mutually exclusive (a hard error, never silent precedence), a missing file
  aborts before any write, and trailing newlines are trimmed. `--comment-file`
  also accepts `-` for stdin.
- `compact --commit` (`ding-39d77a20`): compact can store the removals it makes
  in git in the same call.

### Fixes

- `dingles init` no longer resets an existing `.dingles/config.json`; `--mode`
  is required to change the storage mode, and an invalid mode is rejected with
  an explanation instead of a silent fallback.

## v2.0.0 (2026-10-18)

### Breaking changes

- Argument-parsing overhaul (`ding-30953da0`): every command now parses its
  arguments exactly once; unknown flags and unconsumed extra positionals are
  **fatal** errors instead of being silently ignored, and flag order no longer
  matters (`update <id> --comment x` ≡ `update --comment x <id>`). Scripts
  that relied on invalid flags being skipped will now fail loudly.
- `update` no longer accepts `--status`: issue state changes go through
  `claim` / `close` / `reopen` only.

### Features

- `claim --comment` / `--comment-file` / `--author` (`ding-a4aade63`): claim an
  issue and record that work started in one atomic store write.
- `dingles edit <id>` (`ding-55b2708c`): first-class alias of
  `update <id> --edit`, discoverable via `dingles help edit`.

### Fixes

- `$EDITOR` is now word-split per POSIX convention with quote/escape support
  (`ding-7015b039`); editors invoked with arguments (e.g.
  `sed -i 's/^priority: 1$/priority: 3/'`) work instead of failing with
  `fork/exec ... no such file or directory`.
- `dingles [global-flag] help <cmd>` resolves the help topic relative to the
  `help` word's actual position (`ding-705a8e4e`), so
  `dingles --no-git help reopen` no longer prints `Unknown command: help`.

### Internal

- `dingles init --agents` template now ships agent guardrails learned from
  field reports (`ding-00351804`): the `.dingles/` store is CLI-only, and
  issue state changes go through `claim` / `close`.
