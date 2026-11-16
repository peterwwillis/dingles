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
`dingles update --status <open|in_progress|closed>`. Set the holder with
`dingles assign <id> [user]` (or `dingles unassign <id>`), set priority with
`dingles update --priority`.
A ticket another assignee holds is refused, not silently taken over: use
`--force` to take it over deliberately.

**The issue working copy is a cache.** `.dingles/issues/` and
`.dingles/state.json` mirror the storage branch; never commit them. If they
appear in `git status`, the ignore entries are missing — `dingles doctor --fix`
repairs it, and `dingles status` reports it.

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


## Versioning and Releases

**Every commit on `main` must use a conventional-commit subject**, because
the tooling derives both the version bump and the changelog entry from it:

| Subject | Bump |
|---------|------|
| `feat:` / `feat(scope):` | minor |
| `fix:` / `fix(scope):` | patch |
| any type with `!` before the colon (e.g. `feat!:`) | major |
| any other type (`chore:`, `docs:`, `refactor:`, `test:`, `ci:`, `build:`, `perf:`, `style:`, `revert:`) | patch |

Subjects the tooling cannot classify make `scripts/bump.sh` prompt for the
bump type interactively (or abort under `--non-interactive`). Merge commits
are skipped; the commits they contain carry the types.

**After a series of commits or merged PRs, run `scripts/bump.sh`.** It adds
the new `## vX.Y.Z (date)` section to the top of `CHANGELOG.md`, commits it
(`chore: release vX.Y.Z`), and tags `vX.Y.Z` — locally only; push when
ready. Every landed commit ends up in exactly one versioned changelog
section; refine any section's prose before its release.

**A release is manual and version-specific:** `scripts/release.sh vX.Y.Z`
refuses to run unless the tag `vX.Y.Z` is already on origin and
`CHANGELOG.md` has its section, then tests, builds, and publishes the
Codeberg release with that section as the release notes. It never pushes -
push the version first yourself. Full docs in `RELEASING.md`.
