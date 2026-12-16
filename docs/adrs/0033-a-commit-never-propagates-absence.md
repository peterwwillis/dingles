---
summary: A commit restores every branch issue the working copy lacks unless the removal ledger records a deliberate delete, and the condition warns as incomplete-issue-working-copy.
---

# 33. A commit never propagates the absence of an issue

Status: Accepted
Category: Storage

`refresh` already protects local work in one direction: a file that differs
from the last sync point is kept, never overwritten. The other direction needed
the same care — a working copy that is *missing* issue files the storage branch
has (a restored backup, a partially hydrated clone, a wiped cache) used to
publish that absence, and a single `--commit` deleted 92 of 124 tickets. A
missing file cannot say whether it was cleaned up or deliberately deleted, so
before writing a tree the commit restores every branch issue the working copy
does not have, and `delete`/`compact` record their removals in `state.json`
(`removed_paths`) so a deliberate delete still propagates. The condition is
surfaced as `incomplete-issue-working-copy` — a warning, because it is a
data-loss path — and never repaired silently. *(Implemented.)*
