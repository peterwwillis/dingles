# Making branch-mode commands faster — implementation options

**Status:** proposal, nothing implemented. Measurements were taken against the
v2.6.0 code paths on synthetic repositories with the same layout as a real one.

This document describes how each option would be built, where the seam goes,
what can go wrong, and which patterns must be refused. It exists so the ideas
can be judged before any code is written.

---

## 1. The cost in numbers

A branch-mode command costs time in a straight line with the ticket count:

| tickets | `list` / `ready` | `claim` / `assign` |
|---|---|---|
| 110 | 0.09 s | 0.17 s |
| 1 000 | 0.28 s | 0.54 s |
| 4 000 | 0.86 s | 1.28 s |
| 8 000 | 1.65 s | 2.46 s |

There is also a fixed ~65 ms per read command and ~100 ms per write command.

What one `list` does at 8 000 tickets (1.65 s):

| work | cost |
|---|---|
| 4 full branch snapshots (`ls-tree` + `cat-file --batch` over every blob) | ~0.44 s |
| parse every issue JSON twice (health check, then the command) | ~0.42 s |
| read / stat the working copy 3-4 times | ~0.30 s |
| 24 git processes (42 for a write) | ~0.10 s |
| rest (allocations, sorting, process start-up) | ~0.40 s |

The four snapshots are: refresh baseline, refresh current, health's
"missing from working copy" check, and `HasPendingChanges`. A write command
adds `Commit`'s before-snapshot, `restoreMissingFromBranch`'s snapshot, and a
final `HasPendingChanges` (7 snapshots, 42 git processes).

Two other facts that matter:

- **Loose objects double the cost.** 4 000 tickets took 1.54 s with loose
  objects and 0.86 s after `git gc`. dingles commits with `commit-tree` and
  `update-ref`, so git's automatic gc never runs; the repository only grows.
- **The `in_progress` status has no special cost.** 2 000 all-in-progress took
  0.80 s, 2 000 mixed took 0.78 s. What costs more with "many in progress" is
  many agents or worktrees running commands, each repeating the full work.

---

## 2. Rules every option must keep

These come from the design decisions and the 2026-11-11 postmortem. An option
that breaks one is not a speed-up, it is a new data-loss path.

1. **The storage branch is the only complete copy.** `.dingles/issues` is a
   cache. No read path may assume the cache is complete, and no commit may
   propagate a missing file that nobody accounted for (decisions 33-36).
2. **Never write a derived value as truth.** Anything cached, summarised or
   pre-computed must be keyed by something immutable (a commit SHA) and must
   fall back to the full read if it does not check out.
3. **One rule, one place.** `buildReadyReport`, `countIssues`,
   `issueFindings` and the health table stay the single implementations. A
   faster read path may change where data comes from, never how a rule is
   decided.
4. **Read commands stay read-only.** They may update cache bookkeeping
   (`state.json`), never the branch, the index or ticket content.
5. **The `Store` interface hides git.** `commands.CLI` and the CLI must not
   learn about trees, blobs or caches.
6. **Concurrency is real.** Other processes can move the branch between any two
   reads. The only atomic step is the `update-ref` compare-and-swap. So caches
   keyed on a commit SHA are safe; caches keyed on "the branch as last seen"
   are not.

Patterns to refuse everywhere:

- a second store that can be written without the ticket files in the same
  atomic commit;
- trusting mtime, size or "we wrote it, so it is clean";
- run-time flags that switch correctness (e.g. "fast mode skips the check");
- a daemon, watcher or background server;
- caching a mutable ref name instead of a commit SHA.

---

## 3. Option 1 — Compare by content address, fetch content only to write

### Idea

`git ls-tree` already returns every path and the SHA of its content. Content is
needed only for files that will actually be written. So the store should
compare **hashes**, not byte slices, and fetch blob content lazily.

### New seam

Add one small value type and two helpers in `internal/git` (not in `store`,
because object formats and hashing are git knowledge):

```go
// Tree is the listing of a directory at one commit: path -> blob SHA.
type Tree struct{ entries map[string]string }

func (g *Git) TreeOf(commit, dir string) (Tree, error)      // ls-tree only
func (g *Git) Blobs(shas []string) (map[string][]byte, error) // existing cat-file --batch
func (g *Git) HashFiles(paths []string) (map[string]string, error) // git hash-object --stdin-paths
```

`HashFiles` uses `git hash-object` rather than a Go implementation, so git's
object format (sha1 or sha256) is never re-implemented in dingles. That is the
whole reason it belongs in `internal/git`.

### How the existing functions change

