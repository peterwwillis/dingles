---
summary: assign is its own command with self, user and --none forms; unassign is an alias and claim adds the in_progress status.
---

# 14. `assign` is its own command

Status: Accepted
Category: Lifecycle

`dingles assign <id>` → self; `dingles assign <id> <user>` → that user;
`dingles assign --none <id>` → unassigned; `dingles unassign <id>` is an alias
for the last form. `claim` = assign-to-self + `update --status in_progress`.
*(Settled: `Store.AssignIssue` sets the holder and nothing else — an empty
assignee unassigns, which `update`'s "empty means unchanged" cannot express, so
ownership is the one field with its own write. `unassign` is argv rewriting
onto `assign --none`, and the guard is the caller's identity, not the target's:
handing your own ticket to somebody else is yours to do, taking theirs needs
`--force`.)*
