---
summary: dingles hook <name> in Go decides the pre-push policy; the shell hook only execs it.
---

# 30. The pre-push policy lives in Go

Status: Accepted
Category: Hooks and init

`dingles hook <name>` decides; the installed hook is a shim that execs it, so
the hook and the tool cannot read the configuration differently. A missing
binary warns and allows the push. *(Implemented.)*
