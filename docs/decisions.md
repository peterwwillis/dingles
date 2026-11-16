# Design decisions

The settled answers from the design review of this codebase, recorded so the
decisions survive their discussion. Each entry states the decision as settled,
not as a proposal. Where a decision has landed in code, the section says where.

Rule numbers refer to nothing; the order is the order they were settled.

## Cross-cutting rules

1. **Exit codes are uniform.** Every command exits non-zero when that command
   fails and zero when it succeeds. Success and failure are defined per
   command: a command that managed to do what it is for succeeded, even if the
   data it reported is unhealthy. `status` therefore exits 0 on a bad report;
   `--strict` exists for CI that wants a non-zero exit on findings. There is no
   "exit non-zero because the storage looks bad" mode outside `--strict`.
2. **Reads never fail on bad data** where the data can still be read: `list`,
   `show`, `tree` and `ready` render what they have and *warn* about missing
   dependencies. An operation on an ID that does not exist is a fatal error.
3. **UTF-8 is a correctness requirement.** No truncation by bytes; every
   string function that can cut a value must cut on rune boundaries. Long-title
   shortening was a UTF-8 bug, not a presentation preference.
4. **Storage data is loaded through a schema.** If a ticket loads through the
   schema without error, `list` lists it. `list` is not responsible for
   validating the world; other commands own dependency checks.

## Editor (`--edit`) semantics

5. **Section markers with a random per-session seed.** The form is rendered
   with explicit markers that embed a random seed, so text dumped into the
   description or a comment cannot be mistaken for a real marker.
   *(Implemented: `internal/editor`, `parseIssueFromEditor`.)*
6. **The editor is a diff, not a form.** A section omitted from the file means
   "leave that field alone". A section whose body changed applies the new
   value; a section that had content and is now empty means "clear this
   field"; a section that was empty before and is empty after means "no
   change".
7. **`--edit` composes with field flags by pre-populating them.** Flags given
   alongside `--edit` seed the editor form rather than fighting it.
8. **A no-op `--edit` on `update` succeeds.** The update was already complete;
   nothing needed changing is not a failure. (`update` currently prints
   `No changes to issue <id>`.)
9. **On `create --edit`, only the title is required.** An empty comment or
   description section means the user entered nothing; a ticket with a title
   still counts, and an entered comment must never be discarded.

## Lifecycle

10. **`update` is the single core write path.** `close` and `open` are aliases
    that call it with the right status; they accept the options `update`
    accepts. `reopen` is not an alias; `open` is. An alias must not be given a
    conflicting `--status` (`close --status open` is an error), and `close
    --edit` must enforce the closed status. *(Settled: `cmdStatusAlias` rewrites
    argv into `update --status <status>` before `cmdUpdate` parses it, so there
    is one write path — `CLI.Close` and `store.CloseIssue` are gone.
    `aliasUpdateArgs` refuses a contradicting `--status` and accepts a redundant
    one, before any store call.)*
11. **A close reason is optional.** `--reason` belongs to `update`, not only to
    `close`, and both record it identically. *(Settled: `update --reason` is
    threaded through `CLI.Update` into `UpdateIssueWithComment`, which passes it
    to `applyStatusFields` in both stores. A reason without `--status closed` is
    a usage error rather than a stored note the next reopen would clear.)*
12. **Closing an already-closed ticket via the `close` alias failing is fine.**
    Aliases are allowed to refuse what they cannot do. *(Settled the other way:
    the alias goes through `update`, so a repeat close succeeds and is
    idempotent. `applyStatusFields` re-records `closed_at`/`closed_reason` only
    when the status actually changes or the closed reason differs, so
    `close --force` cannot restamp a ticket it did not re-close.)*
