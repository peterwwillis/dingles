---
summary: Branch-mode reads compare content addresses (tree entries and file hashes) and overlay a local parsed index cached in the git common directory by commit SHA; invalid entries rebuild from git and no write path reads the index.
---

# 37. Branch-mode reads compare content addresses and use a local parsed index

Status: Accepted (implemented)
Category: Storage

## Context

In branch mode, every command loads the entire ticket store several times. On a
repository with 8 000 tickets, `list` takes 1.65 s and `claim` 2.46 s; the cost
grows in a straight line with the ticket count, plus a fixed ~65 ms per read
command and ~100 ms per write command.

The measured cost of one `list` at 8 000 tickets (1.65 s):

- 4 full reads of the `issues` branch (`ls-tree` + `cat-file --batch` over every
  blob): ~0.44 s — refresh baseline, refresh current, health's missing-file
  check, and `HasPendingChanges`;
- parsing every ticket JSON twice (the health check runs on every command, then
  the command parses again): ~0.42 s;
- reading or stating the working copy 3-4 times: ~0.30 s;
- 24 git processes (42 for a write command): ~0.10 s.

A write command reads the branch 7 times. The cost is not tied to the
`in_progress` status; it grows with the total ticket count and with the number
of commands many worktrees or agents run.

Every option here must keep the storage rules from ADRs 33-36: the storage
branch is the only complete copy, a missing file is never propagated as a
deletion, health is read-only, and no derived data may be trusted as truth.

## Decision

### 37.1 Compare by content address and fetch content only to write

`git ls-tree` already returns each path with the SHA of its content. So the
store compares hashes and reads blob content only for files it is about to
write.

