# Agent Instructions

## Development Practices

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

<!-- END DINGLES INTEGRATION -->

