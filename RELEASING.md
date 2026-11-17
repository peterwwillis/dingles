# Release Process

This document describes how versions and releases of dingles are made.

## The one command

```bash
scripts/publish.sh
```

That is the whole release process. It audits the repository, cuts the version,
pushes the tag, runs the gate, builds the artifacts, publishes the Codeberg
release, verifies every asset landed, and writes a manifest of what it shipped.
It takes no arguments and asks no questions — except, when 1Password is locked,
the biometric prompt to read the token, which it asks for before doing any work.

It converges rather than stepping through a script: **git refs and the forge API
are the only state.** Running it again after a crash, a locked 1Password
session, or a half-finished upload continues from where the last run stopped and
never publishes anything twice.

| Command | What it does |
|---------|--------------|
| `scripts/publish.sh` | cut and publish everything pending |
| `scripts/publish.sh --plan` | print exactly what would happen; changes nothing |
| `scripts/publish.sh --check` | exit 1 when a release is pending or the tags drift |
| `scripts/publish.sh --repair` | fix drift: create/push missing tags, upload missing assets |
| `scripts/publish.sh --only vX.Y.Z` | publish one already-cut version |
| `scripts/publish.sh --no-publish` | cut and push only, no forge calls |

`make publish`, `make release-plan`, `make release-check` and `make bump` wrap
the same script.

## What "pending" means

`scripts/publish.sh` ships everything that is not released yet:

- **unreleased commits** — anything on `main` after the highest `vX.Y.Z` tag
  becomes the next version;
- **tags without a release** — a version whose tag exists on origin but has no
  Codeberg release is back-filled, oldest first.

If neither exists it prints `Nothing to publish` and exits 0.

Back-filling is floored at `PUBLISH_FLOOR` (default `v2.1.0`): older tags may
predate tag hygiene or the published artifacts, so they are reported but never
rebuilt by surprise. Override it for a one-off with
`PUBLISH_FLOOR=v1.0.0 scripts/publish.sh --repair`.

## Commit convention, enforced at commit time

Conventional commits decide the bump type, and `scripts/hooks/commit-msg`
rejects anything the tooling cannot classify — so publishing never has to guess
or ask. Install it once per clone:

```bash
scripts/install-hooks.sh        # sets core.hooksPath=scripts/hooks
```

| Subject | Bump |
|---------|------|
| `feat:` / `feat(scope):` | minor |
| `fix:` / `fix(scope):` | patch |
| any type with `!` before the colon (e.g. `feat!:`) | major, and it requires a `BREAKING CHANGE:` paragraph |
| `chore:`, `docs:`, `refactor:`, `test:`, `ci:`, `build:`, `perf:`, `style:`, `revert:` | patch |

Merge commits, `Revert …`, `fixup!`, `squash!` and `amend!` are skipped — the
commits they carry (or the revert itself) supply the type.

The same installer adds a **warn-only `pre-push` hook**: pushing `main` prints
what is still unpublished. It never blocks.

## Why it cannot half-ship

- **auth first** — the Codeberg token is read before any build, so a locked
  1Password session costs a prompt, not a five-minute test run.
- **drift is fatal** — a release commit without its tag (which is how v2.1–v2.4
  sat unpublished) stops the run and tells you to use `--repair`.
- **gated artifact** — `make build` runs on the tagged tree that is about to be
  published, and the gate log is kept in `dist/gate-vX.Y.Z.log`.
- **idempotent uploads** — an asset that already exists is left alone; a missing
  one is uploaded; the run then re-reads the release and fails unless all twelve
  assets are present.
- **no destructive git** — it never force-pushes, never moves or deletes a tag,
  and refuses to run on a dirty tree or an unsynced `main`.
- **manifest** — `dist/manifests/vX.Y.Z.json` records the commit, the release
  id, and the name, size and sha256 of every asset.

## Lower-level commands

`scripts/publish.sh` supersedes the two older helpers, which still work when you
deliberately want to stop halfway:

```bash
scripts/bump.sh                # changelog section + release commit + tag, nothing pushed
scripts/release.sh vX.Y.Z      # publish one already-cut version (tag must be on origin)
```

`release.sh` loads its `CODEBERG_TOKEN` from 1Password itself, using the
`CODEBERG_TOKEN_OP_ITEM` item name defined in `./.env` — no manual token export
is needed. `DEBUG=1` traces every command.

## CI (WoodpeckerCI)

Pushing a tag triggers the `release-create` pipeline's build steps (lint, tests,
artifact builds — the version comes from the tag itself). The `docker-build` and
`release` (publish) steps run only on a manual pipeline trigger, so CI publishing
stays a human decision. `scripts/publish.sh` is the local path and does not
depend on it.

Prerequisites:

1. WoodpeckerCI enabled for the repository
2. Secret `codeberg_token` (a personal access token with `write:repository`
   and `read:misc` scopes)
3. Repository set to "Trusted" in WoodpeckerCI settings (Docker buildx)

## Artifacts

Each release produces one archive per platform plus a sha256 checksum of
each archive, uploaded alongside it — twelve assets in total:

| Platform | Architecture | Zip | Zip checksum |
|----------|--------------|-----|--------------|
| Linux | amd64 | `dingles-linux-amd64.zip` | `dingles-linux-amd64.zip.sha256` |
| Linux | arm64 | `dingles-linux-arm64.zip` | `dingles-linux-arm64.zip.sha256` |
| macOS | amd64 | `dingles-darwin-amd64.zip` | `dingles-darwin-amd64.zip.sha256` |
| macOS | arm64 | `dingles-darwin-arm64.zip` | `dingles-darwin-arm64.zip.sha256` |
| Windows | amd64 | `dingles-windows-amd64.zip` | `dingles-windows-amd64.zip.sha256` |
| Windows | arm64 | `dingles-windows-arm64.zip` | `dingles-windows-arm64.zip.sha256` |

Every zip contains the versioned binary (`dingles-<os>-<arch>-vX.Y.Z`,
with a `.exe` suffix on Windows) and a checksum file for that binary
(`dingles-<os>-<arch>-vX.Y.Z.sha256`). Verify a download by unpacking the
zip and running `sha256sum -c` inside it; verify the zip itself against its
checksum file with `sha256sum -c dingles-<os>-<arch>.zip.sha256`.

`scripts/build-dist.sh vX.Y.Z [outdir]` is the shared cross-build used by both
`publish.sh` and `release.sh`.

## Docker image

```
codeberg.org/mutablecc/dingles:latest
codeberg.org/mutablecc/dingles:vX.Y.Z
```