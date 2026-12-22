# Repairing `.dingles/config.json`

`.dingles/config.json` is user-owned. dingles writes it once, when the file does
not exist, and after that only *you* change it — with one exception noted below.

There is deliberately **no repair that regenerates the file**. A regeneration
looks safe and is not: it rewrites the document from the keys the running binary
happens to know, so every option it does not know disappears, and the declared
`schema_version` is reset to that binary's version. On a file written by a newer
dingles that means losing the new options *and* downgrading the file, which is
worse than leaving a suboptimal value in place.

So a repair is only ever allowed to do one of these two things:

1. change **one specific value** the user asked to change, leaving every other
   key byte-for-byte as it was, or
2. report the problem and let the user decide.

"Something looks wrong, so write the defaults back" is never a repair.

## Specific problems, specific responses

| Problem | What dingles does | What you can do |
|---------|-------------------|-----------------|
| `schema_version` is **higher** than this binary's | Warns on every command, reports `schema-ahead` in `dingles status` / `dingles doctor`, and never rewrites the file. Exits with an error instead of warning when `fail_on_newer_schema` is `true` | Upgrade dingles. Downgrading the file by hand is possible but loses whatever the newer version added |
| `schema_version` is **absent** or **lower** | Reports `legacy-config` as a warning. The file still loads: pre-2.1 keys (`mode`, `auto_sync`) are read and mapped. An `auto_sync: true` is reported separately as `legacy-auto-sync`, because it maps onto `auto_commit` only: the key promised a push that no longer happens | `dingles config --schema` prints the format this build writes, key by key. `dingles doctor --upgrade --fix` migrates the file **additively**: missing documented keys are added at their effective values, `mode`/`auto_sync` are dropped after mapping, `_documentation` is refreshed, and every existing value and unknown key is preserved (the previous file is kept as `config.json.bak`). Nothing rewrites a config *implicitly*: `--upgrade` is the explicit opt-in |
| `storage_mode` is an invalid value (e.g. `"sqlite"`) | Every command fails with `invalid storage mode` | Set it to `current` or `branch` by hand, **or** run `dingles init --mode current` / `--mode branch`. `--mode` is the one key-level repair: it rewrites only `storage_mode`, and only after checking that the rest of the file still loads. It refuses to touch a file whose `schema_version` is newer than the binary |
| The file is not valid JSON | Every command fails with the parse error, including the line and offset Go reports | Fix the syntax. dingles cannot repair this: it cannot tell a typo from an option it does not understand |
| A key is misspelled or unknown | Ignored, preserved in the file, and never removed. Unknown keys are how a newer dingles stores its options, so they are treated as data, not noise | Nothing, unless the key was meant to be a documented option |
| `issues_branch` names a branch that does not exist | Reported as `missing-storage-branch` (warning) and repaired only by `dingles doctor --fix-branches`, which commits the working copy to it (an empty parentless commit when there are no tickets yet) | `dingles doctor --fix-branches`, or create the branch yourself |
| `auto_commit` / `auto_push` are set oddly (e.g. `auto_push` without `auto_commit`) | Nothing. An unset push simply never happens | Edit the values |
| `auto_sync: true` from a pre-2.1 config | Commits, never pushes; reported as `legacy-auto-sync` on every command and in `dingles status` | Add `"auto_push": true` next to `auto_commit` if you want the push the old key promised |
| `_documentation` is missing or out of date | Nothing on its own; it is documentation, not configuration | `dingles doctor --upgrade --fix` refreshes it (that is the one non-additive edit a migration makes), or run `dingles config --schema` to read the same text |

## Why `--mode` is allowed to write

`dingles init --mode current|branch` is the documented way to switch storage
mode, so it must be able to change one value in a file that already exists. It:

- reads the file, sets `storage_mode`, and keeps every other key — including keys
  this binary does not know;
- validates the result before writing, so a file that would still not load is
  left untouched;
- refuses a file whose `schema_version` is newer than the binary, and warns
  instead of editing something it does not fully understand;
- writes the file only after all of that. `dingles init` without `--mode` never
  writes an existing config file at all.

## What `dingles doctor --fix` does with config findings

It reports them and declines to act, in the same output where it lists the
repairs it did perform. `legacy-config` and `schema-ahead` stay in the
`Remaining:` list afterwards, because they are decisions for you, not drift for
the tool to clean up. Exit status stays `0`: finding and reporting a problem is
not a failure.
