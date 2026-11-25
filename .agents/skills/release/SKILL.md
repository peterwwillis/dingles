---
name: release
description: Version and release dingles — scripts/publish.sh cuts a local candidate, gates it in an isolated worktree, builds manifests, publishes refs atomically and verifies every Codeberg asset by content
---

## What I do

I help you version and release dingles. Shipping a version is **one command**:

```bash
scripts/publish.sh
```

It converges instead of stepping through a sequence: git refs and the Codeberg
API are the only state, so re-running it after a crash, a locked 1Password
session, a failed gate or a half-finished upload continues where it stopped and
never publishes anything twice.

I never claim more than the implementation verifies. A release can half-ship —
the forge and git are separate systems — but a partial result is detectable, no
published ref or asset is silently overwritten, a retry cannot mix artifact
generations, and unknown remote state never looks like absence.

## Steps

### 1. Ask first

1. Run `scripts/publish.sh --plan` — it changes nothing and prints the ordered
   plan: the version it would cut, the commits it covers, any back-fills or
   incomplete releases to complete, and the gate/artifact/push/publication steps.
2. If the plan exits **2**, part of the plan is unknown (no token, unreachable
   remote, or `--no-fetch`). Say so; do not present it as a complete plan.
3. Show the user the plan and confirm before publishing. `Nothing to publish`
   means stop.

### 2. Publish

```bash
scripts/publish.sh
```

The one interaction it may need is a 1Password biometric prompt for the
Codeberg token (`CODEBERG_TOKEN_OP_ITEM` in `./.env`, which is parsed as data and
never executed); it asks for that *before* any build and stops with an actionable
message when 1Password is locked.

Order: audit (clean tree, not behind origin, release commits have tags on origin,
changelog sections exist, forge state known) → cut the candidate locally →
`make build` and the artifact build in a throwaway `git worktree` at that exact
commit → expected manifest → atomic ref push and re-read → create/reconcile the
release → verify or upload every asset → publish the manifest last → re-read and
verify the whole set by content.

### 3. Statuses matter

| Exit | Meaning |
|------|---------|
| `0` | every requested check completed and everything is synchronized |
| `1` | every check completed and found pending work or drift |
| `2` | at least one check could not be completed; the result is unknown |

`--check` names what it did not inspect. The warn-only `pre-push` hook runs
`--check --no-fetch` and never blocks, whatever the status.

### 4. Drift and failures

- `scripts/publish.sh --repair` — create/push missing tags for existing release
  commits, and complete releases that are missing assets.
- `scripts/publish.sh --retrofit` — complete a release published before the
  manifest existed. The published bytes are downloaded and their checksums
  verified; the record is the one already recorded if it verifies against them,
  otherwise one written from those bytes with `"provenance": "retrofit"` (no
  gate, no toolchain claimed). Refs and release notes are untouched.
- `scripts/publish.sh --only vX.Y.Z` — publish one already-cut version; it never
  cuts a new one and refuses a tag that is not a release commit.
- `scripts/publish.sh --no-publish` — cut, gate and push the refs, then stop.

Immutable by design: it never force-pushes, never moves or deletes a tag and
never overwrites a published asset. A mismatch is drift to report. A failing gate
leaves the candidate local; the rerun resumes it.

### 5. Verify

- The release page: `https://codeberg.org/mutablecc/dingles/releases/tag/vX.Y.Z`
- **Thirteen** assets: six `dingles-<os>-<arch>.zip`, six `.zip.sha256`, and
  `dingles-manifest.json` (published last)
- `dist/manifests/vX.Y.Z.json` is the local copy of the published manifest; the
  published one is the durable record
- A manifest whose assets carry `bytes` instead of `size` is an old record; the
  readers accept both and `--retrofit` rewrites the key, never the values

## Gate and toolchain

`make build` is the gate (`scripts/gate.sh`): gofmt, `go vet`, unit,
integration and e2e tests, then the binary — all inside the digest-pinned image
in `scripts/docker/test.Dockerfile`. Each test layer is checked by
`tools/testjson`, so a skipped test not listed in `scripts/test-skip-allowlist.txt`
(and a layer with no test events) fails the gate. Missing Docker or the image is a
hard failure with setup instructions; there is no host-toolchain fallback.

Artifacts are cross-built inside the same pinned image, and the manifest records
its id.

## Commit convention

One policy, `scripts/lib/commit-policy.sh`, shared by the commit hook and the
planner. Install once per clone: `scripts/install-hooks.sh` (also installs the
warn-only `pre-push` hook).

| Subject | Bump |
|---------|------|
| `feat:` / `feat(scope):` | minor |
| `fix:` / `fix(scope):` | patch |
| `chore:` `docs:` `refactor:` `test:` `ci:` `build:` `perf:` `style:` `revert:` | patch |
| any recognised type with `!` (e.g. `feat!:`, `docs!:`) | major, requires a `BREAKING CHANGE:` paragraph |

Non-empty scope when parentheses are used; git-generated subjects and the exact
`chore: release vX.Y.Z` form are skipped; anything else is an error, never a
guessed patch.

## Reference

- Release process docs: `RELEASING.md`
- Shared helpers: `scripts/lib/publish-common.sh`, `scripts/lib/commit-policy.sh`
- Gate: `scripts/gate.sh`, `scripts/docker/test.Dockerfile`, `tools/testjson`
- Cross-build: `scripts/build-dist.sh vX.Y.Z [outdir]`
- Local proof: `integration/release_scripts_test.go`,
  `integration/release_faults_test.go`, `integration/commit_policy_test.go`
  (temporary repos, a local bare origin, a fake forge — never the real Codeberg)
