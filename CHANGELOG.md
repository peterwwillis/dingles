# Changelog

## v2.9.1 (2026-12-22)

### Fixes

- create an empty storage branch when the working copy has no tickets (1efee5b)

### Other changes

- move the project from Codeberg to GitHub (5cfef74)


## v2.9.0 (2026-12-19)

### Features

- compare tickets by content address and cache the parsed index (52c5798)
- add tree, blob, file-hash and common-dir helpers (03bfdd6)
- fetch only before commands that change tickets (b11af13)

### Other changes

- benchmarks and git-process guard for branch-mode reads (0941a9c)


## v2.8.0 (2026-12-17)

### Features

- add blocked ticket status (5111c4f)


## v2.7.0 (2026-12-16)

### Features

- move tickets across modes, run current mode without git, audit every write, report restores (3b23fb5)

### Fixes

- ask origin for refs once and treat a failed listing as unknown (f17dcb5)
- hook install path, --edit flag seeding, closed ticket claim, docs drift (42a4acc)

### Other changes

- add ADR summary frontmatter, ADR guidance in AGENTS.md, update DESIGN.md (905c1e4)
- split design decisions into docs/adrs and add ADR 0037 (2292776)
- design write-up for branch-mode performance options (817131c)


## v2.6.0 (2026-11-25)

### Features

- retrofit a manifest onto releases published before manifests (ca3d460)
- gate the candidate before publishing and verify assets by content (adc09e9)
- explain every health finding and publish/migrate the config schema (b0d7946)

### Fixes

- store branch-mode tickets by default and resolve the storage remote (119510d)

### Other changes

- align README and TESTING with the pinned gate and the thirteen-asset release (5e1d057)
- pin the gate image, detect skips and run every required check (2636796)
- make generated agent docs defer to installed help and name their version (d86e443)
- measure coverage per layer and merge unit, integration and e2e (e41d748)
- drop the leftover current-mode issue log from branch storage (11b32f3)


## v2.5.0 (2026-11-16)

### Features

- ship releases with one converging publish command (0128ee6)


## v2.4.2 (2026-11-16)

### Fixes

- drop .git by exclusion so docker-test-git stops tripping a hard-stop rule (f544274)

## v2.4.1 (2026-11-16)

### Fixes

- a commit no longer deletes issues the working copy merely lost, and restores them instead (7a2c0d9)
- a shrinking commit says what it removed and keeps the tip it replaced under `refs/dingles/backup/` (34d01de)
- `doctor --fix` rebuilds an incomplete issue working copy, and commits, status and doctor say what a missing file means (34d01de)
- branch mode keeps an append-only command log in the git directory (34d01de)

### Other changes

- record that a commit never propagates a missing issue (7852f21)
- record the commit guardrails and resolve the incident postmortem (613e986)
- name the tickets the postmortem resolution closed (40e97be)
- run the unit layer with git so git-backed tests cannot skip (fad0ee1)

## v2.4.0 (2026-11-16)

### Features

- reference discipline flags for delete and compact (963a8b5)
- consolidate tickets from both storage layouts (f7fc8fa)
- add --clear-description, --clear-parent and --clear-depends-on (ae7e108)
- validate parent and dependency references on create and update (271f166)
- make assign its own command with an unassign alias (090419e)
- record the close reason from update --status closed --reason (1dc6209)
- ready reports what it hides and asks for whom (c67b10e)
- validate dependency targets and stop locking closed tickets (c2fc048)

### Fixes

- let --tags clear a tag list and the editor clear every tag (b7864a4)
- guard every operation, comments included (ding-f08d45b1) (17f9211)

### Tests and docs

- cover commit, push, status and `-q` failure surfaces (0bb9b79)
- cover remote divergence, current mode, and `--no-git` (161f0d4)
- cover the ownership guard matrix and the doctor boundaries (ad27ccd)
- pin `show --format json` to a single document (99432e0)
- read the created ID from whichever line carries it (de6d871)
- clear decision 25's stale pending note (8701f71)

