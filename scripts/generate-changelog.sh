#!/bin/sh
# Generate changelog and determine next version from git log.
# Usage: scripts/generate-changelog.sh [last-tag]
# If no tag specified, uses the latest tag.
# Outputs: VERSION (to stdout), CHANGELOG.md (to dist/CHANGELOG.md)

set -eu

REPO_ROOT="$(git rev-parse --show-toplevel)"
cd "$REPO_ROOT"

# Find last tag if not provided
if [ -n "${1:-}" ]; then
    LAST_TAG="$1"
else
    LAST_TAG=$(git describe --tags --abbrev=0 2>/dev/null || echo "")
fi

# Get current version for reference
if [ -n "$LAST_TAG" ]; then
    CURRENT_VERSION="$LAST_TAG"
    GIT_LOG_ARGS="${LAST_TAG}..HEAD"
else
    CURRENT_VERSION="v0.0.0"
    GIT_LOG_ARGS="HEAD"
fi

echo "Last tag: $CURRENT_VERSION" >&2

# Analyze commits
FEAT_COUNT=0
FIX_COUNT=0
BREAKING_COUNT=0
OTHER_COUNT=0

FEATURES=""
FIXES=""
IMPROVEMENTS=""
DOCS=""
INTERNAL=""

# Check branch name for hints
BRANCH_NAME=$(git rev-parse --abbrev-ref HEAD 2>/dev/null || echo "")
case "$BRANCH_NAME" in
    feature/*|feat/*) FEAT_COUNT=$((FEAT_COUNT + 1)) ;;
    fix/*|hotfix/*) FIX_COUNT=$((FIX_COUNT + 1)) ;;
esac

# Process each commit using a temp file to avoid subshell issues
COMMIT_LOG=$(mktemp)
git log --pretty=format:"%H|%s|%an" $GIT_LOG_ARGS 2>/dev/null > "$COMMIT_LOG" || true

while IFS='|' read -r hash subject author; do
    # Skip empty lines
    [ -z "$hash" ] && continue

    # Skip merge commits
    case "$subject" in
        Merge\ *) continue ;;
    esac

    # Parse conventional commit prefixes
    case "$subject" in
        feat!:*|feat\(*\)!:*)
            BREAKING_COUNT=$((BREAKING_COUNT + 1))
            FEATURES="$FEATURES
- $subject ($hash)" ;;
        feat:*|feat\(*\):*)
            FEAT_COUNT=$((FEAT_COUNT + 1))
            FEATURES="$FEATURES
- $subject ($hash)" ;;
        fix!:*|fix\(*\)!:*)
            BREAKING_COUNT=$((BREAKING_COUNT + 1))
            FIXES="$FIXES
- $subject ($hash)" ;;
        fix:*|fix\(*\):*)
            FIX_COUNT=$((FIX_COUNT + 1))
            FIXES="$FIXES
- $subject ($hash)" ;;
        docs:*)
            DOCS="$DOCS
- $subject ($hash)" ;;
        refactor:*|perf:*|style:*)
            IMPROVEMENTS="$IMPROVEMENTS
- $subject ($hash)" ;;
        test:*|ci:*|chore:*|build:*)
            INTERNAL="$INTERNAL
- $subject ($hash)" ;;
        *)
            OTHER_COUNT=$((OTHER_COUNT + 1))
            INTERNAL="$INTERNAL
- $subject ($hash)" ;;
    esac
done < "$COMMIT_LOG"

rm -f "$COMMIT_LOG"

# Determine version bump
if [ "$BREAKING_COUNT" -gt 0 ]; then
    BUMP="major"
elif [ "$FEAT_COUNT" -gt 0 ]; then
    BUMP="minor"
elif [ "$FIX_COUNT" -gt 0 ]; then
    BUMP="patch"
else
    BUMP="none"
fi

# Calculate next version
MAJOR=$(echo "$CURRENT_VERSION" | sed 's/v//' | cut -d. -f1)
MINOR=$(echo "$CURRENT_VERSION" | sed 's/v//' | cut -d. -f2)
PATCH=$(echo "$CURRENT_VERSION" | sed 's/v//' | cut -d. -f3)

case "$BUMP" in
    major)
        MAJOR=$((MAJOR + 1))
        MINOR=0
        PATCH=0
        ;;
    minor)
        MINOR=$((MINOR + 1))
        PATCH=0
        ;;
    patch)
        PATCH=$((PATCH + 1))
        ;;
esac

NEXT_VERSION="v${MAJOR}.${MINOR}.${PATCH}"

echo "Next version: $NEXT_VERSION (bump: $BUMP)" >&2

# Generate changelog
mkdir -p dist

cat > dist/CHANGELOG.md << EOF
# $NEXT_VERSION

## Features
${FEATURES:-_No new features_}

## Bug Fixes
${FIXES:-_No bug fixes_}

## Improvements
${IMPROVEMENTS:-_No improvements_}

## Documentation
${DOCS:-_No documentation changes_}

## Internal
${INTERNAL:-_No internal changes_}

---
Generated from commits since $CURRENT_VERSION
EOF

# Write version file for CI consumption
echo "$NEXT_VERSION" > dist/VERSION

# Output version to stdout
echo "$NEXT_VERSION"
