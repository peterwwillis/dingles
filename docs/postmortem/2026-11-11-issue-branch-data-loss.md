# Postmortem: one `dingles create --commit` deleted 94 tickets from the storage branch

**Reported:** 2026-11-16 · **Component:** dingles v2.0.1-6-g1f938b6, branch storage mode
(`storage_mode=branch`, `issues_branch=issues`, `auto_commit/auto_fetch/auto_push` all `false`)
**Incident date:** 2026-11-11 20:47 (commit `eef71d9` on the `issues` branch)
**Severity:** critical — silent, permanent, shared-history data loss with no error, no warning
and no exit-code change. **Nothing was pushed**, so recovery was possible from local history;
a team with `auto_push=true` would have lost it permanently.

> **Copy of record.** This report is kept with the code it describes (the original lives in the
> affected repository's `docs/postmortem/`). Everything above the ⬛ marker is the report as
> written on 2026-11-16, including its "Still open" list; the resolution section at the end was
> added by the follow-up work and says what shipped for each item.

## What it means, in one paragraph

A routine batch of `dingles create --commit` calls — exactly the workflow the README recommends
— replaced the whole `issues` branch tree with the contents of the local working copy. The
working copy held 31 tickets; the branch held 124. The 92 files that only existed on the branch
were deleted by that commit, and by the seven commits after it, until the branch matched the
thin cache. The commit message on the fatal commit reads `dingles: create issue ding-da756679`
and says nothing about deleting 92 tickets. No command in the session ran `delete`, `compact`,
`reset`, `rebase` or `amend`; `git reflog` shows a strictly forward-moving branch. The loss was
discovered six days later, when four in-progress tickets that represented real money in motion
turned out not to be on the board any more.

## How to reproduce (verified, minimal, ~20 seconds)

```bash
git init repo && cd repo && git config user.email t@t && git config user.name t
echo hi > a.txt && git add a.txt && git commit -qm init
dingles init --mode branch
for i in 1 2 3 4; do dingles create --type task --priority 2 --description "d$i" --commit "ticket $i"; done
git ls-tree -r --name-only issues | grep -c 'issues/'     # 4

rm "$(find .dingles/issues -name '*.json' | head -1)"      # simulate a lost working-copy file

dingles list                                              # prints 3 — silently, exit 0
git ls-tree -r --name-only issues | grep -c 'issues/'      # branch still has 4

dingles create --type task --priority 2 --description d5 --commit "ticket 5"
git diff --stat issues^ issues
#  .dingles/issues/ab5e/fa2a/ding-ab5efa2a.json | 12 ++++++++++++
#  .dingles/issues/d7c2/4434/ding-d7c24434.json | 12 ------------
dingles show ding-d7c24434                                # [ERROR] issue not found
```

The commit that says `create issue ding-ab5efa2a` also deleted an unrelated ticket, and the
deleted ticket is then gone from every listing. Repeat that shape 92 times and you have the
incident.

## Why it happens

Three separate faults compose. Fixing only the first two still leaves the trap armed.

### 1. Every write rebuilds the branch tree from the working copy alone

`BranchStore.Commit` (`internal/store/branch.go:437`) commits the whole issue directory:

```go
if err := s.git.CommitToBranch(s.issuesBranch, message, []string{dir}); err != nil {
```

`Git.treeForPaths` (`internal/git/issuebranch.go:193`) then starts from an **empty** index and
adds only what is on disk:

```go
if _, err := g.outputEnv(env, "read-tree", "--empty"); err != nil {   // :205
addArgs := append([]string{"add", "-f", "-A", "--"}, paths...);       // :211
tree, err := g.outputEnv(env, "write-tree")                           // :216
```

The resulting tree is committed on top of the branch tip, so the branch's previous tree is
discarded wholesale. The cache is treated as authoritative on every write, and anything the
branch has that the cache does not is deleted — even though the command that triggered the
write had nothing to do with those files. `-A` exists so that deliberate deletions (compaction)
are recorded; that is the intent, but it cannot tell a deliberate deletion from a cache that
lost a file.

### 2. A missing working-copy file is read as "the user deleted this"

`applySnapshot` (`internal/store/branch.go:369-390`) refreshes the cache from the branch, but
`knownToBranch` files that are missing locally are deliberately left missing:

```go
// A file the branch already had and the working copy lost holds a
// local deletion that has not been committed yet: keep it deleted.      // :376-377
if _, knownToBranch := baseline[relPath]; knownToBranch {                // :378
    continue
}
```

Two consequences:

- A working copy that has lost files is **never repaired**. Only a working copy with no
  `synced_tip` at all (a fresh clone) is repopulated, because the baseline is `nil` there.
- Once the cache is thin, it stays thin, and any write serialises the thinness onto the branch
  (fault 1). The two faults together are a ratchet that only turns one way.

In the incident the thin cache had clearly persisted for days: between `2026-11-08 22:13`
(the last good tip, `98d8b9e`, 124 files) and `2026-11-11 20:47` **no dingles write happened at
all**. The branch was healthy and complete for those three days while the working copy was not,
and nothing said so.

### 3. `--commit` is the amplifier

With `auto_commit=false`, a call without `--commit` leaves the damage local. Every call in the
incident used `--commit`, so each one republished the thin cache as the branch tip. This is the
documented, recommended workflow in AGENTS.md and the project README ("use `--commit` for
automatic git commits"), so the safe-looking usage is the dangerous one.

## Why nobody noticed

- **The deletion is invisible in the command that caused it.** `create` printed
  `Created issue ding-da756679` and exited 0. The commit message names only the new ticket.
  The removal of 92 tickets appears in the diff and nowhere else.
- **Listings are silently partial.** With a cache that is missing files, `dingles list` prints
  what the cache has and exits 0. There is no count to compare against and no warning — in the
  reproduction, `list` showed 3 of 4 and gave no indication it was lying.
- **The one check that could see it is classified as trivia.** `HasPendingChanges`
  (`internal/store/branch.go:477`) does compare counts — `if len(local) != len(branchFiles)` —
  and in the incident's direction (branch ahead of cache) it returns true. But it is only
  consumed by `pending-issue-changes` (`internal/store/health.go:184`), whose severity is
  **`info`**, meaning "the working copy has changes not on the storage branch". The
  per-command warning path prints **warnings only**, so it never surfaces there. And the
  shipped binary `v2.0.1-6-g1f938b6` has **no `status` and no `doctor` command at all**
  (`dingles --help` lists 16 commands; neither is among them), so there is no way for a user on
  this build to see the finding even deliberately — although the source tree, and the later
  `v2.4.0` build, do have both commands. The machine was simply running a build from before
  they existed, which is its own finding: a health check nobody runs is not a defence.
- **The integrity checks that do exist were structurally blind to it.** `dangling-dependency`
  and `unknown-parent` would fire if a surviving ticket pointed at a deleted one. In this
  incident **zero** surviving tickets referenced a lost ticket (the surviving set was a fresh
  epic and its children), so both checks had nothing to say.
- **`.dingles/issues` is gitignored** (the repo's `.gitignore:20`, written by `dingles init`).
  The cache is therefore invisible to `git status`, and `git clean -xdf` — a routine cleanup —
  removes it silently. Nothing in the tool warns that the issue store lives in an ignored
  directory and is one cleanup away from being gone. On a clone with a `synced_tip` recorded,
  that cleanup is unrecoverable by design because of fault 2.

## The evidence trail

| When | What |
|---|---|
| 2026-11-06 21:06 | `3b92943` — 93 ticket files appear on the `issues` branch in one commit labelled `close issue ding-c6f5525e`. Branch storage begins here. |
| 2026-11-08 22:13 | `98d8b9e` — **last good tip.** 124 ticket files on the branch. |
| 2026-11-08 22:50 | `72cbee5` on `main` — "issue data lives on the issues branch only (ding-624a0856)": the files stop being tracked on `main` and become gitignored. |
| 2026-11-08 22:13 → 11-11 20:47 | **No dingles write.** The local cache loses ~92 files in this window (see "What I could not establish"). |
| 2026-11-11 20:47 | `eef71d9` — 124 files → 32. Message: `dingles: create issue ding-da756679`. |
| 2026-11-11 20:47+ | Seven more `create` commits, each adding one file to the thin tree. |
| 2026-11-16 | Noticed: four `in_progress` tickets missing from the board. |

Verified from git, not inferred:

- `git reflog show issues` has no `reset`, `rebase` or `amend` entries, and every entry in the
  window advances the branch. Nothing rewrote history.
- The branch was intact at 124 files for three days after the working copy had already thinned.
- At the wipe the working copy held **31 tickets plus the one being created**. Every one of the
  31 was created on or after `2026-11-07` (UTC) — i.e. only tickets created after branch
  storage began. The 93 imported, older tickets existed **only on the branch** and never in
  that working copy.
- The `state.json` `synced_tip` at the time pointed at a full 124-file tip, which is exactly
  why fault 2 refused to restore anything.

## What was lost

94 tickets, out of a board of 124 (76%):

- **89 closed** — the recorded reasoning: why the reserve split is what it is, the October
  decision series, the retirement model's findings, verification notes and "what I actually
  did" comments. This is the project's memory of its own decisions.
- **4 in progress, assigned to a human** — and all four were money in motion:
  - `ding-958cb43f` — buy IVV in the HSA with ~$6.5K of freed cash; order placed, waiting on the fill.
  - `ding-530a2b57` — ~$4K transfer from one broker's free cash to another's money-market fund;
    waiting on the transfer to complete.
  - `ding-f8d61a94` — staged gold buys across two weeks (1 comment).
  - `ding-7dafd712` — owner setup: five broker alerts plus confirming the monthly new-cash rule
    (5 comments of progress).
- **1 open** — a $30K cash move, with researched FDIC-verified options and a recommendation.
- By type: 3 epics, 6 bugs, 85 tasks. By priority: 4 P0, 42 P1, 24 P2, 22 P3, 2 P4.
- 97 comments totalling **113,774 characters** of findings and 95,903 characters of
  descriptions. 68 of the 94 lost tickets carried at least one comment.

No code, plan data or broker data was lost: `main` history is untouched (248 commits across
both branches at time of writing), and all 94 ticket files are intact in git at `eef71d9^` on
the `issues` branch.

## What I could not establish

I can prove the mechanism, the numbers and the recovery. I cannot prove **which operation
emptied the working copy** in the 2026-11-08 → 11-11 window, because no artifact of the working
copy survives:

- `state.json` (the `synced_tip`) is gitignored and untracked, so it has no history.
- `.dingles/issues` is gitignored, so git records nothing about its contents.
- `.dingles/events.jsonl` is not present in branch mode (a branch-mode design choice) — so
  there is **no command log at all**. This is the single biggest obstacle: for a tool whose
  failure mode is silent data loss, the absence of an audit log makes postmortems guesswork.
- Shell history for that window is gone, and no `git clean`, `rm`, `stash`, `reset` or `compact`
  appears in any surviving record.

The surviving shape is the strongest clue, and it is worth the maintainers' attention: the 31
surviving cache files are exactly the tickets created **after** the branch-storage migration
began. Whatever removed files removed the pre-migration ones and left the post-migration ones,
which is consistent with a migration or cleanup step that touched the directory that had just
been untracked from `main` at `2026-11-08 22:50`, and inconsistent with a random `git clean`.
Ranked candidates, none confirmed:

1. The untracking step at `72cbee5` ran with something that removed the files from disk
   (`git rm -r` without `--cached`, followed by a cache rebuild that only saw post-migration
   files).
2. A `git clean -xdf` during the 2026-11-09 cutover work (the `.gitignore` entry had landed
   ~40 minutes after the last good write, so the cache had just become invisible), followed by
   a partial re-materialisation.
3. A second working copy of the repository that committed its own thin cache. I checked: there
   is only one worktree now, and no other clone of this repo on disk, but a since-deleted
   worktree or `agent` sandbox cannot be ruled out.

It does not need to be established for the report's headline to stand: **the reproduction above
needs no exotic trigger.** Any cause of a thin working copy — a cleanup, a partial sync, an
interrupted write, a crash between refresh and commit — converts into permanent, silent
branch-level deletion with no warning.

## Recovery (executed)

`dingles merge` restores lost tickets from a branch that still has them. Validated on a
throwaway clone first, then run against the repository:

```bash
git branch pre-restore-2026-11-16 issues     # the thinned tip, kept as a way back
git branch recover-2026-11-11 98d8b9e
dingles merge recover-2026-11-11 --dry-run
# Dry run complete: would merge 104 issues, skip 20 existing
dingles merge recover-2026-11-11 --commit
# Merged 104 issues from recover-2026-11-11 (skipped 20 existing)
```

Outcome: the storage branch went from 44 to **138 tickets**, and the working copy matches it
exactly (138 files on each side). The four in-progress tickets are back with their status and
assignee intact (`ding-958cb43f`, `ding-530a2b57`, `ding-f8d61a94`, `ding-7dafd712`). Twenty
issues were skipped because they already existed — merge does not overwrite. Dependencies and
parent/child links resolve again, so `dingles tree` and `dingles ready` work.

**This only worked because nothing had been pushed.** The entire recovery was local git
history; with `auto_push` on, the same bug would have destroyed the tickets in the remote and
in every collaborator's copy, and no amount of local refs would have helped.

## The fix (written and tested, not yet installed)

`v2.4.0` — 38 commits ahead of `origin` — still had the bug: I built it and reproduced the
deletion. This was not an old version to be upgraded past; the fault was live. Fixed in the
dingles repository as commit `7a2c0d9`, with a regression test that reproduces the incident.

**The fix that shipped is not the one proposed above.** Rebuilding the tree from the parent tree
cannot work on its own, because the storage branch's defining property is that it holds issue
files *and nothing else* — `read-tree --empty` is there precisely to keep code out of it. Nor
does a parent-tree base distinguish intent: a file missing from the cache is missing either way.
The fix separates the two things that were conflated:

- **A durable removal ledger.** `state.json` gains `removed_paths`: the issue files this working
  copy deleted on purpose. `dropIssue` — the single path `delete` and `compact` use — records a
  file there before unlinking it. It lives in the state file rather than in memory so a delete
  run by one command is still honoured by a commit run by the next.
- **Commit repairs the working copy first.** Before building the tree, `Commit` writes back
  every branch file the working copy is missing, except recorded removals, and reports what it
  restored through `Problems()` so `status`/`doctor` say so. A successful commit retires the
  ledger. No recorded removal means the file was lost, not deleted — and the branch, the only
  complete copy, wins.
- **The dangerous direction is now a warning.** A new finding, `incomplete-issue-working-copy`,
  reports issues the branch has and the working copy lacks, naming them (for example
  `ding-d2ecb1c5`) instead of lumping them into `pending-issue-changes` at severity `info`.

Verified against the original reproduction, using a binary built from the fix: deleting a cache
file behind dingles' back and running `create --commit` leaves all five tickets on the branch and
restores the lost one to disk; `delete --commit` still removes a ticket, including across process
boundaries; and `status` prints the new warning before any damage can be committed.

## Still open (as written before the follow-up work)

None of these are in `7a2c0d9`:

- **`doctor --fix` does not rebuild an incomplete working copy.** The commit path repairs it,
  which is where the damage happened, but a user who asks the repair command to fix drift will
  not see it. A half-done repair is worse than none: either restore from the branch, or say
  plainly that this case is not covered.
- **The commit message still hides the delta.** `create issue X` that removes tickets is a
  misleading history; append `added N, removed M`.
- **No automatic backup ref before a shrinking commit.** `refs/dingles/backup/...` is already
  the pattern `doctor --fix --fix-branches` uses; writing one whenever a commit removes issue
  files would make this class of bug recoverable even after a push.
- **Nothing warns that `.dingles/issues` is gitignored and one `git clean -xdf` from oblivion.**
  This is the likeliest trigger of the incident, and it is still silent.
- **No event log in branch mode**, so "which command lost the files" will be unanswerable again
  next time.
- **The installed binary is behind.** `dingles` on `PATH` is `v2.0.1-6-g1f938b6`, which has
  neither `status` nor `doctor` and predates the fix by 38+ commits. Until it is rebuilt from
  `7a2c0d9`, this machine keeps running the vulnerable version. Owner elected to install later;
  the one-step recipe, keeping the old build for a switch back:

  ```bash
  cd ~/git/CODEBERG.ORG/MUTABLECC/dingles/main && go build -o ~/bin/dingles-v2.4.0+7a2c0d9 ./cmd/dingles
  ln -sfn dingles-v2.4.0+7a2c0d9 ~/bin/dingles && dingles version
  ```

## Addendum for the affected repository

- The four in-progress tickets belong to a human, not an agent, and two of them were "waiting"
  on events from early November: an HSA buy waiting on a fill, a four-way gold-buy ladder that
  may or may not have been executed, a cash transfer waiting to land, and the broker-alert setup.
  Their recorded state is six days stale — they need re-checking, not just reopening.
- Recovery refs are left in place: `recover-2026-11-11` (last good tip, 124 files) and
  `pre-restore-2026-11-16` (the thinned tip, kept for the record). The store does not need
  either; they can be deleted once the restore is trusted.
- A JSON copy of all 94 lost tickets is preserved outside the repository at
  `~/.cache/tmp/lost_tickets.json`.
- The branch and working copy are complete today (138 = 138), so the installed binary's next
  `--commit` has nothing to lose. The trap re-arms the moment the working copy thins again,
  which is why the binary needs replacing rather than the repository needing another repair.

---

## Resolution (2026-11-16, follow-up work)

Tracked as five tickets raised from this report — `ding-ea539c19` (`doctor --fix` rebuilds an
incomplete working copy), `ding-34426f6b` (the commit message states its delta), `ding-1b4196b7`
(a shrinking commit keeps its tip), `ding-61a706c6` (the cache says it is not a backup) and
`ding-b4eeedf4` (the branch-mode command log) — all closed by `34d01de` and `613e986` on top of
`7a2c0d9`. Every "Still open" item above is addressed; the code and the tests named here are what
keep each one closed.

**`doctor --fix` now rebuilds an incomplete working copy** (`internal/store/repair.go`). The
three files the repair must tell apart — lost, edited locally, removed on purpose — are
identical on disk (each is simply not there) and differ only in what this working copy did, so
the repair unions the branch with the files on disk and drops any file the removal ledger
records: it restores exactly the files nobody accounted for, deletes nothing, and reports the
count. A local edit is left alone because the file is still there. Verified by
`TestRepairRestoresIncompleteWorkingCopy` (`internal/store/repair_incomplete_test.go`), which
asserts all three cases in one run, and by
`TestDinglesE2E_DoctorFixRestoresIncompleteWorkingCopy` (`e2e/health_test.go`).

**A commit states its delta** and **a shrinking commit keeps its tip.** `Commit` compares the
tree it wrote with the one it replaced and appends what changed to the message, whatever the
message was:

```
issue files: added 0, removed 1
previous tip kept as refs/dingles/backup/issues-20261116T110301.123456789
```

Any commit that removes issue files writes `refs/dingles/backup/<branch>-<timestamp>` at the tip
it replaced before moving the branch, so a removal is recoverable even after the branch was
pushed. The refs are deliberately *not* pruned automatically: an automatic cleanup would have
deleted the incident's only surviving copy one commit after the damage. Covered by
`TestCommitMessageNamesTheIssueDelta` and `TestCommitKeepsTheTipItShrinks`
(`internal/store/branch_commit_guardrails_test.go`) and by
`TestDinglesE2E_CommitRecordsDeltaAndKeepsBackup`.

**The cache says it is not a backup.** Every `status` and `doctor` run in branch mode ends with
a note that `.dingles/issues` is a gitignored cache of the storage branch and that
`git clean -xdf` deletes it, so the warning sits where someone is deciding what to do with the
store. The stderr warning printed when issue changes are still uncommitted ends the same way,
where the requirement is stated rather than where someone happens to read a README.

**Branch mode keeps a command log** (`internal/audit`), at
`$(git rev-parse --git-dir)/dingles-audit.jsonl`: one JSON line per store write with time, argv,
working directory, pid, the dingles build, and what the write touched — kept outside the cache,
because a log inside the artifact that gets deleted is not a log. It is local-only and never
pushed, and it records commands rather than ticket content, so it is not rotated: a repository's
whole history of them is small. The missing entry is exactly what made "which command lost the
files" unanswerable; the next incident will at least have the ordering. Covered by
`TestBranchStoreKeepsAnAuditLog`.

**Still open, deliberately:** the installed binary. Rebuilding `dingles` on `PATH` is the
owner's decision (the recipe is above), not something the store can fix.