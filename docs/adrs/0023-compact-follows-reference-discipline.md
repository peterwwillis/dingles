---
summary: compact uses the same reference discipline as delete and supports --dry-run.
---

# 23. `compact` follows the same reference discipline

Status: Accepted
Category: Dependencies and referential integrity

`compact` supports `--update-deps`, `--allow-dangling-refs`, `--allow-orphans`
and `--dry-run`.
*(Implemented: `CompactIssues` builds the same plan over the closed set, so a
closed ticket an open ticket still points at is refused and a `--dry-run`
reports removals and rewrites without writing. Compact therefore cannot be used
to launder a delete that would have been refused.)*
