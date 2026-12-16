---
summary: A close reason is optional and belongs to update, not only close; a reason without a close is a usage error.
---

# 11. A close reason is optional

Status: Accepted
Category: Lifecycle

`--reason` belongs to `update`, not only to `close`, and both record it
identically. *(Settled: `update --reason` is threaded through `CLI.Update` into
`UpdateIssueWithComment`, which passes it to `applyStatusFields` in both
stores. A reason without `--status closed` is a usage error rather than a
stored note the next reopen would clear.)*
