---
name: release
description: Issue a new dingles release — generate changelog, bump version, trigger Woodpecker CI for build, tag, and Codeberg release
---

## What I do

I walk you through releasing a new version of dingles. The process:
1. Generate a changelog and determine the next version from conventional commits
2. Review and confirm the version bump with you
3. Commit and push changes to main
4. Trigger the Woodpecker CI release-create pipeline (builds, tags, publishes)

## Steps

### 1. Pre-checks

Run these checks before starting:

- Verify the working tree is clean (`git status`)
- Verify we are on the `main` branch
- Verify local is up to date with remote (`git fetch && git status`)
- If there are uncommitted changes, ask the user what to do with them

### 2. Preview the release

Run the changelog generator to see what version would be released:

```bash
./scripts/generate-changelog.sh
```

This outputs the last tag, the next version, and the bump type to stderr, and writes:
- `dist/CHANGELOG.md` — the generated changelog
- `dist/VERSION` — the next version string (e.g., `v1.3.0`)

Show the user:
- The current version (latest git tag)
- The proposed next version
- The bump type (major/minor/patch)
- The changelog contents from `dist/CHANGELOG.md`

Ask for confirmation before proceeding. If the user wants a different version, they can adjust commits and re-run.

### 3. Commit and push

If there are any uncommitted changes (including the generated `dist/` files if tracked):
- Stage and commit them
- Push to `origin/main`

If the working tree is clean, just push any unpushed commits.

### 4. Trigger Woodpecker CI

**Option A: API call** (if `WOODPECKER_URL` and `WOODPECKER_TOKEN` environment variables are set):

```bash
curl -s -X POST \
  -H "Authorization: Bearer ${WOODPECKER_TOKEN}" \
  "${WOODPECKER_URL}/api/repos/mutablecc/dingles/pipelines?event=manual"
```

Verify the response indicates the pipeline was created.

**Option B: Manual trigger** (if env vars are missing):

Tell the user to:
1. Go to their WoodpeckerCI instance
2. Select the `dingles` repository
3. Click "New Pipeline"
4. Select the `release-create` workflow
5. Click "Start Pipeline"

### 5. Verify

After the pipeline completes, guide the user to verify:
- The new tag exists: `git fetch --tags && git tag -l 'v*' | sort -V | tail -5`
- The Codeberg release page has all 6 binary artifacts
- The Docker image is available at `codeberg.org/mutablecc/dingles:vX.Y.Z`

## Reference

- Release process docs: `RELEASING.md`
- Changelog script: `scripts/generate-changelog.sh`
- CI pipeline: `.woodpecker/release-create.yaml`
- Version is injected at build time via `-ldflags "-X main.version=$VERSION"` (not hardcoded)
