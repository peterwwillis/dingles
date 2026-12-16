---
summary: Tickets with unresolvable dependencies are hidden from ready with a warning; tickets held by someone else are not ready for you.
---

# 20. `ready` excludes what cannot be worked

Status: Accepted
Category: Dependencies and referential integrity

An unresolvable dependency disqualifies that ticket (it is not shown) and the
command prints a warning saying tickets were hidden, naming the command that
lists them and the command that removes the missing dependency. Tickets claimed
by somebody else are not ready for you. `ready` takes an assignee option so
readiness can be checked for a specific person.
*(Implemented: the rule lives in the store once (`buildReadyReport`) and
returns ready / held-elsewhere / missing-dependency lists, so both storage
modes and `--format json` agree. Held-elsewhere tickets are hidden silently: a
colleague's claim is progress, not a finding. The warning goes to stderr, so
`ready --format json` on stdout stays one plain array (decision 29).)*