### Refactors

- make `close` and `open` aliases of `update` (8da03ca)

## v2.3.0 (2026-11-15)

### Features

- drawing B, --closed, and a fatal missing id (ding-7e602ba5) (2acb2dc)
- render every field, comment IDs and missing-dependency warnings (ding-5829c31f) (008b4d6)
- report total, open, in progress and closed (ding-b8615fce) (c3379fd)
- add --strict so CI can fail on findings (ding-26841637) (134170d)

### Fixes

- validate --format everywhere instead of falling back to the table (ding-34e79668) (84be756)
- decide the pre-push policy in Go, and never clobber a foreign hook (b9749d6)
- report dangling dependencies, unknown parents, corrupt data and a missing git identity (91a6aed)
- parse editor forms by seeded section markers (1042815)

### Other changes

-  record the settled design decisions from the review (3719d8e)

## v2.2.0 (2026-11-08)

### Features

- warn when config schema_version is newer than this build (ding-ed914abe) (2cae7fa)

## v2.1.0 (2026-11-08)

### Features

- dingles doctor repairs storage drift (ding-c191b8a7) (72dc990)
- dingles status reports storage health read-only (ding-ab9ffdb9) (6965fe8)
- storage health checks and a per-command drift warning (ding-04413c9f) (7654c64)
- config schema_version with init as the only rewrite path (ding-98ba97c9) (c2a7f44)

### Fixes

- retry a lost compare-and-swap, and fail a commit that was asked for (ding-70efd32d) (e4dbfac)
- refuse to claim, start or close a ticket another assignee holds (ding-ede2988b) (aa91f68)
- release script dirty-tree check, exact changelog match, checksums, curl -fsSL (1f938b6)
- release.sh builds and publishes from the tagged commit (5853788)
- release.sh publishes only versions already pushed to origin; never pushes (7588fab)

### Other changes

- storage health, status/doctor, schema_version and exit codes (ding-5b6d4c13) (282bbda)
- describe checksum artifacts and self-loaded token in release docs (8ed34c6)
- Fix release (2ffa6d0)
- Load .env (ef95ac2)
- Reuse token if passed (7335321)

## v2.0.1 (2026-11-06)

### Fixes

- make bump.sh executable (d2149a8)

## v2.0.0 (2026-10-18)

### Breaking changes

- Argument-parsing overhaul (`ding-30953da0`): every command now parses its
  arguments exactly once; unknown flags and unconsumed extra positionals are
  **fatal** errors instead of being silently ignored, and flag order no longer
  matters (`update <id> --comment x` ≡ `update --comment x <id>`). Scripts
  that relied on invalid flags being skipped will now fail loudly.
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

- `claim --comment` / `--comment-file` / `--author` (`ding-a4aade63`): claim an
  issue and record that work started in one atomic store write.
- `dingles edit <id>` (`ding-55b2708c`): first-class alias of
  `update <id> --edit`, discoverable via `dingles help edit`.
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

- `$EDITOR` is now word-split per POSIX convention with quote/escape support
  (`ding-7015b039`); editors invoked with arguments (e.g.
  `sed -i 's/^priority: 1$/priority: 3/'`) work instead of failing with
  `fork/exec ... no such file or directory`.
- `dingles [global-flag] help <cmd>` resolves the help topic relative to the
  `help` word's actual position (`ding-705a8e4e`), so
  `dingles --no-git help reopen` no longer prints `Unknown command: help`.
- `dingles init` no longer resets an existing `.dingles/config.json`; `--mode`
  is required to change the storage mode, and an invalid mode is rejected with
  an explanation instead of a silent fallback.

### Internal

- `dingles init --agents` template now ships agent guardrails learned from
  field reports (`ding-00351804`): the `.dingles/` store is CLI-only, and
  issue state changes go through `claim` / `close`.
