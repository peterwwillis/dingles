# Release Process

This document describes how versions and releases of dingles are made. It
describes what the local tooling actually does and checks; where a guarantee is
weaker than it sounds, it says so.

## The one command

```bash
scripts/publish.sh
```

That is the whole local release process. It audits the repository, cuts a local
candidate, gates and builds it in an isolated worktree, publishes the refs,
creates or reconciles the GitHub release, verifies every asset by content, and
publishes a manifest last. It takes no arguments and asks no questions, and it
reads its credential before doing any work.

It converges rather than stepping through a script: **git refs and the forge API
are the only state.** Running it again after a crash, a missing token,
an interrupted upload or a failed gate continues from where the last run stopped
and never publishes anything twice.

| Command | What it does |
|---------|--------------|
| `scripts/publish.sh` | cut and publish everything pending |
| `scripts/publish.sh --plan` | print what would happen, in order; changes nothing |
| `scripts/publish.sh --check` | report pending work and drift (exit 0/1/2, below) |
| `scripts/publish.sh --repair` | fix drift it can: create/push missing tags, complete missing releases |
| `scripts/publish.sh --retrofit` | record the completion manifest for releases published before manifests existed; cuts, moves and uploads nothing else |
| `scripts/publish.sh --only vX.Y.Z` | publish one already-cut version (never cuts a new one) |
| `scripts/publish.sh --no-publish` | cut, gate and push the refs, then stop |
| `scripts/publish.sh --no-fetch` | do not touch the network; remote state is reported as unknown |

`make publish`, `make release-plan`, `make release-check` and `make bump` wrap
the same script.

## Statuses

`--check` and `--plan` are used by the pre-push hook and by CI, so their exit
statuses are a stable contract:

| Exit | Meaning |
|------|---------|
| `0` | every requested check completed and everything is synchronized |
| `1` | every check completed and found pending work or drift |
| `2` | at least one check could not be completed, so the result is unknown |

