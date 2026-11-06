# Release Process

This document describes how versions and releases of dingles are made.

## Model

Every version is created by `scripts/bump.sh`; every release is a separate,
manual act of `scripts/release.sh`:

- **bump** — after a batch of commits or merged PRs, `scripts/bump.sh`
  derives the version bump from conventional commit subjects, writes the new
  `## vX.Y.Z (date)` section at the top of `CHANGELOG.md`, commits it
  (`chore: release vX.Y.Z`), and tags `vX.Y.Z`. Local only — nothing is
  pushed.
- **release** — `scripts/release.sh vX.Y.Z` publishes one specific version:
  it refuses to run unless the tag `vX.Y.Z` is on origin and `CHANGELOG.md`
  has its section, then runs the full test suite, cross-compiles the
  release artifacts, and creates the Codeberg release with that section as
  the notes. It never pushes — push the commit and tag yourself first.

Every commit gets a version and a changelog entry; not every version gets a
release.

## Commit convention

Conventional commits, enforced by the tooling:

| Subject | Bump |
|---------|------|
| `feat:` / `feat(scope):` | minor |
| `fix:` / `fix(scope):` | patch |
| any type with `!` before the colon (e.g. `feat!:`) | major |
| `chore:`, `docs:`, `refactor:`, `test:`, `ci:`, `build:`, `perf:`, `style:`, `revert:` | patch |

Merge commits are skipped — the commits they contain carry the types.
Subjects the tooling cannot classify make `bump.sh` prompt for the bump type
interactively; `scripts/bump.sh --non-interactive` aborts instead, listing
the offending commits.

## Releasing locally

```bash
scripts/bump.sh                 # version + changelog + tag (nothing pushed)
# ... refine the new CHANGELOG.md section if you like, then commit ...
git push origin main vX.Y.Z     # push the version yourself first
scripts/release.sh vX.Y.Z       # tests, build, Codeberg release
```

`release.sh` requires `CODEBERG_TOKEN`; load it from 1Password:

```bash
CODEBERG_TOKEN=$(op item get "$CODEBERG_TOKEN_OP_ITEM" --fields label=credential --reveal) scripts/release.sh vX.Y.Z
```

`DEBUG=1 scripts/release.sh ...` traces every command.

## CI (WoodpeckerCI)

Pushing a tag triggers the `release-create` pipeline's build steps (lint,
tests, artifact builds — the version comes from the tag itself). The
`docker-build` and `release` (publish) steps run only on a manual pipeline
trigger, so publishing is always a human decision.

Prerequisites:

1. WoodpeckerCI enabled for the repository
2. Secret `codeberg_token` (a personal access token with `write:repository`
   and `read:misc` scopes)
3. Repository set to "Trusted" in WoodpeckerCI settings (Docker buildx)

## Artifacts

Each release produces one archive per platform:

| Platform | Architecture | File |
|----------|--------------|------|
| Linux | amd64 | `dingles-linux-amd64.zip` |
| Linux | arm64 | `dingles-linux-arm64.zip` |
| macOS | amd64 | `dingles-darwin-amd64.zip` |
| macOS | arm64 | `dingles-darwin-arm64.zip` |
| Windows | amd64 | `dingles-windows-amd64.zip` |
| Windows | arm64 | `dingles-windows-arm64.zip` |

## Docker image

```
codeberg.org/mutablecc/dingles:latest
codeberg.org/mutablecc/dingles:vX.Y.Z
```
