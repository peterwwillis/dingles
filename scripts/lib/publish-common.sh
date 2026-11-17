# shellcheck shell=bash
# Shared helpers for the release tooling: bump.sh, release.sh and publish.sh.
# Sourced, never executed. The caller sets -euo pipefail; these helpers die
# loudly instead of returning partial state so a caller can never act on an
# ambiguous answer.

pr_die  () { printf 'Error: %s\n' "$*" 1>&2 ; exit 1 ; }
pr_warn () { printf 'Warning: %s\n' "$*" 1>&2 ; }
pr_note () { printf '%s\n' "$*" 1>&2 ; }
pr_say  () { printf '%s\n' "$*" ; }
pr_step () { printf '\n== %s\n' "$*" 1>&2 ; }

PR_SEMVER_RE='^v[0-9]+\.[0-9]+\.[0-9]+$'
# Types the tooling can classify. scripts/hooks/commit-msg enforces the same
# list at commit time, so this set should never be a surprise at release time.
PR_TYPES='feat|fix|docs|chore|refactor|test|ci|build|perf|style|revert'

pr_at_root () { cd "$(git rev-parse --show-toplevel)" ; }

pr_require_clean_main () {
    [ -z "$(git status --porcelain --untracked-files=no)" ] ||
        pr_die "Working tree must be clean"
    [ "$(git rev-parse --abbrev-ref HEAD)" = main ] ||
        pr_die "Must be on main branch"
}

# Everything the audit needs about main being in step with origin.
pr_sync () {
    git fetch -q --prune --tags origin main || pr_die "Cannot fetch origin/main"
    pr_require_synced
}

pr_require_synced () {
    local behind ahead
    behind=$(git rev-list --count HEAD..origin/main)
    ahead=$(git rev-list --count origin/main..HEAD)
    [ "$behind" = 0 ] || pr_die "Local main is $behind commit(s) behind origin/main"
    [ "$ahead"  = 0 ] || pr_die "Local main is $ahead commit(s) ahead of origin/main; push first"
}

# The publishing path pushes main itself, so local commits waiting to go out are
# the normal case there; only a diverged (behind) main is unacceptable.
pr_require_not_behind () {
    local behind
    behind=$(git rev-list --count HEAD..origin/main)
    [ "$behind" = 0 ] || pr_die "Local main is $behind commit(s) behind origin/main; pull first"
}

# Highest vX.Y.Z tag by version order. Deliberately not `git describe`: that
# follows ancestry and silently ignored the v2.1-v2.4 release commits that had
# no tags, which is how a bogus v2.0.2 almost got cut.
# pr_ge <a> <b> -> true when version a >= version b (semver order).
pr_ge () {
    [ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | head -1)" = "$2" ]
}

# Oldest version the automation is responsible for. Tags below it may predate
# tag hygiene or CI-built artifacts; they are reported, never back-filled, so a
# run can never start rebuilding ancient trees by surprise.
pr_floor () { printf '%s\n' "${PUBLISH_FLOOR:-v2.1.0}" ; }

pr_highest_tag () {
    git tag --list | grep -E "$PR_SEMVER_RE" | sort -V | tail -1
}

pr_lowest_tag () {
    git tag --list | grep -E "$PR_SEMVER_RE" | sort -V | head -1
}

# pr_release_commits -> "hash|vX.Y.Z" for every release commit at or above the
# oldest tag that exists. History before tag hygiene began (v1.1.0-v2.0.0 were
# tagged nowhere) is deliberately out of scope: demanding tags for it would make
# every check fail forever.
pr_release_commits () {
    local floor version hash
    floor="$(pr_lowest_tag)"
    git log origin/main --no-merges --pretty='%H|%s' 2>/dev/null |
        grep -E '\|chore: release v[0-9]+\.[0-9]+\.[0-9]+$' |
        sed 's/|chore: release /|/' |
        while IFS='|' read -r hash version; do
            [ -n "$hash" ] || continue
            if [ -n "$floor" ] &&
               [ "$(printf '%s\n%s\n' "$floor" "$version" | sort -V | head -1)" != "$floor" ]; then
                continue
            fi
            printf '%s|%s\n' "$hash" "$version"
        done
}

pr_tag_commit () { git rev-parse -q --verify "refs/tags/$1^{commit}" 2>/dev/null ; }

pr_remote_tag_commit () {
    local sha
    sha=$(git ls-remote --tags origin "refs/tags/$1^{}" 2>/dev/null | awk '{print $1}')
    [ -n "$sha" ] || sha=$(git ls-remote --tags origin "refs/tags/$1" 2>/dev/null | awk '{print $1}')
    printf '%s\n' "$sha"
}

