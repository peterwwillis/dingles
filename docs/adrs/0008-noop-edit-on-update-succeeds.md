---
summary: An --edit update that changes nothing succeeds, because the update was already complete.
---

# 8. A no-op `--edit` on `update` succeeds

Status: Accepted
Category: Editor (`--edit`) semantics

The update was already complete; nothing needed changing is not a failure.
(`update` currently prints `No changes to issue <id>`.)
