---
summary: show prints every field, version, hash and comment ID, and warns on stderr about missing dependencies.
---

# 26. `show` shows everything the ticket has

Status: Accepted
Category: Views

Includes the fields it does not print today and comment IDs, and validates
dependencies: missing ones appear as an additional warning entry naming the
missing ID. Showing an issue with missing dependencies is still success.
*(Settled: the table prints every field, with `Parent:`, `Depends On:` and
`Tags:` present even when empty, plus `Version:`, `Hash:` and a comment ID per
comment. Warnings use doctor's entry shape (`warning: <message>` +
`code: missing-dependency`) and go to **stderr in both formats**, so
`show --format json` on stdout stays parseable.)*