`--check` names every remote check it did not inspect and why ("remote refs: not
inspected (--no-fetch)", "GitHub release state: no token available"). `--plan`
still prints the local plan but labels remote-dependent steps **unknown** and
exits 2 rather than pretending to be a complete publication plan.

The warn-only `pre-push` hook runs `--check --no-fetch` and never blocks a push,
whatever the status.

## Remote state is present, absent or unknown

Only a **confirmed absence** authorizes a create or an upload. Every remote
question has three answers:

- **present** — a successful response was validated (a release must have an
  integer `id` and a well-formed `assets` array; each asset must have a name and
  an integer size).
- **absent** — the forge specifically said `404`.
- **unknown** — anything else: auth failure, DNS/network error, timeout,
  unexpected status, truncated or invalid JSON, missing fields.

Publishing stops before the relevant mutation when state is unknown. An empty
release id means "no release", never "the request failed".

## What happens, in order

For a new version:

1. **Audit.** Clean tree, not behind `origin/main`, every release commit on the
   published main line has its tag (locally and on origin, compared by peeled
   commit), its `## vX.Y.Z` changelog section exists, and the forge state of
   every tag at or above `PUBLISH_FLOOR` is known.
2. **Candidate.** The changelog section, `chore: release vX.Y.Z` commit and
   annotated tag are created **locally**. Nothing is pushed. An unpublished
   candidate from an interrupted run is recognised and resumed instead of cutting
   a second version.
3. **Isolated gate.** The exact candidate commit is materialised in a throwaway
   `git worktree` and `make build` runs there. The developer's checkout is never
   checked out to a tag, so untracked or modified files cannot reach the gate,
   and an abnormal exit cannot leave it detached.
4. **Artifacts and manifest.** The six archives and their checksums are built
   from that same worktree, into `dist/vX.Y.Z/`, and the expected-artifact
   manifest records the version, commit, toolchain and every asset's name, size
   and sha256.
5. **Refs.** `main` and the tag are pushed together with `git push --atomic`, and
   both are then re-read from origin and compared by exact commit. If the server
   refuses atomic pushes, the script does not fall back to a two-step push: it
   re-reads the remote and reports exactly which ref changed.
6. **Release object.** Created only on a confirmed absence. An existing release
   is patched with the changelog body; a failed patch stops the run, because a
   release whose notes could not be reconciled has not converged.
7. **Assets.** Every expected asset is uploaded if missing, and then the complete
   remote set is downloaded and hashed against the manifest — including assets
   that were skipped because they already existed. The manifest is uploaded
   **last** as the completion record, and re-read like any other asset.

A previously published tag that is missing its release (or is incomplete) uses
the same gate/build/verify path. Its refs are never moved.

## Sequences that cannot be globally atomic

The forge API and git refs are separate systems, so "a release cannot half-ship"
is not a claim this tooling makes. What it does guarantee:

- a new version's **gate and artifacts are checked before its refs exist on the
  server**;
- published refs and assets are **immutable**: a mismatch is drift to report,
  never permission to force-push, move a tag, delete or overwrite;
- a rerun **cannot mix artifact generations**, because every asset is bound to
  the manifest recorded before the first upload;
- an interrupted run leaves either a resumable candidate (local only) or a
  release that the next run completes after verifying what is already there;
- unknown remote state never looks like absence.

## Artifacts, staging and resume

| Asset | What it is |
|-------|------------|
| `dingles-<os>-<arch>.zip` (6) | archive with the versioned binary and its `.sha256` |
| `dingles-<os>-<arch>.zip.sha256` (6) | checksum of that archive |
| `dingles-manifest.json` (1) | completion record: version, commit, toolchain, and name/size/sha256 of the twelve above |

Thirteen assets in total. The manifest is published last and is **immutable**:
on a rerun it is compared, not regenerated.

Staging lives at `dist/vX.Y.Z/` and survives a rerun:

- staging and manifest agree → those exact bytes are reused (a rebuild is not
  guaranteed to produce the same zip);
- staging and manifest disagree while the release has assets → the run **fails**.
  The staged bytes contradict immutable published ones, so recovering them (or
  cutting a new version) is the only safe answer;
- staging is gone and the release is already published → the **published bytes
  are adopted**: they are downloaded into `dist/vX.Y.Z/`, every checksum file is
  checked against the archive it is published next to, and the record is the one
  already recorded (locally or on the forge) if it verifies against those bytes.
  A rebuild is never passed off as the published artifact, because it cannot
  reproduce it;
- staging is gone and the release is confirmed empty → build fresh.

### Releases that predate the manifest

A release published before the manifest existed has its twelve assets and no
completion record, so `--check` reports it as incomplete. `--retrofit` completes
it without rebuilding: the published bytes are downloaded, each checksum is
verified against its archive, and if no recorded manifest exists the record is
written from those bytes with

```json
"provenance": "retrofit",
"retrofit": { "observed_from": "published release assets", "note": "…" }
```

It claims no gate and no toolchain, because those facts are gone — the record
attests the published set, not a build. An older record that stores the size
under `bytes` is rewritten to the current `size` key with its values untouched;
the readers accept both. The retrofit refuses a set that is missing an asset or
carries one nothing accounts for, and it never touches refs or release notes.

`dist/manifests/vX.Y.Z.json` is a copy of the published manifest, kept for local
diagnosis. It is not the durability guarantee: the published one is.

Checksums detect corruption. They do **not** authenticate the publisher; signing
and provenance are future work.

## Commit convention, enforced at commit time

One policy, implemented once in `scripts/lib/commit-policy.sh` and shared by the
commit hook and the release planner. `scripts/hooks/commit-msg` rejects anything
the tooling cannot classify, so publishing never has to guess or ask. Install it
once per clone:

```bash
scripts/install-hooks.sh        # sets core.hooksPath=scripts/hooks
```

| Subject | Bump |
|---------|------|
| `feat:` / `feat(scope):` | minor |
| `fix:` / `fix(scope):` | patch |
| `chore:` `docs:` `refactor:` `test:` `ci:` `build:` `perf:` `style:` `revert:` | patch |
| any recognised type with `!` (e.g. `feat!:`, `docs!:`) | major, and it requires a `BREAKING CHANGE:` paragraph |

A scope must be non-empty when parentheses are present; `feat(): x` is malformed,
not implicitly unscoped. Merge commits, `Revert …`, `fixup!`, `squash!` and
`amend!` are skipped (git generated them), and so is the exact
`chore: release vX.Y.Z` form. Anything else is an error at commit time and a
fatal error at release time — never a guessed patch.

The installer also adds a **warn-only `pre-push` hook**: pushing `main` prints
what is still unpublished. It never blocks.

## Version baseline

The next version is derived from the highest stable `vX.Y.Z` tag **reachable from
`origin/main`**, not from whatever tags happen to exist in the clone:

- malformed release-looking tags (`v2.6`, `v2.6.0.0`) are reported and ignored;
- a local-only tag that is not a valid resumable candidate is drift;
- a tag on an unrelated branch is outside the single-main-line policy: reported,
  and the run stops for an explicit operator decision;
- a local tag and origin's tag for the same version must name the same commit
  (compared peeled, so an annotated tag object never looks different from the
  remote's representation).

Versions are compared component by component, not with `sort -V`.

## Credentials

The token is the GitHub API token, and it is not stored in the repository. It is
resolved in this order:

1. `GITHUB_TOKEN` from the environment
2. `GH_TOKEN` from the environment
3. `gh auth token` — the token the GitHub CLI already holds

When none of the three gives a token the publisher says so and stops before any
build. `./.env` is still read and **parsed as data** (`KEY=VALUE` lines), never
executed, but it holds no secret.

The token itself never appears in a process argument, an environment variable of
a child process, a URL, a log line or an error. It is written to a `0600` curl
config file and passed with `--config`; shell tracing is disabled while a token is
in scope, and error messages carry the endpoint, the HTTP status and the forge's
`message` field only. The temporary credential file is removed on exit.

`--check`/`--plan` resolve the token without prompting; if it is unavailable they
report the release state as **unknown**, not clean.

## The local gate

`make build` is the gate, and it runs everything the release process requires:

```bash
make build     # scripts/gate.sh
```

All of it runs inside the pinned test image
(`scripts/docker/test.Dockerfile`, pinned by digest with pinned packages):

1. `gofmt` — no file may need formatting
2. `go vet ./...` — required static analysis, always run
3. unit tests (`internal/...`, `cmd/...`)
4. integration tests (`integration/...`)
5. e2e tests (`e2e/...`)
6. the binary build

Each layer runs with `-json` through `tools/testjson`, which fails the gate on a
**skipped test that is not in `scripts/test-skip-allowlist.txt`** and on a layer
that produced no test events at all. A green `make build` therefore means the
required tests ran. The allowlist is short by design; "git is not installed" is
not a reason, because the image has git.

Missing prerequisites are hard failures with instructions: no fallback to the host
Go toolchain, no per-run `apk add`, and no network access beyond the documented
first build of the image. The image id is printed by the gate and recorded in the
release manifest.

`make test-unit`, `make test-integration` and `make test-e2e` run one layer
without skip enforcement, for a quick loop during development. `make
test-unit-offline` runs the no-git smoke image, which is not the gate.

## Lower-level commands

`scripts/publish.sh` supersedes the two older helpers, which still work when you
deliberately want to stop halfway:

```bash
scripts/bump.sh                # changelog section + release commit + tag, nothing pushed
scripts/release.sh vX.Y.Z      # publish one already-cut version (tag must be on origin)
```

`scripts/build-dist.sh vX.Y.Z [outdir]` is the shared cross-build; by default it
builds inside the same pinned image the gate uses (`DINGLES_BUILD_IN_DOCKER=0`
uses the host toolchain instead, and the manifest records that).

## CI as a thin wrapper

CI is not the release mechanism here; this repository's local tooling is. If CI
is used, the principle is:

> authenticate, check out the intended source, choose an explicit version/mode,
> invoke the same local core publisher, retain its persistent local state under a
> configured volume where appropriate, and attest/export the result. Do not
> duplicate version selection, asset enumeration or verification.

Hosted CI's persisted materialized state is not automatically the same as a
developer's local working cache, and local and CI pipelines drift when they
reimplement each other. A future CI release should call these scripts rather than
repeat them.

The checked-in Woodpecker pipelines are unchanged by this process: on a tag push
they run `go vet`, the test layers and the artifact builds in CI images of their
own, and the publishing step is manual-trigger only. They are not the local
publisher and are not verified against it here.

The published container images (`codeberg.org/mutablecc/dingles`, `:latest` and
`:vX.Y.Z`) come from the same `Dockerfile` builds and are unaffected by the
publisher changes.

## Reproducible local retries

The failing paths are covered by local tests
(`integration/release_scripts_test.go`, `integration/release_faults_test.go`)
that use a temporary repository, a local bare `origin` and a fake release host:

- interrupted upload (server committed, client saw a failure) → rerun verifies
  the surviving bytes and completes the release without a second generation;
- truncated artifact → checksum mismatch stops the run with refs untouched;
- gate failure → nothing published, the local candidate stays, the rerun resumes
  it;
- corrupted published asset → reported, never overwritten;
- unknown forge state → nothing created or uploaded;
- local-only tag, tag on an unrelated branch, malformed tag → reported as
  described above;
- `--only` pointing at a non-release commit, or at a version that does not exist
  → refused before anything is built.
