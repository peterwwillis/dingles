---
summary: A commit states its added/removed counts and keeps the tip it shrinks as refs/dingles/backup/..., which is never pruned automatically.
---

# 35. A commit says what it changed and keeps what it shrinks

Status: Accepted
Category: Storage

The fatal commit in the 2026-11-11 incident was labelled `dingles: create issue
ding-da756679` and said nothing about the 92 tickets it deleted, so the message
now carries `issue files: added N, removed M` — the counts are the only part of
the history that describes a removal, and they are appended to whatever message
the command asked for. A commit that removes files first writes
`refs/dingles/backup/<branch>-<timestamp>` at the tip it replaces, so a removal
outlives a push, and refuses to remove anything if it cannot. Those refs are
**not** pruned automatically: the incident's damage spanned eight commits, and a
cleanup on the next add-only commit would have deleted the only surviving copy
a minute after it was saved. *(Implemented.)*
