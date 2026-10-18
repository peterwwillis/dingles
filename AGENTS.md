# Agent Instructions

## Development Practices

### Running Tests

**Always run a build (which itself also runs all the tests) before finalizing any changes:**

```bash
make build
```

This runs unit, integration, and E2E tests. Use `make test-unit`, `make test-integration`, or `make test-e2e` for individual test layers.

### Temporary Directories

When creating temporary directories for testing or development:
- Use `mktemp -d` to generate a unique temporary directory
- Do NOT use hardcoded paths like `/tmp/test-xyz`
- Always clean up temporary directories after use

```bash
# Good
TMPDIR=$(mktemp -d)
# ... do work ...
rm -rf "$TMPDIR"

# Bad
mkdir /tmp/test-myapp
```

<!-- BEGIN DINGLES INTEGRATION -->

## Issue Tracking

This project uses **dingles** for issue tracking. Read [.dingles/README.md](.dingles/README.md) for full instructions.

**IMPORTANT**: Do NOT use markdown TODOs, task lists, or external issue trackers.

**NEVER read, grep, or parse the `.dingles/` store directly** — enumerate and
search only via the CLI (`dingles list` / `ready` / `show`). The store's file
layout is an implementation detail; hand-handling it corrupts state.

**Change issue state only with `claim` / `close`** (`update` has no `--status`
flag). Set priority with `dingles update --priority`, reassign with
`dingles claim --assignee`.

<!-- END DINGLES INTEGRATION -->

