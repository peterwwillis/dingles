---
summary: list validates --format, loads through the schema, and does nothing else.
---

# 25. `list` lists

Status: Accepted
Category: Views

It validates `--format`, loads through the schema, and does not verify
dependencies or print metadata. *(Settled: an unknown `--format` is an error
naming the accepted values, never a fallback to the table renderer — the same
rule every other view follows.)*
