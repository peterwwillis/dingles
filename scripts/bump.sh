#!/usr/bin/env bash
# Bump the version for the commits since the last tag: derive the bump type
# from conventional commit subjects, add the new version's section to
# CHANGELOG.md, commit, and tag. Never pushes, never publishes (release.sh
# does that). Unparseable commit subjects prompt interactively, or abort
# with --non-interactive.
# Usage: scripts/bump.sh [--non-interactive]
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

NONINTERACTIVE=0
case "${1:-}" in
    "") ;;
    --non-interactive) NONINTERACTIVE=1 ;;
    *) printf 'usage: scripts/bump.sh [--non-interactive]\n' >&2; exit 1 ;;
esac

_die() { printf 'Error: %s\n' "$*" >&2; exit 1; }
desc() { local t="${1#*:}"; printf '%s' "${t# }"; }

[ -z "$(git status --porcelain --untracked-files=no)" ] || _die "Working tree must be clean"
[ "$(git rev-parse --abbrev-ref HEAD)" = main ]        || _die "Must be on main branch"
git fetch origin main
[ "$(git rev-list --count HEAD..origin/main)" = 0 ]    || _die "Local branch not in sync with origin/main"

LAST_TAG=$(git describe --tags --abbrev=0 2>/dev/null || echo "")
RANGE=${LAST_TAG:+"$LAST_TAG.."}HEAD
[ -n "$(git log --oneline -1 $RANGE 2>/dev/null)" ] || _die "No commits since ${LAST_TAG:-the start}; nothing to bump"

HAS_MAJOR=0
HAS_MINOR=0
FEATS=""
FIXES=""
OTHERS=""
UNPARSED=""

mapfile -t LINES < <(git log --no-merges --pretty='%h|%s' $RANGE)
for line in "${LINES[@]}"; do
    [ -n "$line" ] || continue
    hash="${line%%|*}"
    subject="${line#*|}"
    case "$subject" in
        feat\(*\)!:*|feat!:*)
            HAS_MAJOR=1
            FEATS="${FEATS:+$FEATS
}- $(desc "$subject") ($hash)"
            ;;
        feat\(*\):*|feat:*)
            HAS_MINOR=1
            FEATS="${FEATS:+$FEATS
}- $(desc "$subject") ($hash)"
            ;;
        fix\(*\)!:*|fix!:*)
            HAS_MAJOR=1
            FIXES="${FIXES:+$FIXES
}- $(desc "$subject") ($hash)"
            ;;
        fix\(*\):*|fix:*)
            FIXES="${FIXES:+$FIXES
}- $(desc "$subject") ($hash)"
            ;;
        chore:*|docs:*|refactor:*|perf:*|style:*|test:*|ci:*|build:*|revert:*|chore\(*\):*|docs\(*\):*|refactor\(*\):*|perf\(*\):*|style\(*\):*|test\(*\):*|ci\(*\):*|build\(*\):*|revert\(*\):*)
            OTHERS="${OTHERS:+$OTHERS
}- ${subject#*:} ($hash)"
            ;;
        *)
            UNPARSED="${UNPARSED}${subject}
"
            if [ "$NONINTERACTIVE" = 1 ]; then :; else
                printf 'Cannot classify commit: %s\nBump for this commit? [m]ajor / [n]inor / [p]atch / [s]kip: ' "$subject" >&2
                read -r ans || _die "Aborted"
                case "$ans" in
                    m) HAS_MAJOR=1; OTHERS="${OTHERS:+$OTHERS
}- $(desc "$subject") ($hash)" ;;
                    n) HAS_MINOR=1; OTHERS="${OTHERS:+$OTHERS
}- $(desc "$subject") ($hash)" ;;
                    p) OTHERS="${OTHERS:+$OTHERS
}- $(desc "$subject") ($hash)" ;;
                    s) : ;;
                    *) _die "Unrecognized answer: $ans" ;;
                esac
            fi
            ;;
    esac
done

if [ -n "$UNPARSED" ] && [ "$NONINTERACTIVE" = 1 ]; then
    _die "Could not classify these commit subjects; fix them or rerun interactively:
$UNPARSED"
fi
if [ -z "$FEATS" ] && [ -z "$FIXES" ] && [ -z "$OTHERS" ]; then
    _die "No commit survived classification; nothing to record"
fi

CURRENT=${LAST_TAG:-v0.0.0}
M=${CURRENT#v}; N=${M#*.}; M=${M%%.*}
P=${N#*.}; N=${N%%.*}
if [ "$HAS_MAJOR" = 1 ]; then
    BUMP="major"; M=$((M + 1)); N=0; P=0
elif [ "$HAS_MINOR" = 1 ]; then
    BUMP="minor"; N=$((N + 1)); P=0
else
    BUMP="patch"; P=$((P + 1))
fi
VERSION="v$M.$N.$P"

if git rev-parse -q --verify "refs/tags/$VERSION" >/dev/null; then
if grep -q "^## $VERSION" CHANGELOG.md; then
    _die "CHANGELOG.md already has a $VERSION section; was a bump interrupted?"
fi
    _die "Tag $VERSION already exists"
fi

SECTION="## $VERSION ($(date +%F))"
if [ -n "$FEATS" ]; then
    SECTION="$SECTION

### Features

$FEATS"
fi
if [ -n "$FIXES" ]; then
    SECTION="$SECTION

### Fixes

$FIXES"
fi
if [ -n "$OTHERS" ]; then
    SECTION="$SECTION

### Other changes

$OTHERS"
fi

awk -v sec="$SECTION" '
    /^# Changelog$/ { print; print ""; printf "%s", sec; print ""; next }
    { print }
' CHANGELOG.md > CHANGELOG.md.tmp
mv CHANGELOG.md.tmp CHANGELOG.md

[[ "$(grep -m1 '^## ' CHANGELOG.md)" == "## $VERSION"* ]] ||
    _die "Failed to insert the $VERSION section into CHANGELOG.md"

git add CHANGELOG.md
git commit -m "chore: release $VERSION"
git tag -a "$VERSION" -m "Release $VERSION"
echo "Bumped to $VERSION (bump: $BUMP). Nothing pushed; push with: git push origin main \"$VERSION\""
