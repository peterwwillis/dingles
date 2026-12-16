---
summary: Every branch-mode write appends one JSON line (time, argv, directory, pid, build) to the git dir's dingles-audit.jsonl; local-only, never pushed, never fatal.
---

# 36. Branch mode keeps a command log outside the issue cache

Status: Accepted
Category: Storage

The incident could be explained from git but not diagnosed — "which command
emptied the working copy" was unanswerable, because branch mode has no
`events.jsonl` and `.dingles/` itself is what `git clean -xdf` deletes. Every
store write appends one JSON line (time, argv, directory, pid, build, event,
detail) to `$(git rev-parse --git-dir)/dingles-audit.jsonl`, which survives the
cache by living beside `HEAD`. It is local-only, never pushed, records commands
rather than ticket content, and a failure to write it never fails the command:
it explains the store, it is not the store. *(Implemented.)*
