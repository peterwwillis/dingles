# Design decisions (ADRs)

The settled answers from the design review of this codebase, recorded so the
decisions survive their discussion. Each entry states the decision as settled,
not as a proposal. Where a decision has landed in code, the entry says where.

One decision per file, `NNNN-<slug>.md`. The number is the decision number:
earlier documents, code comments and tickets refer to "decision 16", which is
[`0016-format-is-always-validated.md`](0016-format-is-always-validated.md).
The order is the order they were settled. New decisions continue the numbering.

Each ADR opens with YAML frontmatter whose `summary` is a one-line index of the
decision. **Read the whole ADR before you make or change a design that depends
on it** — the summaries are an index, not the decision. To list every summary:

```bash
awk '/^summary:/{print FILENAME ": " substr($0, 10)}' docs/adrs/[0-9]*.md
```

## Cross-cutting rules

- [1. Exit codes are uniform](0001-exit-codes-are-uniform.md)
- [2. Reads never fail on bad data](0002-reads-never-fail-on-bad-data.md)
- [3. UTF-8 is a correctness requirement](0003-utf8-is-a-correctness-requirement.md)
- [4. Storage data is loaded through a schema](0004-storage-data-is-loaded-through-a-schema.md)

## Editor (`--edit`) semantics

- [5. Section markers with a random per-session seed](0005-section-markers-with-random-seed.md)
- [6. The editor is a diff, not a form](0006-editor-is-a-diff-not-a-form.md)
- [7. `--edit` composes with field flags by pre-populating them](0007-edit-composes-with-field-flags.md)
- [8. A no-op `--edit` on `update` succeeds](0008-noop-edit-on-update-succeeds.md)
- [9. On `create --edit`, only the title is required](0009-create-edit-requires-only-a-title.md)

## Lifecycle

- [10. `update` is the single core write path](0010-update-is-the-single-write-path.md)
- [11. A close reason is optional](0011-close-reason-is-optional.md)
- [12. Closing an already-closed ticket via the `close` alias failing is fine](0012-repeat-close-via-alias-is-idempotent.md)
- [13. Ownership is enforced almost everywhere](0013-ownership-is-enforced-almost-everywhere.md)
- [14. `assign` is its own command](0014-assign-is-its-own-command.md)
- [39. `blocked` is a fifth lifecycle status](0039-blocked-status.md)

## Flags

- [15. Clearing is explicit](0015-clearing-is-explicit.md)
- [16. `--format` is always validated](0016-format-is-always-validated.md)

## Dependencies and referential integrity

- [17. Dangling dependencies are validated at write time](0017-dangling-dependencies-validated-at-write-time.md)
- [18. Reads warn, writes validate](0018-reads-warn-writes-validate.md)
- [19. `doctor --fix` prunes dangling edges](0019-doctor-fix-prunes-dangling-edges.md)
- [20. `ready` excludes what cannot be worked](0020-ready-excludes-what-cannot-be-worked.md)
- [21. `dep add` / `dep remove` validate and stay idempotent](0021-dep-add-remove-validate-and-stay-idempotent.md)
- [22. `delete` demands explicit intent about references](0022-delete-demands-explicit-intent-about-references.md)
- [23. `compact` follows the same reference discipline](0023-compact-follows-reference-discipline.md)
- [24. `merge` consolidates across storage modes](0024-merge-consolidates-across-storage-modes.md)

## Views

- [25. `list` lists](0025-list-lists.md)
- [26. `show` shows everything the ticket has](0026-show-shows-everything-the-ticket-has.md)
- [27. `tree` lists every non-closed ticket](0027-tree-lists-every-non-closed-ticket.md)
- [28. `stats` reports four numbers](0028-stats-reports-four-numbers.md)
- [29. `ready --format` is validated](0029-ready-format-is-validated.md)

## Hooks and init

- [30. The pre-push policy lives in Go](0030-pre-push-policy-lives-in-go.md)
- [31. Hooks are installed into the directory git reports](0031-hooks-install-through-one-shared-path.md)
- [32. `init` does not silently skip work](0032-init-does-not-silently-skip-work.md)

## Storage

- [33. A commit never propagates the absence of an issue](0033-a-commit-never-propagates-absence.md)
- [34. `doctor --fix` repairs the incomplete working copy](0034-doctor-fix-repairs-incomplete-working-copy.md)
- [35. A commit says what it changed and keeps what it shrinks](0035-a-commit-states-its-delta-and-keeps-its-tip.md)
- [36. Branch mode keeps a command log outside the issue cache](0036-branch-mode-keeps-a-command-log.md)
- [37. Branch-mode reads compare content addresses and use a local parsed index](0037-content-address-reads-and-local-index-cache.md)
- [38. The audit log can be disabled with `disable_audit_log`](0038-audit-log-can-be-disabled.md)
- [40. Only ticket writes and explicit remote commands fetch](0040-fetch-only-on-ticket-writes-and-explicit-remote-commands.md)
- [42. A branch-mode store always has its storage branch](0042-a-branch-mode-store-always-has-its-storage-branch.md)

## Release

- [41. The release forge is GitHub](0041-the-release-forge-is-github.md)

## History

The full review report (design analysis, 25 numbered findings, verified
regressions) is the source of the work items; findings A and C1 were in scope
for immediate fixing, category B was deliberately parked.
