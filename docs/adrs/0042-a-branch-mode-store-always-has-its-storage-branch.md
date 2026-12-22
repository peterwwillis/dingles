---
summary: A branch-mode store always has its storage branch, created with an empty parentless commit when there are no tickets yet; doctor verifies the branch exists after repairing it.
---

# 42. A branch-mode store always has its storage branch

Status: Accepted
Category: Storage

## Context

`init --mode branch` creates the storage branch as an empty parentless commit.
A repository whose config was edited to `storage_mode: branch` (or whose
storage branch was deleted) has no branch until something commits to it.

`doctor --fix --fix-branches` is documented to create the missing branch, but
with an empty `.dingles/issues` it reported success without creating anything:
the git commit helper skipped a parentless empty tree as "nothing to commit".
Doctor therefore kept reporting `missing-storage-branch` forever.

## Decision

A missing storage branch is created even when the issue working copy holds no
tickets. A commit with no existing branch records its tree, including an empty
one, as a parentless commit; the "unchanged tree is a no-op" rule applies only
when the branch already exists with the same tree. The branch repair checks
that the branch exists after committing and reports an error instead of
claiming success if it does not.

## Consequences

- `doctor --fix --fix-branches` and `dingles sync` on an empty working copy
  leave branch mode healthy, with the same empty parentless branch that
  `init --mode branch` creates.
- Repeating the commit against the existing empty branch does not add history.
- The `missing-storage-branch` finding now means the branch is absent, not
  "no tickets have been committed yet".
