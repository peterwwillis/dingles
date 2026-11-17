---
name: release
description: Version and release dingles — scripts/publish.sh cuts the version, gates, builds and publishes everything pending to Codeberg in one idempotent run
---

## What I do

I help you version and release dingles. Shipping a version is **one command**:

```bash
scripts/publish.sh
```

It converges instead of stepping through a sequence: git refs and the Codeberg
API are the only state, so re-running it after a crash, a locked 1Password
session or a half-finished upload continues where it stopped and never
publishes anything twice.

## Steps

### 1. Ask first

1. Run `scripts/publish.sh --plan` — it changes nothing and prints exactly what
   would be cut and published.
2. Show the user the plan (next version, the commits it covers, any back-fills)
   and confirm before publishing. If the plan says `Nothing to publish`, say so
   and stop.

### 2. Publish

```bash
scripts/publish.sh
```

The one interaction it may need is a 1Password biometric prompt for the
Codeberg token (`CODEBERG_TOKEN_OP_ITEM` in `./.env`); it asks for that
*before* any build, and dies with an actionable message when 1Password is
locked. Nothing is changed in that case.

What it does, in order: audit (clean tree, synced main, release commits have
tags on origin, changelog sections exist) → read the token → cut
(`CHANGELOG.md` section, `chore: release vX.Y.Z` commit, annotated tag) →
push main + tag → `make build` on the tagged tree → six cross-builds → create
or reuse the Codeberg release → upload only the missing assets → verify all
twelve → write `dist/manifests/vX.Y.Z.json`.

### 3. Drift and failures

- `scripts/publish.sh --check` — exit 1 when something is pending or drifted
  (the warn-only `pre-push` hook runs the same check).
- `scripts/publish.sh --repair` — create/push missing tags for existing release
  commits and upload missing release assets, then report.
- `scripts/publish.sh --only vX.Y.Z` — publish one already-cut version.
- `scripts/publish.sh --no-publish` — cut and push only.

It never force-pushes, never moves or deletes a tag, never overwrites an
existing asset, and refuses to publish from a dirty tree, an unsynced `main`,
or a failed gate (`dist/gate-vX.Y.Z.log`).

### 4. Verify

- The release page: `https://codeberg.org/mutablecc/dingles/releases/tag/vX.Y.Z`
- Twelve assets: six `dingles-<os>-<arch>.zip` and six `.zip.sha256`
- Manifest: `dist/manifests/vX.Y.Z.json` (commit, release id, asset hashes)

## Commit convention

`scripts/hooks/commit-msg` rejects anything the tooling cannot classify, so
publishing never guesses a bump. Install once per clone:
`scripts/install-hooks.sh`. It also installs the warn-only `pre-push` hook.

| Subject | Bump |
|---------|------|
| `feat:` / `feat(scope):` | minor |
| `fix:` / `fix(scope):` | patch |
| any type `!` (e.g. `feat!:`, needs a `BREAKING CHANGE:` paragraph) | major |
| `chore:` `docs:` `refactor:` `test:` `ci:` `build:` `perf:` `style:` `revert:` | patch |

## Reference

- Release process docs: `RELEASING.md`
- Shared helpers: `scripts/lib/publish-common.sh`
- Cross-build: `scripts/build-dist.sh vX.Y.Z`
- CI pipeline: `.woodpecker/release-create.yaml` (a tag push builds artifacts;
  the publish step is manual-trigger only)