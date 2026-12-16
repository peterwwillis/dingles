---
summary: Every branch-mode store write is logged to dingles-audit.jsonl, and the new disable_audit_log config key turns that log off.
---

# 38. The audit log can be disabled with `disable_audit_log`

Status: Accepted
Category: Storage

Every branch-mode store write now appends a line to
`$(git rev-parse --git-dir)/dingles-audit.jsonl`: ticket file writes (`write`),
removals (`remove`), commits (`commit`), refreshes that wrote files (`refresh`),
merges (`merge`) and repairs (`repair`). This completes ADR 36's rule that a
store write is never invisible in the command log: a plain `create`, `update`,
`assign`, `claim` or comment without a commit used to leave no audit line.

The config key `disable_audit_log` (boolean, default `false`) turns the log off
completely. ADR 36's "every write appends one JSON line" rule does not apply
when this key is `true`: the operator has explicitly chosen to give up the
command attribution that log provides. Ticket storage, history and every other
command are unaffected; only the local diagnostic file stops being written. The
default keeps ADR 36 in force.

This applies to branch mode, which is where the command log lives. Current mode
keeps its own append-only `events.jsonl` ticket history and does not use the
audit log.
