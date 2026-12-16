---
summary: close and open are argv-rewriting aliases into update, which is the only core write path.
---

# 10. `update` is the single core write path

Status: Accepted
Category: Lifecycle

`close` and `open` are aliases that call it with the right status; they accept
the options `update` accepts. `reopen` is not an alias; `open` is. An alias must
not be given a conflicting `--status` (`close --status open` is an error), and
`close --edit` must enforce the closed status. *(Settled: `cmdStatusAlias`
rewrites argv into `update --status <status>` before `cmdUpdate` parses it, so
there is one write path — `CLI.Close` and `store.CloseIssue` are gone.
`aliasUpdateArgs` refuses a contradicting `--status` and accepts a redundant
one, before any store call.)*
