---
summary: A repeat close through the alias succeeds idempotently and does not restamp the ticket.
---

# 12. Closing an already-closed ticket via the `close` alias failing is fine

Status: Accepted
Category: Lifecycle

Aliases are allowed to refuse what they cannot do. *(Settled the other way: the
alias goes through `update`, so a repeat close succeeds and is idempotent.
`applyStatusFields` re-records `closed_at`/`closed_reason` only when the status
actually changes or the closed reason differs, so `close --force` cannot
restamp a ticket it did not re-close.)*
