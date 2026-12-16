---
summary: blocked is a fifth lifecycle status; set with update --status blocked, excluded from ready, listed and counted, and carries no extra metadata.
---

# 39. `blocked` is a fifth lifecycle status

Status: Accepted
Category: Lifecycle

A ticket can be marked blocked with `dingles update --status blocked`. It goes
through the same single write path as every other status (decision 10): there is
no new command and no alias, because blocked is a state of the ticket, not an
action with side effects. Every transition to and from blocked is allowed, like
any other status transition; `claim` and `close` still move to `in_progress` and
`closed`.

`blocked` carries no metadata of its own. Only `closed` has `closed_at` and
`closed_reason` (decision 11), and moving a closed ticket to blocked clears them
like any other departure from closed.

Readiness (decision 20) is unchanged in rule and now also excludes blocked
tickets by construction: ready requires `open`, so a blocked ticket is hidden,
and so is any ticket that depends on it. `list` and `tree` (decision 27) show
blocked tickets by default because they are not closed; `tree` marks them `!`.

`stats` (decision 28) reports five numbers — total, open, in_progress, blocked
and closed — and publishes `blocked` in `--format json`. This replaces decision
28's four-number rule: the lifecycle now has a fifth state, so four counts
could not add up to the total that decision requires.
