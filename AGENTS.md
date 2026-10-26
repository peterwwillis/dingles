# Agent Instructions


<!-- BEGIN DINGLES INTEGRATION -->

## Issue Tracking

This project uses **dingles** for issue tracking. Read [.dingles/README.md](.dingles/README.md) for full instructions.

**IMPORTANT**: Do NOT use markdown TODOs, task lists, or external issue trackers.

**NEVER read, grep, or parse the `.dingles/` store directly** — enumerate and
search only via the CLI (`dingles list` / `ready` / `show`). The store's file
layout is an implementation detail; hand-handling it corrupts state.

**State changes:** `claim` moves an issue to in_progress, `close` closes it,
and every other transition — including reopening — is
`dingles update --status <open|in_progress|closed>`. Set priority with
`dingles update --priority`, reassign with `dingles claim --assignee`.

<!-- END DINGLES INTEGRATION -->


## Development Practices

### Running Tests

**Always run a build (which itself also runs all the tests) before finalizing any changes:**

```bash
make build
```

This runs unit, integration, and E2E tests. Use `make test-unit`, `make test-integration`, or `make test-e2e` for individual test layers.

### File Committing

**Always commit your changes when work is complete.** Before completing a task:

1. Run tests: `make build`
2. Review changes
3. Commit with a clear message: `git add . && git commit -m "feat: your description"\`
4. Never leave intermediate states uncommitted in your working directory

### Temporary Directories

When creating temporary directories for testing or development:
- Use `mktemp -d` to generate a unique temporary directory
- Do NOT use hardcoded paths like `/tmp/test-xyz`
- Always clean up temporary directories after use

```bash
# Good
TMPDIR=$(mktemp -d)
# ... do work ...
rm -rf "$TMPDIR"

# Bad
mkdir /tmp/test-myapp
```


## Changelog

`CHANGELOG.md` is the version history and the single source of truth for what
changed in each release. When a change lands that a CLI user can observe, add
a bullet to its `## Unreleased` section in the same commit — phrase the bullet
for a user of the `dingles` command, not for a reader of the diff.

Write commit subjects as conventional commits (`feat:`, `fix:`, `docs:`,
`chore:`, with `!` for breaking changes): `scripts/release.sh` derives the
version bump and release notes from them. To cut a release locally, run
`scripts/release.sh --help` (full docs in `RELEASING.md`).

