---
summary: Hooks install into the real hooks directory via git rev-parse --git-path hooks, refresh only marked hooks and never clobber a foreign one.
---

# 31. Hooks are installed through one shared path

Status: Accepted
Category: Hooks and init

Hooks are installed into the real hooks directory
(`git rev-parse --git-path hooks`), refresh only hooks carrying the dingles
marker, and never clobber a foreign hook. `dingles init --hooks` runs
`dingles hooks`. *(Implemented.)*
