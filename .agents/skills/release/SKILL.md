---
name: release
description: Version and release dingles — scripts/bump.sh tags a version with a changelog section; scripts/release.sh publishes a chosen version to Codeberg
---

## What I do

I help you version and release dingles. The two acts are separate:

- **Versioning** is `scripts/bump.sh`, run after a batch of commits or merged
  PRs. It derives the bump type from conventional commit subjects, writes the
  new `## vX.Y.Z (date)` section at the top of `CHANGELOG.md`, commits it,
  and tags it — locally only, nothing is pushed. It prompts interactively
  when a commit subject cannot be classified
  (`--non-interactive` aborts instead).
- **Releasing** is `scripts/release.sh vX.Y.Z`, run manually and only for
  versions you choose.

## Steps

### 1. Bump a version

1. Confirm the working tree is clean, you are on `main`, and local is in
   sync with `origin/main` (the script re-checks all of this).
2. Run `scripts/bump.sh` (in a terminal — it may prompt).
3. Show the user the derived bump and the new `CHANGELOG.md` section.
4. Tell the user the commit and tag are local; pushing is their call.

### 2. Release a version

1. Confirm the tag is already on origin (`git ls-remote --tags origin`)
   and `CHANGELOG.md` has a `## vX.Y.Z` section for it. The script never
   pushes — push the commit and tag yourself first if needed.
2. Confirm with the user before publishing.
3. Run:

```bash
scripts/release.sh vX.Y.Z
```

The script tests, builds, and publishes the Codeberg release with the
changelog section as the notes. It loads its Codeberg token from 1Password
itself (`CODEBERG_TOKEN_OP_ITEM` in `./.env`) — no token export needed.

### 3. Verify

- The release page: `https://codeberg.org/mutablecc/dingles/releases/tag/vX.Y.Z`
- Twelve assets attached: six `dingles-<os>-<arch>.zip` files and six
  matching `dingles-<os>-<arch>.zip.sha256` checksum files.
- Each zip contains the versioned binary and a sha256 checksum of that
  binary; spot-check one by unpacking the zip and running `sha256sum -c`
  inside it.

## Reference

- Release process docs: `RELEASING.md`
- CI pipeline: `.woodpecker/release-create.yaml` (a tag push builds
  artifacts; the publish step is manual-trigger only)
