---
summary: Commands report success or failure for their own work only; unhealthy data is not a failure, and --strict is the opt-in exception for CI.
---

# 1. Exit codes are uniform

Status: Accepted
Category: Cross-cutting rules

Every command exits non-zero when that command fails and zero when it succeeds.
Success and failure are defined per command: a command that managed to do what
it is for succeeded, even if the data it reported is unhealthy. `status`
therefore exits 0 on a bad report; `--strict` exists for CI that wants a
non-zero exit on findings. There is no "exit non-zero because the storage looks
bad" mode outside `--strict`.
