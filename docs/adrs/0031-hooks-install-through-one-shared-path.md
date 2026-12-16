---
summary: Hooks install into the real hooks directory via git rev-parse --git-path hooks, refresh only marked hooks and never clobber a foreign one.
---

# 31. Hooks are installed into the directory git reports

Status: Accepted
Category: Hooks and init

`dingles hooks` installs the generated hooks into the directory
`git rev-parse --git-path hooks` reports, so a linked worktree (where `.git` is
a file) and a configured `core.hooksPath` are honoured instead of a hard-coded
`.git/hooks`. `dingles hooks --shared` installs them to `.dingles-hooks/` and
sets `core.hooksPath` to it. Regenerating the `.dingles/hooks` defaults refreshes
only files carrying the dingles marker (a user-edited hook is kept), and
installing leaves a hook dingles did not generate alone and reports it rather
than replacing it. `dingles hooks` is the only installer command; there is no
separate `init --hooks` flag. *(Implemented.)*