13. **Ownership is enforced almost everywhere.** Every operation on a ticket is
    restricted to its owner, with two exceptions: operations that change
    ownership (`assign`, `claim`), and anything that genuinely cannot be
    attributed. Commenting on someone else's ticket is **not** an exception.
    *(Settled: the guard is unconditional in `(*CLI).checkGuard` — it runs for
    update (fields or comment), close, claim, dep add/remove and delete, and the
    "an ordinary field edit is not a takeover" exemption is gone. `assign` and
    `claim` stay guarded too; they are the commands that *change* the holder and
    so they are the ones `--force` exists for. Attribution-free callers (a
    library user with no identity, or `create`, whose ticket does not exist yet)
    fall through `store.CheckOwnership`'s permissive default.)*
14. **`assign` is its own command.**
    `dingles assign <id>` → self; `dingles assign <id> <user>` → that user;
    `dingles assign --none <id>` → unassigned; `dingles unassign <id>` is an
    alias for the last form. `claim` = assign-to-self + `update --status
    in_progress`. *(Settled: `Store.AssignIssue` sets the holder and nothing
    else — an empty assignee unassigns, which `update`'s "empty means
    unchanged" cannot express, so ownership is the one field with its own
    write. `unassign` is argv rewriting onto `assign --none`, and the guard is
    the caller's identity, not the target's: handing your own ticket to
    somebody else is yours to do, taking theirs needs `--force`.)*

## Flags

15. **Clearing is explicit.** Field flags cannot express "set to empty" without
    ambiguity, so the tool grew explicit clearing rather than sentinel
    semantics. `--clear-assignee`, `--clear-description`, `--clear-parent`,
    `--clear-depends-on`, `--clear-tags` mirror the editor's clear-by-emptying.
    *(Settled: `--clear-assignee` became `assign --none`/`unassign` (decision
    14), and `--clear-tags` was never needed because `--tags ""` already meant
    it. `--clear-description`, `--clear-parent` and `--clear-depends-on` exist,
    and the intent travels to the store as an explicit `ClearField` beside the
    values rather than as a sentinel. An emptied editor section sets the same
    intent, which is what makes clear-by-emptying actually clear: before this,
    an emptied description reached the store as "" and was read as
    "unchanged".)*
    *(Resolved for tags: the ambiguity was between "flag absent" and "flag given
    empty", which is a question about the command line rather than about the
    value — `flagWasSet` answers it with the flag set's own record of what was
    given, so `--tags ""` clears and an unmentioned `--tags` changes nothing.
    The editor's cleared-tags path carries the same information as an explicit
    "the form differs", which is what keeps it out of the no-change guard.
    `--assignee ""` is an unassigned ticket, not a request to clear it, which is
    why the holder has its own call instead. For the fields whose empty value is
    a legitimate setting, the clear flags above carry the intent separately — see
    the settled note.)*
16. **`--format` is always validated.** An unknown format is an error, never a
    silent fallback to the table renderer.

## Dependencies and referential integrity

17. **Dangling dependencies are validated at write time.** Adding or changing
    dependencies or a parent verifies the referenced tickets exist, and fails
    with a named missing ID unless `--force` is passed or the config option
    `allow_dangling_refs` (validation off) is set — the option exists for
    workflows that keep tickets on separate branches or remotes.
    *(Settled: the rule lives in the store, so `create`, `update`, and
    `dep add` cannot disagree — only the references a write actually sets are
    checked, so an existing dangling edge never blocks editing the ticket that
    carries it (decision 18). A self-reference is refused with or without
    `--force`. `doctor --fix` honours the same option by leaving the references
    it would otherwise prune (decision 19).)*
18. **Reads warn, writes validate.** Existing inconsistent data prints warnings
    from `list`, `show`, `tree` and `ready` and is repairable with `dingles
    doctor --fix`.
19. **`doctor --fix` prunes dangling edges**, except when the dangling-refs
    config option is enabled: there the user already expects references it
    cannot resolve, so nothing is pruned.
20. **`ready` excludes what cannot be worked.** An unresolvable dependency
    disqualifies that ticket (it is not shown) and the command prints a warning
    saying tickets were hidden, naming the command that lists them and the
    command that removes the missing dependency. Tickets claimed by somebody
    else are not ready for you. `ready` takes an assignee option so readiness
    can be checked for a specific person.
    *(Implemented: the rule lives in the store once (`buildReadyReport`) and
    returns ready / held-elsewhere / missing-dependency lists, so both storage
    modes and `--format json` agree. Held-elsewhere tickets are hidden silently:
    a colleague's claim is progress, not a finding. The warning goes to stderr,
    so `ready --format json` on stdout stays one plain array (decision 29).)*
21. **`dep add` / `dep remove` validate and stay idempotent.** `dep add`
    verifies the parent exists (fails unless `--force`), catches
    self-dependency explicitly, and checks ownership; `dep remove` is
    idempotent. Closed tickets may still be edited and updated — closed is a
    state, not a lock.
    *(Settled: a missing target is an error naming the ID and pointing at
    `--force` and `allow_dangling_refs`; self-dependency is always an error,
    `--force` included; `dep remove` of an absent edge is a successful no-op
    that does not touch the ticket's version. The lock is gone everywhere: a
    closed ticket accepts edits, comments, and dependency changes without
    `--force` and stays closed.)*
22. **`delete` demands explicit intent about references.**
    - a ticket that others depend on → error telling the user to rerun with
      `--update-deps`, which rewrites the dependents so they no longer point at
      it;
    - `--allow-dangling-refs` permits deleting anyway, leaving broken refs;
    - a parent with children must be deleted with `--allow-orphans`, and
      `--update-deps` when children reference the parent;
    - `--force` does not override any of this.
    *(Implemented: the plan and the check live in `internal/store/refdiscipline.go`
    behind one `removalTarget` interface, so both storage modes and both commands
    share the rule. The refusal names every affected ticket and the flag that
    settles it, and never lists `--force`. `--update-deps` rewrites a survivor
    with one version bump and a recomputed hash; `--allow-dangling-refs` reports
    each edge it leaves broken rather than staying silent, and `doctor` then
    reports it as `dangling-dependency`.)*
23. **`compact` follows the same reference discipline** (`--update-deps`,
    `--allow-dangling-refs`, `--allow-orphans`) and supports `--dry-run`.
    *(Implemented: `CompactIssues` builds the same plan over the closed set, so a
    closed ticket an open ticket still points at is refused and a `--dry-run`
    reports removals and rewrites without writing. Compact therefore cannot be
    used to launder a delete that would have been refused.)*
24. **`merge` consolidates across storage modes.** It reads every event the
    two storage modes hold, determines the configured storage mode, and merges
    every issue it can find into it — the tool for tickets created in a
    different mode than the one now configured.
    *(Implemented: one reader (`mergeFiles`) yields the `.dingles` tree either
    from the working copy or from a git ref, and one interpreter
    (`collectMergeIssues`) reads both layouts out of it — `events.jsonl` through
    the same `replay` the store uses, `issues/**/*.json` as documents. The
    configured store then imports what it lacks through its own write path. It
    adds rather than overwrites: agreeing content is "already here", a
    disagreement is reported as a conflict with both copies left alone, and a
    disagreement inside the source imports neither. The branch argument is the
    other half of the same tool — a whole branch's `.dingles` tree read out of
    git without a checkout.)*

## Views

25. **`list` lists.** It validates `--format`, loads through the schema, and
    does not verify dependencies or print metadata. *(Settled: an unknown
    `--format` is an error naming the accepted values, never a fallback to the
    table renderer — the same rule every other view follows.)*
26. **`show` shows everything the ticket has**, including the fields it does not
    print today and comment IDs, and validates dependencies: missing ones appear
    as an additional warning entry naming the missing ID. Showing an issue with
    missing dependencies is still success.
    *(Settled: the table prints every field, with `Parent:`, `Depends On:` and
    `Tags:` present even when empty, plus `Version:`, `Hash:` and a comment ID
    per comment. Warnings use doctor's entry shape (`warning: <message>` +
    `code: missing-dependency`) and go to **stderr in both formats**, so
    `show --format json` on stdout stays parseable.)*