- `internal/git` gains a `Tree` value (path → blob SHA), `TreeOf(commit, dir)`
  built from `ls-tree`, `HashFiles(paths)` built from `git hash-object` (so
  git's object format, sha1 or sha256, is never re-implemented in Go), and
  `CommonDir()` from `git rev-parse --path-format=absolute --git-common-dir`.
  Blob content uses the existing `cat-file --batch` path, called lazily.
- `refresh` resolves the branch tip once and is a no-op when the tip equals
  `synced_tip` (except when the working copy is fresh). Refresh only ever
  applies new branch content; it never repairs missing files and never changes
  local edits, so the same tip means there is nothing to apply.
- When the tip moved, the baseline is the tree of `synced_tip` and the current
  state is the tree of the tip. `applySnapshot` compares local file hashes with
  those trees and fetches **only the blobs it writes** (normally one file) in
  one `cat-file` call.
- `missingFromWorkingCopy` needs only names and `os.Stat`, never content: it
  uses the tree entries.
- `HasPendingChanges` compares tree SHAs with local file hashes.
- `Commit` uses the same tree for the before-state and the added/removed
  counts, and `restoreMissingFromBranch` fetches only the blobs it restores.
- A per-process memo of trees, keyed by commit SHA, removes duplicate
  `ls-tree` calls within one command. No package globals; no memo keyed by a
  mutable ref name.

### 37.2 A local parsed index keyed by commit

A parsed summary of the tickets at one commit is cached in the git common
directory:

```
$(git rev-parse --path-format=absolute --git-common-dir)/dingles/index/<commit>.json
{
  "schema_version": 1,
  "commit": "<full hex sha>",
  "entries": [ { "path": "<repo-relative path>", "issue": { ...the ticket... } } ],
  "problems": [ { "path": "<repo-relative path>", "problem": "is not a valid issue file; ..." } ]
}
```

- The key is the immutable commit SHA. The entry is a pure function of that
  commit, so it cannot go stale; a new tip is a new key. The commit string is
  validated as hex before it is used as a filename.
- The entry carries the whole ticket, not only the fields the views read. This
  is the one place the implementation departs from the original sketch: the
  same `ListIssues` result feeds `list --format json` (a published shape that
  includes description and comments), the merge conflict check (which compares
  `hash`) and reference repairs (which rewrite a ticket back, so dropping a
  field would lose it). Entries are written compact, with no indentation; the
  win is one file read and parse per command instead of one per ticket twice,
  plus no blob streaming.
- It lives in the git common directory: shared across worktrees, outside the
  working copy, survives `git clean -xdf`, never committed and never pushed.
- Every read validates it: it parses, `schema_version` matches, `commit`
  matches the filename, and the entry path set equals the `ls-tree` path set of
  that commit. Any failure is a **miss**: rebuild from git, write atomically,
  use the result. Never an error to the user.
- Writes are made to a temp file in the same directory and renamed into place.
  Concurrent builders of the same commit produce the same bytes, so no lock is
  needed. A failed cache write is ignored; the command still uses the rebuilt
  in-memory result.
- Cleanup is best-effort after a write: entries older than a fixed age are
  removed. Deleting an entry is always safe because it is derivable, and
  deleting an open file is safe on POSIX.
- **No write path reads the index.** `Commit` builds the tree from the working
  copy and keeps the restore/removal guards unchanged.

### 37.3 Local work is overlaid fresh, never cached

The view of the store is the index entries overlaid with the working copy,
computed on every command:

- local file hash equals the tree blob SHA → use the index entry, do not parse
  the file;
- local file differs, or exists on disk but not in the tree → parse that one
  file;
- a tree file absent on disk → keep today's behaviour: omit it and let the
  existing `incomplete-issue-working-copy` finding warn. No new meaning is
  given to a missing file.

The overlay uses hashing, not mtime or size hints; a stat fast-path is
deliberately deferred (see Alternatives).

### 37.4 One view per process, shared by the health check and the command

The command and the per-command storage-health check read the same computed
view. `Health` and `ListIssues` therefore parse the store once per process, not
twice. A write in the process invalidates the view, so a write-then-read command
cannot see old data.

### Rules stay in one place

Index entries are converted to `*types.Issue` before any rule sees them.
`buildReadyReport`, `countIssues`, `issueFindings` and the health table stay the
single implementations. `commands`, the `Store` interface and the JSONL store
are untouched; the index is an unexported detail of `BranchStore`.

## Alternatives considered

- **Store an index file on the storage branch, committed with the tickets.**
  Rejected: it doubles the ticket representation in the store, and a commit
  rewrites a large blob every time. A local derived cache has neither problem.
- **Cache blob contents in `.git/dingles/`.** Rejected: git already stores
  blobs content-addressed; a copy duplicates state, needs its own cleanup rule
  and becomes a trust boundary for no gain.
- **Trust mtime and size as a fast path (the way git's own index does).**
  Deferred: it has "racy clean" rules and a lost valid change is a wrong view.
  Hashing local files first is simple and correct; add the stat hint only if
  hashing is measured to be the remaining bottleneck.
- **Store the parsed index in `.dingles/state.json` or beside the working
  copy.** Rejected: that file is per worktree and inside the cache that
  `git clean -xdf` deletes; the common git directory is shared and survives.
- **Call `git gc --auto` from every commit.** Rejected for now: dingles commits
  with plumbing so git's own auto-gc never runs, but `gc` repacks the whole
  repository (code and issues share one object store) and the measured benefit
  came mostly from a synthetic repository. `git gc` remains the user's call.

## Consequences

- `list`, `ready`, `stats`, `show` and the per-command health check stop
  streaming every blob and stop parsing every ticket file twice. `show` and
  single-ticket writes stay small; the table views become much faster and pay
  mostly a hash pass over local files plus one compact index parse.
- Measured end-to-end (CLI built from this tree, AMD Ryzen 7 PRO 7840U, warm
  index cache, 3 runs, seconds per command):

  | tickets | `list` before | `list` after | `claim` before | `claim` after | `ready` after | `show` after |
  |---|---|---|---|---|---|---|
  | 110  | 0.09 | 0.038 | 0.17 | 0.077 | 0.042 | 0.037 |
  | 1 000 | 0.28 | 0.117 | 0.54 | 0.261 | 0.118 | 0.110 |
  | 4 000 | 0.86 | 0.378 | 1.28 | 0.868 | 0.380 | 0.353 |

  "Before" is the recorded baseline from this ADR's Context. A read command
  with an unchanged tip now runs 16 git processes and no `cat-file` at all
  (was 24 processes and four whole-branch snapshots); `claim` runs 30–32
  processes through the same commit guards.
- The remaining linear cost is reading and hashing local ticket files and
  parsing the one index file. Ticket count no longer multiplies the work. The
  next candidate, deliberately not built here, is the stat fast path (mtime and
  size hints) from the Alternatives if hashing proves the largest share.
- New failure surface is limited to a derived cache with a validation-and-miss
  path, atomic writes, and a fallback to the full read. A wrong cache can slow
  a command; it cannot hide or invent a ticket, because its entries are checked
  against `ls-tree` of the same commit.
- A field-level bug in the index builder would not be caught by validation, so
  equivalence tests against a forced miss are mandatory, not optional.

## Tests required

- unit tests for `TreeOf`, `HashFiles`, `CommonDir`, including paths with
  spaces/unicode and missing files;
- a test that a lost working-copy file and a local edit are treated exactly as
  before (restore-before-commit, removal ledger, backup ref, commit delta);
- an index/full-read equivalence test for `list`, `ready`, `stats` and health
  findings on tickets with every field populated, asserting identical output;
- a corruption matrix: missing file, truncated file, invalid JSON, wrong
  `schema_version`, wrong commit, entry path set differing from `ls-tree` → all
  fall back and rebuild; an unwritable cache directory never fails a command;
- concurrent index builders and cleanup of old entries;
- a git process-count guard per command and benchmarks at 1 000 and 4 000
  tickets so the read shape cannot silently regress.

## Implementation tickets

- `ding-2a33822f` — git: add tree listing, file hashing and common-dir helpers
- `ding-937e64ee` — store: compare tickets by content address and skip
  unchanged refresh (depends on `ding-2a33822f`)
- `ding-f7527807` — store: cache the parsed ticket index in the git common
  directory (depends on `ding-937e64ee`)
- `ding-a03125e4` — bench: measure and guard branch-mode read speed (depends on
  `ding-937e64ee`, `ding-f7527807`)