- **`refresh`**:
  - Resolve the branch tip once (`rev-parse`). If the tip equals `synced_tip`
    and the working copy is not fresh (`freshWorkingCopy == false`), refresh is
    already done — return without reading anything. This is safe because
    refresh never repairs missing files (that is health and `doctor`, by
    design) and never changes local edits; with the same tip there is nothing
    new to apply.
  - When the tip moved: baseline is `TreeOf(synced_tip)`, current is
    `TreeOf(tip)`. Every comparison (`local == baseline`, `local == current`)
    becomes a hash comparison. `applySnapshot` collects the set of paths to
    write (new, or changed and matching baseline), then fetches **only those
    blobs** with one `Blobs` call. Normally that is one or two files.
- **`missingFromWorkingCopy`** only needs names and `os.Stat` — it never used
  the content. It becomes a pass over the tree entries. Free win.
- **`HasPendingChanges`** compares tree hashes with `HashFiles` over local
  files. No blob read.
- **`Commit`** uses the same tree for `before`, and the tree entries for the
  delta count. `restoreMissingFromBranch` uses names + `os.Stat`, then fetches
  only the missing blobs.
- **Snapshot memo** inside one `BranchStore` (a `map[string]Tree` keyed by
  commit SHA, valid for the process lifetime). The four snapshots collapse to
  at most two `ls-tree` calls per distinct commit. Keying by SHA makes the
  memo correct by construction; it holds no rule, only data for one process.

### Sharing the health parse

`warnStorageDrift` runs `Health()` on every command, which parses every issue
file; the command then parses them all again. Two ways to fix it:

- **Memoise `ListIssues` per process** until a write happens in that process.
  Small, keeps the warning exactly as it is today.
- **Move the global dangling-reference scan out of the per-command warning** to
  `status` and `doctor`. This is a behaviour change (a dangling reference stops
  warning on `list`), so it is a product decision, not a speed fix. `show`
  already checks its own references.

The first is the default recommendation; the second is worth deciding
separately.

### What changes, what does not

Touched: `internal/git` (new `Tree`, `HashFiles`), `internal/store/branch.go`
(refresh, applySnapshot, missing check, pending check, commit), one memo for
the health parse. Untouched: `Store` interface, `commands`, health findings,
`buildReadyReport`, the JSONL store, every rule.

### Result and risk

Rough expectation (not measured — nothing is built): at 8 000 tickets, `list`
around 0.8-0.9 s and `claim` around 1.3 s. Halves the cost; does not change the
shape, which is still linear in the ticket count.

Risk: low. It removes reads; the write path and the safety guards stay as they
are. The failure mode to test hard is "a tip moved and only some files
changed": assert that uncommitted local edits and a lost file are still treated
exactly as before.

### Tests this needs

- unit tests for `TreeOf`, `HashFiles`, and hash comparison in the store;
- a regression test that counts git processes per command (for example a `git`
  shim on `PATH` that logs its arguments, or `GIT_TRACE` output). There is no
  such test today, and without one a later change can quietly add a snapshot
  back;
- a benchmark with 1 000 and 4 000 tickets so the shape is visible.

---

## 4. Option 2 — A manifest for local state, an index for the views

Two separate pieces, and they are worth judging separately.

### 2a. Per-worktree manifest (keeps the cache complete, makes checks cheap)

`state.json` already holds `synced_tip`. Add a manifest `path -> blob SHA` of
the branch tree at that tip, written by the same refresh that records the tip.

- **Where:** in `.dingles/state.json`, which is gitignored and per worktree.
  It is bookkeeping, never truth: if the tip does not match, it is ignored and
  rebuilt.
- **What it enables:** for one ticket, `show` answers "is the local file
  current?" by hashing that file only; missing detection needs `os.Stat` on the
  manifest entries; and it is the cross-check for a moved tip.
- **Limit:** it does not make a table view cheap. Options 1's work is still
  needed to keep the working copy complete.

### 2b. Index on the storage branch for `list`, `ready`, `stats`

Today those read and parse every ticket file. An index carries only the fields
the views need (`id, title, type, priority, status, assignee, parent,
depends_on, created_at, version, path`) — not descriptions or comments.

- **Where it lives:** in the storage branch tree, written by the same commit
  that writes the ticket files, from the same in-memory set. It is never
  edited on its own. A commit therefore cannot produce a tree where the index
  and the tickets disagree.
- **How it is read:** decode the index entries into `types.Issue` (fields it
  has) and pass them to the existing `buildReadyReport` and `countIssues`.
  **No rule is copied.** Then overlay local pending edits from the manifest so
  uncommitted work is visible.
