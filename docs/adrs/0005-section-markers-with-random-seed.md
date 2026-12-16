---
summary: Editor form markers carry a random per-session seed so ticket text cannot forge one.
---

# 5. Section markers with a random per-session seed

Status: Accepted
Category: Editor (`--edit`) semantics

The form is rendered with explicit markers that embed a random seed, so text
dumped into the description or a comment cannot be mistaken for a real marker.
*(Implemented: `renderEditorForm` and `parseIssueFromEditor` in
`cmd/dingles/main.go`; `internal/editor` splits `$EDITOR` into program and
arguments.)*