# pr_classify <subject> -> major | minor | patch | skip | unknown
pr_classify () {
    local subject="$1" type bang=""
    case "$subject" in
        'Merge '*|'Revert '*|'fixup!'*|'squash!'*|'amend!'*) printf 'skip' ; return 0 ;;
        'chore: release v'*) printf 'skip' ; return 0 ;;
    esac
    [[ "$subject" =~ ^([A-Za-z]+)(\([^\)]*\))?(!)?:\ .+ ]] || { printf 'unknown' ; return 0 ; }
    type="${BASH_REMATCH[1]}"
    bang="${BASH_REMATCH[3]}"
    case "$type" in
        feat)
            if [ -n "$bang" ]; then printf 'major' ; else printf 'minor' ; fi
            return 0 ;;
        fix)
            if [ -n "$bang" ]; then printf 'major' ; else printf 'patch' ; fi
            return 0 ;;
        docs|chore|refactor|test|ci|build|perf|style|revert) printf 'patch' ; return 0 ;;
    esac
    printf 'unknown'
}

# pr_desc <subject> -> the bullet text, without the type prefix and its space.
pr_desc () { local t="${1#*:}" ; printf '%s' "${t# }" ; }

# pr_next_version <current> <major|minor|patch>
pr_next_version () {
    local cur="${1#v}" m n p
    m="${cur%%.*}" ; n="${cur#*.}" ; p="${n#*.}" ; n="${n%%.*}"
    case "$2" in
        major) printf 'v%d.0.0\n' "$((m + 1))" ;;
        minor) printf 'v%d.%d.0\n' "$m" "$((n + 1))" ;;
        patch) printf 'v%d.%d.%d\n' "$m" "$n" "$((p + 1))" ;;
        *) pr_die "pr_next_version: unknown bump '$2'" ;;
    esac
}

# pr_plan_section <version> <range> -> the changelog section for that range on stdout.
# Classifies every commit; an unclassifiable subject is fatal, because guessing
# the bump type is exactly what the automation must never do.
pr_plan_section () {
    local version="$1" range="$2" line hash subject kind feats="" fixes="" others="" unknown=""
    while IFS= read -r line; do
        [ -n "$line" ] || continue
        hash="${line%%|*}"
        subject="${line#*|}"
        kind="$(pr_classify "$subject")"
        case "$kind" in
            skip) continue ;;
            unknown) unknown="$unknown  $hash $subject\n" ; continue ;;
            major|minor) feats="$feats- $(pr_desc "$subject") ($hash)\n" ;;
            patch)
                case "$subject" in
                    fix*) fixes="$fixes- $(pr_desc "$subject") ($hash)\n" ;;
                    *)    others="$others- $(pr_desc "$subject") ($hash)\n" ;;
                esac ;;
        esac
    done < <(git log --no-merges --pretty='%h|%s' "$range")

    [ -z "$unknown" ] || pr_die "$(printf 'Cannot classify these commits; the release tooling will not guess:\n%b' "$unknown")Fix the subjects (or rerun scripts/bump.sh interactively for a one-off) and try again."
    [ -n "$feats$fixes$others" ] || pr_die "No commit in $range survived classification; nothing to record"

    local section="## $version ($(date +%F))"
    [ -z "$feats" ]  || section="$section\n\n### Features\n\n${feats%\\n}"
    [ -z "$fixes" ]  || section="$section\n\n### Fixes\n\n${fixes%\\n}"
    [ -z "$others" ] || section="$section\n\n### Other changes\n\n${others%\\n}"
    printf '%b\n' "$section"
}

# pr_bump_of <range> -> major|minor|patch (or skip when the range is only docs)
pr_bump_of () {
    local line subject kind major=0 minor=0 any=0
    while IFS= read -r line; do
        [ -n "$line" ] || continue
        subject="${line#*|}"
        kind="$(pr_classify "$subject")"
        case "$kind" in
            major) major=1 ; any=1 ;;
            minor) minor=1 ; any=1 ;;
            patch) any=1 ;;
            unknown) pr_die "Cannot classify commit: $subject" ;;
        esac
    done < <(git log --no-merges --pretty='%h|%s' "$1")
    if [ "$major" = 1 ]; then printf 'major'
    elif [ "$minor" = 1 ]; then printf 'minor'
    elif [ "$any" = 1 ]; then printf 'patch'
    fi
}

