---
summary: Field flags seed the editor form alongside --edit instead of fighting it.
---

# 7. `--edit` composes with field flags by pre-populating them

Status: Accepted
Category: Editor (`--edit`) semantics

Flags given alongside `--edit` seed the editor form rather than fighting it.
*(Implemented: `cmdCreate` and `cmdUpdate` pass the flag values into the form as
its starting state; a value the user then edits in the form wins over the flag
it was seeded from.)*
