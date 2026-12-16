---
summary: merge reads both storage layouts, adds missing tickets through the configured store's write path, and reports conflicts without overwriting.
---

# 24. `merge` consolidates across storage modes

Status: Accepted
Category: Dependencies and referential integrity

It reads every event the two storage modes hold, determines the configured
storage mode, and merges every issue it can find into it — the tool for tickets
created in a different mode than the one now configured.
*(Implemented: one reader (`mergeFiles`) yields the `.dingles` tree either from
the working copy or from a git ref, and one interpreter (`collectMergeIssues`)
reads both layouts out of it — `events.jsonl` through the same `replay` the
store uses, `issues/**/*.json` as documents. The configured store then imports
what it lacks through its own write path. It adds rather than overwrites:
agreeing content is "already here", a disagreement is reported as a conflict
with both copies left alone, and a disagreement inside the source imports
neither. The branch argument is the other half of the same tool — a whole
branch's `.dingles` tree read out of git without a checkout.)*
