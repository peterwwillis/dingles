---
summary: doctor --fix restores the files nothing accounts for, never rewrites a file still on disk and never resurrects a recorded removal.
---

# 34. `doctor --fix` repairs the incomplete working copy

Status: Accepted
Category: Storage

The removal ledger is what makes the repair safe. Declining it (as decision 33
first did) is a half-repair: the commit path protects the branch, but the
command a user runs to fix drift said nothing about the one dangerous
difference it reports. The three files the repair must tell apart — lost,
edited locally, removed on purpose — are identical on disk and differ only in
what this working copy did, so the ledger, not the disk, decides: restore the
files nothing accounts for, never rewrite a file that is still there, never
resurrect a recorded removal (its ledger entry stays, so the next commit still
propagates the delete). *(Implemented.)*
