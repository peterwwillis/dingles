---
summary: delete demands explicit intent for dependents and children (--update-deps, --allow-dangling-refs, --allow-orphans); --force cannot override it.
---

# 22. `delete` demands explicit intent about references

Status: Accepted
Category: Dependencies and referential integrity

- a ticket that others depend on → error telling the user to rerun with
  `--update-deps`, which rewrites the dependents so they no longer point at it;
- `--allow-dangling-refs` permits deleting anyway, leaving broken refs;
- a parent with children must be deleted with `--allow-orphans`, and
  `--update-deps` when children reference the parent;
- `--force` does not override any of this.

*(Implemented: the plan and the check live in `internal/store/refdiscipline.go`
behind one `removalTarget` interface, so both storage modes and both commands
share the rule. The refusal names every affected ticket and the flag that
settles it, and never lists `--force`. `--update-deps` rewrites a survivor with
one version bump and a recomputed hash; `--allow-dangling-refs` reports each
edge it leaves broken rather than staying silent, and `doctor` then reports it
as `dangling-dependency`.)*
