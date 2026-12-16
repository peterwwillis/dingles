---
summary: An omitted editor section means unchanged, a cleared one means empty, and an unchanged empty one means no change.
---

# 6. The editor is a diff, not a form

Status: Accepted
Category: Editor (`--edit`) semantics

A section omitted from the file means "leave that field alone". A section whose
body changed applies the new value; a section that had content and is now empty
means "clear this field"; a section that was empty before and is empty after
means "no change".
