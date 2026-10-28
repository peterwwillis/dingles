# Changelog

## Unreleased

### Features

- `--from-file` for long text fields (`ding-575cba86`): `create` and `update`
  read the description from a file, `close` reads the close reason, and `claim`
  reads its comment. `-` reads stdin, so `cat notes.md | dingles create
  --from-file - "Title"` works without shell quoting. Inline and file forms are
  mutually exclusive (a hard error, never silent precedence), a missing file
  aborts before any write, and trailing newlines are trimmed. `--comment-file`
  also accepts `-` for stdin.

### Breaking changes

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
