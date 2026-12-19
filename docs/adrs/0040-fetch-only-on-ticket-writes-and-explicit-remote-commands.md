---
summary: Only ticket-changing commands and explicit remote commands fetch; reads, init, doctor and hooks never touch the network, dingles fetch is the on-demand refresh, and sync/push fetch before committing.
---

# 40. Only ticket writes and explicit remote commands fetch

Status: Accepted
Category: Storage

## Context

`auto_fetch: true` fetched the storage branch inside `BranchStore.refresh()`,
and every store method calls `refresh()`. So every read command (`show`, `list`,
`ready`, `tree`, `stats`) and every write command fetched before doing anything.
Measured on a repository with `auto_fetch` enabled and no `issues` branch on the
remote, `dingles show` took 0.60 s while `dingles status` (which happens to avoid
`refresh`) took 0.07 s. When the remote has the branch, the old path was two
network round trips (`ls-remote`, then `fetch`).

The original intent of the key was "sync with the remote repository before
working". That is useful for a command that acts on ticket state another clone
may have changed, and useless for a read of a ticket that is already local, or
for a local repair. It also left no explicit way to fetch when `auto_fetch` was
off: `dingles sync` pushed without fetching, so a clone that was behind the
remote could be rejected on the push.

## Decision

A command fetches only when remote ticket state is an input to what it does.

1. **Ticket-changing commands** (`create`, `update`, `edit`, `close`, `open`,
   `assign`, `unassign`, `claim`, `dep add|remove`, `delete`, `compact`,
   `merge`) fetch before they read a ticket, when `auto_fetch` is enabled.
   `commands` calls `Store.PrepareWrite(fetchNow)` before its ownership guard,
   so ownership, `--expect-version` and reference checks see fresh tickets and
   the commit that follows sits on the current tip. In branch mode this is the
   only place `auto_fetch` is consulted.
2. **Explicit remote commands** fetch whatever `auto_fetch` says:
   - `dingles fetch` (new) fetches the storage branch, fast-forwards the local
     branch when that is safe, and refreshes the working copy. A failure is an
     error because the user asked for the network work. In current mode it
     fetches the working branch into its remote-tracking ref and leaves the
     working tree to git.
   - `dingles sync` and `--sync` fetch before the commit that the push follows
     (`Store.PrepareSync`, and `PrepareWrite(fetchNow)` for a writing command),
     so a clone that is behind the remote commits on the current tip and pushes
     as a fast-forward.
   - `auto_push` pushes after the commit; the push path fetches and fast-forwards
     first when the process has not fetched already. With `auto_fetch` on, the
     write fetched before its commit, so nothing else is needed; with
     `auto_fetch` off, a branch the remote moved under is diverged and the push
     is reported with the local commit safe.
3. **Reads and local writes never fetch.** `list`, `show`, `ready`, `tree`,
   `stats`, `status`, `doctor` (including `--fix`, `--fix-branches`,
   `--upgrade --fix`), `config`, `hooks`, `hook`, `init`, `compact --dry-run`
   and `merge --dry-run` work on local state only. A fetch failure is a sync
   note, never an error: the local change still commits and succeeds (the
   local-first invariant from ADR 33 stands).
4. **`Git.FetchBranch` is one round trip.** The fetch attempt itself is the
   existence check: a reachable remote without the branch rejects the refspec
   ("couldn't find remote ref"), which is reported as `BranchAbsent`; any other
   failure stays an error. No separate `ls-remote` probe is made.

`auto_fetch` keeps its key and default (`false`) and only its documented meaning
changes (config `_documentation`, README, DESIGN.md). No schema bump is needed:
no key is added or removed.

## Alternatives considered

- **Fetch before every write including `--commit` only.** Rejected: with
  `auto_commit: false` a local commit that is never pushed does not need remote
  state; `--sync` is what asks for freshness.
- **Fetch on reads too (keep the old behaviour).** Rejected: it charges a
  network round trip to every read for state the user did not ask to refresh;
  `dingles fetch` replaces it without taking the choice away.
- **Put fetch in the push command only (push, then fetch and retry).** Rejected:
  by push time the local commit is already on the old tip, so a fetch can only
  observe the divergence and the push still fails. Fetching before the commit is
  what turns it into a fast-forward.
- **Remove `auto_fetch` entirely and rely on explicit `fetch`/`sync`.** Deferred:
  it is a config-schema change and a migration; the narrowed meaning removes
  the cost that made the key look useless while keeping the multi-machine
  safety net for whoever enables it. (See the discussion after ADR 37's
  performance write-up.)

## Consequences

- Read commands in branch mode no longer wait on the network; with `auto_fetch`
  on, only a ticket-changing command does, and `git ls-remote` is gone from the
  fetch path.
- With `auto_fetch`, `auto_commit` and `auto_push` all enabled, a ticket change
  is fetched-before, committed and pushed with no extra flags. Reads still stay
  local, so `dingles fetch` (or `dingles sync`) is how a read learns about
  changes pushed elsewhere.
- A command that writes locally but is asked to `--sync` or `auto_push` fetches
  before committing, so its push can fast-forward; a branch that truly diverged
  (local commits on an old tip) is still left alone and the push still reports
  the rejection with the local commit safe.
- New failure surface: only the explicit `fetch` command returns a fetch error;
  automatic fetches remain notes. The one new command is `dingles fetch` in both
  storage modes.

## Tests required

- store: a read never moves the local branch and never sees a remote-only ticket
  with `auto_fetch` on; a ticket write does; dry runs do not; `Fetch`,
  `PrepareWrite(true)`, `PrepareSync` and `Push` fetch with `auto_fetch` off;
- git: `FetchBranch` reports `BranchAbsent` for a reachable remote without the
  branch and an error for an unreadable remote (already covered by the existing
  fetch tests);
- e2e: an unreachable remote proves no read, `status`, `doctor --fix`,
  `compact --dry-run`, `merge --dry-run` or `config --check` fetches while a
  write does; `dingles fetch` brings a remote-only ticket in while preserving
  uncommitted local work; `dingles sync` from a clone that is behind the remote
  commits the local ticket on the fetched tip and pushes all of them.