27. **`tree` lists every non-closed ticket**, with `--closed` available to
    include closed ones. Open parents appear with their open dependencies
    nested beneath them; nothing is excluded except closed tickets; a tree on a
    non-existent ticket is a fatal error. Drawing **B**: children nested,
    dependencies nested below, an issue drawn once at its first position and
    later references shown as `→ ding-x (see above)`. *(Settled: `Parent`
    edges nest as children first, then `DependsOn` edges nest the blocked
    tickets beneath the blocker they name — "parent" in `dep add child parent`
    terms; roots are tickets nested nowhere; `--all` stays as the documented
    alias of `--closed`.)*
28. **`stats` reports four numbers** — total, open, in progress, closed — with
    `--format json`.
29. **`ready --format` is validated**; empty output still prints
    `No ready issues` unless `--quiet`; JSON stays a plain array.

## Hooks and init

30. **The pre-push policy lives in Go.** `dingles hook <name>` decides; the
    installed hook is a shim that execs it, so the hook and the tool cannot read
    the configuration differently. A missing binary warns and allows the push.
    *(Implemented.)*
31. **Hooks are installed through one shared path into the real hooks
    directory** (`git rev-parse --git-path hooks`), refresh only hooks carrying
    the dingles marker, and never clobber a foreign hook. `dingles init --hooks`
    runs `dingles hooks`. *(Implemented.)*
