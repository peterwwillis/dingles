---
summary: list, show, tree and ready render what they can and warn about broken references; a missing ID is still a fatal error.
---

# 2. Reads never fail on bad data

Status: Accepted
Category: Cross-cutting rules

Reads never fail on bad data where the data can still be read: `list`, `show`,
`tree` and `ready` render what they have and *warn* about missing dependencies.
An operation on an ID that does not exist is a fatal error.
