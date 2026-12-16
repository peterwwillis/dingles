---
summary: Every operation is restricted to the ticket's owner; only assign and claim change the holder and --force is the takeover path.
---

# 13. Ownership is enforced almost everywhere

Status: Accepted
Category: Lifecycle

Every operation on a ticket is restricted to its owner, with two exceptions:
operations that change ownership (`assign`, `claim`), and anything that
genuinely cannot be attributed. Commenting on someone else's ticket is **not**
an exception. *(Settled: the guard is unconditional in `(*CLI).checkGuard` — it
runs for update (fields or comment), close, claim, dep add/remove and delete,
and the "an ordinary field edit is not a takeover" exemption is gone. `assign`
and `claim` stay guarded too; they are the commands that *change* the holder
and so they are the ones `--force` exists for. Attribution-free callers (a
library user with no identity, or `create`, whose ticket does not exist yet)
fall through `store.CheckOwnership`'s permissive default.)*