32. **`init` does not silently skip work.** Switching storage modes warns the
    user to run `dingles doctor --fix` to move tickets that are stranded in the
    other mode. `init` outside a git repository is fine, and later commands must
    not fail merely because there is no git repository when the mode is
    `current`.

## Storage

33. **A commit never propagates the *absence* of an issue.** `refresh` already
    protects local work in one direction: a file that differs from the last sync
    point is kept, never overwritten. The other direction needed the same care —
    a working copy that is *missing* issue files the storage branch has (a
    restored backup, a partially hydrated clone, a wiped cache) used to publish
    that absence, and a single `--commit` deleted 92 of 124 tickets. A missing
    file cannot say whether it was cleaned up or deliberately deleted, so before
    writing a tree the commit restores every branch issue the working copy does
    not have, and `delete`/`compact` record their removals in `state.json`
    (`removed_paths`) so a deliberate delete still propagates. The condition is
    surfaced as `incomplete-issue-working-copy` — a warning, because it is a
    data-loss path — and never repaired silently. *(Implemented.)*
34. **`doctor --fix` repairs the incomplete working copy, and the removal ledger
    is what makes the repair safe.** Declining it (as decision 33 first did) is a
    half-repair: the commit path protects the branch, but the command a user runs
    to fix drift said nothing about the one dangerous difference it reports. The
    three files the repair must tell apart — lost, edited locally, removed on
    purpose — are identical on disk and differ only in what this working copy
    did, so the ledger, not the disk, decides: restore the files nothing accounts
    for, never rewrite a file that is still there, never resurrect a recorded
    removal (its ledger entry stays, so the next commit still propagates the
    delete). *(Implemented.)*
35. **A commit says what it changed and keeps what it shrinks.** The fatal commit
    in the 2026-11-11 incident was labelled `dingles: create issue ding-da756679`
    and said nothing about the 92 tickets it deleted, so the message now carries
    `issue files: added N, removed M` — the counts are the only part of the
    history that describes a removal, and they are appended to whatever message
    the command asked for. A commit that removes files first writes
    `refs/dingles/backup/<branch>-<timestamp>` at the tip it replaces, so a
    removal outlives a push, and refuses to remove anything if it cannot. Those
    refs are **not** pruned automatically: the incident's damage spanned eight
    commits, and a cleanup on the next add-only commit would have deleted the only
    surviving copy a minute after it was saved. *(Implemented.)*
36. **Branch mode keeps a command log outside the issue cache.** The incident
    could be explained from git but not diagnosed — "which command emptied the
    working copy" was unanswerable, because branch mode has no `events.jsonl`
    and `.dingles/` itself is what `git clean -xdf` deletes. Every store write
    appends one JSON line (time, argv, directory, pid, build, event, detail) to
    `$(git rev-parse --git-dir)/dingles-audit.jsonl`, which survives the cache by
    living beside `HEAD`. It is local-only, never pushed, records commands rather
    than ticket content, and a failure to write it never fails the command: it
    explains the store, it is not the store. *(Implemented.)*

## Review findings

The full review report (design analysis, 25 numbered findings, verified
regressions) is the source of the work items; findings A and C1 were in scope
for immediate fixing, category B was deliberately parked.
