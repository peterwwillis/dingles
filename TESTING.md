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

A multi-stage `Dockerfile` provides a clean, reproducible test runner:

- **Stage 1 (builder)**: Golang image. Copies source, downloads modules, builds the `dingles` binary.
- **Stage 2 (test-runner)**: Slim image with `git` and `go` test toolchain. Copies the built binary and source from Stage 1. Runs `go test ./...`.

The container is stateless; all git repos, remotes, and `.dingles` directories are created inside `t.TempDir()` or `mktemp -d` equivalents during test execution.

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
| `tags` | `--tags` | Displayed | `--tags` | Correct after update |
| `comments` | `--comment`, `--comment-file`, `--from-file` (`claim`) | Displayed in `show` | `--comment`, `--comment-file` | Correct after comment add |
| `created_at` | Auto-set to UTC | Displayed | Immutable | Correct in file/events |
| `updated_at` | Auto-set to UTC | Displayed | Updated on every mutation | Correct after update |
| `closed_at` | Set by `close` | Displayed | Set via `close`/`update --status closed`, cleared on any transition out of `closed` | Correct after close |
| `closed_reason` | `--reason`, `--from-file` on `close` | Displayed | Set via `close` | Correct after close |
| `version` | Starts at `1` | Internal | Incremented on every mutation | Correct after update |
| `hash` | SHA-256 of deterministic fields | Internal | Recalculated on every mutation | Correct after update |

### Commands & Flags

| Command | Flags to Test | Output Formats | Sync Flags |
|---------|---------------|----------------|------------|
| `init` | `--mode`, `--agents` | Text | N/A |
| `create` | `--description`, `--from-file`, `--type`, `--priority`, `--assignee`, `--parent`, `--depends-on`, `--tags`, `--edit`, `--commit`, `--sync` | N/A | `--commit`, `--sync` |
| `list` | `--status`, `--type`, `--all`, `--format` | `table`, `json` | N/A |
| `show` | `--format` | `table`, `json` | N/A |
| `update` | `--title`, `--description`, `--from-file`, `--assignee`, `--priority`, `--type`, `--parent`, `--depends-on`, `--status`, `--comment`, `--comment-file`, `--author`, `--edit`, `--commit`, `--sync`, `--force` | N/A | `--commit`, `--sync` |
| `close` | `--reason`, `--from-file`, `--commit`, `--sync`, `--force` | N/A | `--commit`, `--sync` |
| `claim` | `--assignee`, `--comment`, `--comment-file`, `--from-file`, `--author`, `--commit`, `--sync`, `--force` | N/A | `--commit`, `--sync` |
| `ready` | `--format`, `--quiet` | `table`, `json` | N/A |
| `stats` | None | Text | N/A |
| `dep add` | `--commit`, `--sync` | N/A | `--commit`, `--sync` |
| `dep remove` | `--commit`, `--sync` | N/A | `--commit`, `--sync` |
| `tree` | `--all` | Text | N/A |
| `delete` | `--commit`, `--force` | N/A | `--commit` |
| `compact` | `--quiet` | Text | N/A |
| `merge` | `--dry-run` | Text | N/A |
| `hooks` | `--shared` | Text | N/A |

### Storage Modes

- **Branch Mode**
  - `.dingles/issues/` directory structure (`<hash1>/<hash2>/<id>.json`).
  - `config.json` with `mode: branch`, `auto_sync: false`.
  - `issues` branch created and pushed on `init`.
  - Pull before mutation, push after mutation.
  - `MergeFromBranch` with hash-based deduplication (`--dry-run` and real).
  - `Compact()` removes closed issue files.

- **JSONL Mode**
  - `.dingles/events.jsonl` append-only log.
  - `config.json` with `mode: jsonl`.
  - Events for `create`, `update`, `delete`.
  - State reconstructed by replaying events.
  - `Compact()` rewrites file with only open issues as `create` events.

- **Cross-Mode Consistency**
  - Identical CLI behavior regardless of mode.
  - `getCLI()` must read `mode` from `config.json`, not default to `branch`.

### Git Integration & Hooks

- **Hook Installation**
  - Local: copies to `.git/hooks/` with backup of existing hooks.
  - Shared: copies to `.dingles-hooks/`, sets `core.hooksPath`.

- **Hook Behavior (mode-aware)**
  - `pre-commit`: auto-commits when `auto_sync: true`.
  - `pre-push`: blocks push if uncommitted dingles changes exist.
  - `post-merge`: fetches and checks out latest issues when `auto_sync: true`.

- **Remote Scenarios**
  - No remote: commands succeed silently.
  - Remote without issues branch: commands succeed, no fatal errors.
  - Full remote with issues branch: sync works.

### Dependency System

- Add/remove dependencies.
- `ready` excludes issues with open dependencies.
- Circular dependency detection prevents creation of cycles.
- `tree` displays hierarchy and respects `--all`.

### Edge Cases & Error Handling

- Missing required arguments (title, issue ID).
- Invalid values (`priority` outside 0-4, `status` outside 0-2).
- Operations on nonexistent issues.
- Operations on closed issues without `--force`.
- Duplicate dependency addition (idempotent).
- Empty issue list operations (`list`, `ready`, `stats`, `tree`).
- Re-initializing with different mode updates `config.json`.

## Test Execution

### Locally (during development)

```bash
go test ./...
```

### In Docker (isolated, CI)

```bash
docker build --target test-runner -t dingles-test .
docker run --rm dingles-test
```

The `Dockerfile` uses a multi-stage build:
1. Build the binary.
2. Run `go test -v -race ./...` in a clean environment with `git` installed.

## Adding New Tests

When adding a feature:
1. Add a unit test for the pure logic.
2. Add an integration test exercising the store interface with a real git repo.
3. Add an E2E test invoking the compiled binary.
4. Update this document if new fields, commands, or flags are introduced.

## Known Discrepancies (To Be Fixed)

The following gaps were identified during analysis and will be resolved before the test suite is finalized:

1. `BranchStore` defaults `auto_sync` to `true` when config is missing, but `cmdInit` sets it to `false`.
2. `discovered_from` field exists in code but is not documented in `DESIGN.md`.
3. `BranchStore` lacks circular dependency detection (present only in `JSONLStore`).
4. `BranchStore.Compact()` is a no-op.
5. `update` command cannot update `title`.
6. `update` command cannot update `priority`.
7. `update` command cannot update `type`.
8. `update` command cannot update `parent`.
9. `update --edit` discards the edited title.
10. `CLI.Update()` sets `Priority` on the returned struct but does not persist it to the store.
11. `getCLI()` ignores `config.json` mode and defaults to `branch` unless `--mode` is passed.
12. Re-running `init` with a different mode does not rewrite `config.json`.

Each discrepancy has a corresponding ticket in the project's issue tracker.
