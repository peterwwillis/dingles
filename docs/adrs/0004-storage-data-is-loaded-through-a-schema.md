---
summary: If a ticket loads through the schema, list lists it; list does not validate dependencies.
---

# 4. Storage data is loaded through a schema

Status: Accepted
Category: Cross-cutting rules

If a ticket loads through the schema without error, `list` lists it. `list` is
not responsible for validating the world; other commands own dependency checks.
