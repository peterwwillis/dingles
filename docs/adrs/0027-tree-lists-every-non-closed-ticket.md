---
summary: tree lists every non-closed ticket (with --closed), nests children then dependents, and draws each ticket once.
---

# 27. `tree` lists every non-closed ticket

Status: Accepted
Category: Views

With `--closed` available to include closed ones. Open parents appear with their
open dependencies nested beneath them; nothing is excluded except closed
tickets; a tree on a non-existent ticket is a fatal error. Drawing **B**:
children nested, dependencies nested below, an issue drawn once at its first
position and later references shown as `→ ding-x (see above)`. *(Settled:
`Parent` edges nest as children first, then `DependsOn` edges nest the blocked
tickets beneath the blocker they name — "parent" in `dep add child parent`
terms; roots are tickets nested nowhere; `--all` stays as the documented alias
of `--closed`.)*
