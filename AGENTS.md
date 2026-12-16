# Agent Instructions


<!-- BEGIN DINGLES INTEGRATION -->

## Issue Tracking

This project uses **dingles** for issue tracking. Read [.dingles/README.md](.dingles/README.md) for full instructions.

**IMPORTANT**: Do NOT use markdown TODOs, task lists, or external issue trackers.

**NEVER read, grep, or parse the `.dingles/` store directly** — enumerate and
search only via the CLI (`dingles list` / `ready` / `show`). The store's file
layout is an implementation detail; hand-handling it corrupts state.

**State changes:** `claim` moves an issue to in_progress, `close` closes it,
and every other transition — including reopening and blocking — is
`dingles update --status <open|in_progress|blocked|closed>`. Set the holder with
`dingles assign <id> [user]` (or `dingles unassign <id>`), set priority with
`dingles update --priority`.
A ticket another assignee holds is refused, not silently taken over: use
`--force` to take it over deliberately.

**Installed CLI help is authoritative.** These instructions and the generated
`.dingles/README.md` may describe a different dingles version than the one on PATH.
Before using an unfamiliar command or option, run `dingles <command> --help` and follow
that synopsis. After a syntax error, consult the named command's help and correct that
invocation instead of guessing a neighbouring command or positional argument.

**The issue working copy is a cache.** `.dingles/issues/` and
`.dingles/state.json` mirror the storage branch; never commit them. If they
appear in `git status`, the ignore entries are missing — `dingles doctor --fix`
repairs it, and `dingles status` reports it.

<!-- END DINGLES INTEGRATION -->


## Design Decisions (ADRs)

Record every new design decision as an ADR in `docs/adrs/`: one decision per
file, continuing the numbering (`NNNN-<slug>.md`). Open each file with YAML
frontmatter containing a `summary` of the decision, add it to the index in
`docs/adrs/README.md`, and refer to the decision by its number in docs, code
comments and tickets.

**Read a decision in full before you make or change a design that depends on
it.** The summaries are an index only: never design from a summary alone.
To list every decision with its summary, run:

```bash
awk '/^summary:/{print FILENAME ": " substr($0, 10)}' docs/adrs/[0-9]*.md
```

Then read the whole ADR files you rely on before making or changing the design.

After creating a new ADR, update `DESIGN.md` to match it, so the design
document never trails the recorded decisions.

When a new ADR conflicts with an older ADR, the new ADR must say why the older
ADR's rule does not apply; the older ADR does not need to be changed.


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
| any other type (`chore:`, `docs:`, `refactor:`, `test:`, `ci:`, `build:`, `perf:`, `style:`, `revert:`) | patch |
| any recognised type with `!` before the colon (e.g. `feat!:`, `docs!:`) | major, and the message must contain a `BREAKING CHANGE:` paragraph |

A scope must be non-empty when parentheses are used. Subjects the tooling cannot
classify are rejected at commit time by `scripts/hooks/commit-msg` (install once
per clone with `scripts/install-hooks.sh`), so releasing never has to guess or
prompt. Both the hook and the release planner use the same implementation,
`scripts/lib/commit-policy.sh`. Merge commits, `Revert …`, `fixup!`, `squash!`,
`amend!` and the exact `chore: release vX.Y.Z` form are skipped.

**Shipping a release is one command: `scripts/publish.sh`.** It audits the
repository, cuts a **local** candidate (`## vX.Y.Z` section in `CHANGELOG.md`, a
`chore: release vX.Y.Z` commit, an annotated tag), gates and builds the
artifacts in a throwaway `git worktree` at that exact commit, writes the
expected-artifact manifest, pushes main and the tag atomically and re-reads both,
then creates/reconciles the Codeberg release, verifies or uploads every asset by
content, and publishes `dingles-manifest.json` last. Thirteen assets in total
(six archives, six checksums, the manifest). It is idempotent and safe to re-run
at any point; an interrupted run resumes its local candidate or completes the
partly published release.

Use `--plan` to see the ordered plan (exit 2 when part of it is unknown),
`--check` for the 0/1/2 status contract, `--repair` to fix drift it can, and
`--only vX.Y.Z` to publish one already-cut version. Published refs and assets are
immutable: a mismatch is reported, never force-pushed, moved or overwritten.
The lower-level `scripts/bump.sh` (cut only, nothing pushed) and
`scripts/release.sh vX.Y.Z` (publish an already-pushed tag) still exist when
you deliberately want to stop halfway, but `publish.sh` is the normal path.
Full docs in `RELEASING.md`.