- **The check that makes it safe:** every read validates the index against the
  tree (path set and count from `ls-tree`). Any mismatch falls back to reading
  the ticket files and reports a finding. A stale index can slow a command, it
  can never hide a ticket.
- **The cost that decides whether it is worth it:** one index blob rewritten
  every commit grows the branch history by the full index each time. For 8 000
  tickets that is roughly 1.5 MB per commit before compression. So either the
  index is **sharded** by the same two-level directories the tickets use (a
  commit rewrites one shard; `list` reads ~256 shards in one `cat-file` call,
  not 8 000 blobs), or the index is not stored in history at all and is built
  once per commit SHA into the git directory (then the first command per new
  tip pays one full read). Both have a real cost; neither is free.
- **`list --format json` still reads every ticket**, because the output
  includes the description. That has to be documented, or the index would turn
  into a second, partial model of a ticket.

### Result and risk

Combined with Option 1, `list`, `ready` and `stats` become nearly constant;
`show` and single-ticket writes stay small. This is the only option that
changes the scaling shape.

Risk: medium to high. It adds two derived artifacts (manifest, index) with
invalidation rules and a cross-check. The pattern to avoid is the tempting one:
treating the index as the store. It must be accepted that the full read path
stays as the fallback and as the reference the tests compare against.

### Tests this needs

- a test that corrupts, truncates and stales the index and asserts the fallback
  and the finding;
- a test that a committed index always matches the committed ticket files;
- the existing readiness and stats contract tests run against both paths (index
  and full read) and must give identical results;
- a size test/benchmark for history growth per commit.

---

## 5. Option 3 — Housekeeping and shared caches

### 3a. Pack loose objects (clear win, no change to the model)

- In `git.CommitToBranch`, after a successful `update-ref`, run
  `git gc --auto --quiet`. It does nothing until git's threshold is reached
  (`gc.auto`), so most commits pay a single cheap check.
- Failure is ignored: it is housekeeping and must never fail a command.
  Concurrent runs coordinate through git's own `gc.lock`, so agents cannot
  corrupt each other.
- `gc` does not delete refs; `refs/dingles/backup/...` stays reachable and is
  kept, as decision 35 requires.
- Measured: 4 000 tickets 1.54 s → 0.86 s from packing alone.

This is the cheapest improvement on the list and should be done regardless of
the other options.

### 3b. Shared cache in the common git directory — probably not worth it

`git rev-parse --git-common-dir` names a directory all worktrees share. A
tempting next step is a cache there, keyed by commit SHA, holding the tree
listing and the parsed tickets.

- **What is safe:** an immutable-keyed cache (SHA), written temp-and-rename,
  treated as a miss when unreadable, and deletable at any time without losing
  data.
- **What is not:** copying blob contents into `.git/dingles/`. Those bytes
  already exist in the object database, content-addressed. A copy is a second
  source that can drift, grow without a cleanup rule, and become a trust
  boundary for no gain.
- **What it actually saves:** it helps when many worktrees read the *same*
  tip (many agents idle on one board). It does not help one agent claiming
  tickets, because every commit is a new SHA and therefore a miss. Per-process
  memo plus Option 1 covers the duplicate reads within a command; 3b only
  covers reads across commands.

Recommendation: do 3a. Only consider a shared **parsed index** cache (3b) if
measurements after Options 1 and 3a show many worktrees reading the same tip.
Do not cache blob contents.

---

## 6. Comparison

| | Option 1: hash compare | Option 2: manifest + index | Option 3a: gc | Option 3b: shared cache |
|---|---|---|---|---|
| fixes the linear growth | no (halves it) | yes for views | no | no |
| effort | small | medium-large | tiny | medium |
| risk | low | medium-high (staleness) | none | medium (cleanup, trust) |
| new data owned | none (process memo) | manifest + index | none | derived cache file |
| both storage modes | branch only | branch only | branch only | branch only |

Suggested order:

1. **Option 1** — removes duplicate and unnecessary reads, no new model.
2. **Option 3a** — one call after commit, measured 2× on a 4 000-ticket repo.
3. **Option 2 only if** repositories reach several thousand tickets and the
   views still feel slow. Build the manifest first (small, useful for Option
   1's checks). Treat the index as a separate decision, with the sharding or
   git-dir question settled first.

Sanity check before any of this: if `auto_fetch` is on, every command also does
`ls-remote` and `fetch`; and with `auto_commit` on, every write rebuilds the
whole tree with `git add`. Both are configuration choices with their own cost,
not code bugs.