# pr_cut_release: changelog section + release commit + annotated tag.
# Nothing is pushed, nothing is built. Prints the new version on stdout and
# every human-facing line on stderr, so callers can capture the version alone.
pr_cut_release () {
    pr_require_clean_main
    if [ "${PR_ALLOW_AHEAD:-0}" = 1 ]; then pr_require_not_behind; else pr_require_synced; fi

    local last range bump version section insert
    last="$(pr_highest_tag)"
    range="${last:+$last..}HEAD"
    [ -n "$(git log --no-merges --oneline "$range" 2>/dev/null)" ] ||
        pr_die "No commits since ${last:-the start}; nothing to bump"

    bump="$(pr_bump_of "$range")"
    [ -n "$bump" ] || pr_die "Commits since ${last:-the start} only carry release commits; nothing to bump"
    version="$(pr_next_version "${last:-v0.0.0}" "$bump")"

    git rev-parse -q --verify "refs/tags/$version" >/dev/null && pr_die "Tag $version already exists"
    grep -q "^## $version" CHANGELOG.md 2>/dev/null && pr_die "CHANGELOG.md already has a $version section; was a bump interrupted?"

    section="$(pr_plan_section "$version" "$range")"
    awk -v sec="$section" '
        /^# Changelog$/ { print; print ""; printf "%s\n", sec; print ""; next }
        { print }
    ' CHANGELOG.md > CHANGELOG.md.tmp
    mv CHANGELOG.md.tmp CHANGELOG.md

    [[ "$(grep -m1 '^## ' CHANGELOG.md)" == "## $version"* ]] ||
        pr_die "Failed to insert the $version section into CHANGELOG.md"

    git add CHANGELOG.md
    git commit -q -m "chore: release $version"
    git tag -a "$version" -m "Release $version"
    pr_note "Cut $version ($bump bump) from ${last:-the start}; tag created locally"
    printf '%s\n' "$version"
}

# --- forge ----------------------------------------------------------------

pr_forge_init () {
    local url
    url="$(git remote get-url origin)" || pr_die "No origin remote"
    url="${url%.git}"
    PR_OWNER="${url%/*}" ; PR_OWNER="${PR_OWNER##*[/:]}"
    PR_REPO="${url##*[/:]}"
    PR_API="https://codeberg.org/api/v1/repos/$PR_OWNER/$PR_REPO"
}

# pr_token: the Codeberg token, with an error that names the fix. Called before
# any build so a locked 1Password session cannot eat a five-minute test run.
pr_token () {
    local item="${CODEBERG_TOKEN_OP_ITEM:-}" tok
    [ -n "$item" ] || pr_die "CODEBERG_TOKEN_OP_ITEM is not set (expected in .env)"
    tok="$(op item get "$item" --fields label=credential --reveal 2>/dev/null)" ||
        pr_die "Cannot read the Codeberg token from 1Password item '$item'. Unlock 1Password (approve the biometric prompt) and rerun; nothing was changed."
    [ -n "$tok" ] || pr_die "1Password returned an empty token for item '$item'"
    printf '%s\n' "$tok"
}

pr_silent_token () {
    local item="${CODEBERG_TOKEN_OP_ITEM:-}" tok
    [ -n "$item" ] || return 0
    tok="$(op item get "$item" --fields label=credential --reveal 2>/dev/null)" || return 0
    printf '%s\n' "$tok"
}

# pr_release_json <version> -> the release JSON on stdout, empty when absent.
pr_release_json () {
    local version="$1" body code
    body="$(curl -sS --max-time 30 -w '\n%{http_code}' \
        -H "Authorization: token $PR_TOKEN" "$PR_API/releases/tags/$version")" || return 1
    code="${body##*$'\n'}"
    body="${body%$'\n'*}"
    case "$code" in
        200) printf '%s' "$body" ;;
        404) : ;;
        *) pr_warn "GET releases/tags/$version answered HTTP $code" ; return 1 ;;
    esac
}

pr_release_id () {
    local json
    json="$(pr_release_json "$1")" || return 1
    [ -n "$json" ] || return 0
    printf '%s' "$json" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])' 2>/dev/null || true
}

pr_release_assets () {
    local json
    json="$(pr_release_json "$1")" || return 1
    [ -n "$json" ] || return 0
    printf '%s' "$json" | python3 -c 'import json,sys
for a in json.load(sys.stdin).get("assets") or []: print(a["name"])' 2>/dev/null || true
}

# The twelve asset names every release carries.
pr_expected_assets () {
    local os arch
    for os in linux darwin windows; do
        for arch in amd64 arm64; do
            printf 'dingles-%s-%s.zip\n' "$os" "$arch"
            printf 'dingles-%s-%s.zip.sha256\n' "$os" "$arch"
        done
    done
}