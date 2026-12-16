---
summary: Clearing a field needs explicit intent (--clear-* flags, an emptied editor section, or --tags ""); an absent flag never clears.
---

# 15. Clearing is explicit

Status: Accepted
Category: Flags

Field flags cannot express "set to empty" without ambiguity, so the tool grew
explicit clearing rather than sentinel semantics. `--clear-assignee`,
`--clear-description`, `--clear-parent`, `--clear-depends-on`, `--clear-tags`
mirror the editor's clear-by-emptying. *(Settled: `--clear-assignee` became
`assign --none`/`unassign` (decision 14), and `--clear-tags` was never needed
because `--tags ""` already meant it. `--clear-description`, `--clear-parent`
and `--clear-depends-on` exist, and the intent travels to the store as an
explicit `ClearField` beside the values rather than as a sentinel. An emptied
editor section sets the same intent, which is what makes clear-by-emptying
actually clear: before this, an emptied description reached the store as "" and
was read as "unchanged".)*
*(Resolved for tags: the ambiguity was between "flag absent" and "flag given
empty", which is a question about the command line rather than about the value
— `flagWasSet` answers it with the flag set's own record of what was given, so
`--tags ""` clears and an unmentioned `--tags` changes nothing. The editor's
cleared-tags path carries the same information as an explicit "the form
differs", which is what keeps it out of the no-change guard. `--assignee ""` is
an unassigned ticket, not a request to clear it, which is why the holder has
its own call instead. For the fields whose empty value is a legitimate setting,
the clear flags above carry the intent separately — see the settled note.)*

**Why the empty-section rule of ADR 6 does not apply to the holder.** ADR 6
says an empty editor section clears its field. That rule does not apply to
`assignee`: the holder has its own command (`dingles assign --none`, or the
`unassign` alias), and `update`'s empty value means "unchanged", so an emptied
`assignee` section in the editor form does not unassign the ticket. Use
`dingles assign --none <id>` to leave it held by nobody.
