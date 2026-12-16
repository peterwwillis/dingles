---
summary: Writes check the references they set and fail with the missing ID unless --force or allow_dangling_refs applies.
---

# 17. Dangling dependencies are validated at write time

Status: Accepted
Category: Dependencies and referential integrity

Adding or changing dependencies or a parent verifies the referenced tickets
exist, and fails with a named missing ID unless `--force` is passed or the
config option `allow_dangling_refs` (validation off) is set — the option exists
for workflows that keep tickets on separate branches or remotes.
*(Settled: the rule lives in the store, so `create`, `update`, and `dep add`
cannot disagree — only the references a write actually sets are checked, so an
existing dangling edge never blocks editing the ticket that carries it
(decision 18). A self-reference is refused with or without `--force`.
`doctor --fix` honours the same option by leaving the references it would
otherwise prune (decision 19).)*
