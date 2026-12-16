---
summary: dep add checks existence, self-dependency and ownership; dep remove is idempotent; closed tickets stay editable.
---

# 21. `dep add` / `dep remove` validate and stay idempotent

Status: Accepted
Category: Dependencies and referential integrity

`dep add` verifies the parent exists (fails unless `--force`), catches
self-dependency explicitly, and checks ownership; `dep remove` is idempotent.
Closed tickets may still be edited and updated — closed is a state, not a lock.
*(Settled: a missing target is an error naming the ID and pointing at
`--force` and `allow_dangling_refs`; self-dependency is always an error,
`--force` included; `dep remove` of an absent edge is a successful no-op that
does not touch the ticket's version. The lock is gone everywhere: a closed
ticket accepts edits, comments, and dependency changes without `--force` and
stays closed.)*
