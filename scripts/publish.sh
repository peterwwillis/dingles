#!/usr/bin/env bash
# The one command that ships a release: audit, cut, gate, build, publish, verify.
#
# It converges instead of stepping through a script: git refs and the forge API
# are the only state, so running it again after a crash, a locked 1Password
# session, or a half-finished upload continues where the last run stopped and
# never publishes anything twice.
#
#   scripts/publish.sh              cut and publish everything pending
#   scripts/publish.sh --plan       print what would happen; changes nothing
#   scripts/publish.sh --check      exit 1 when something is pending or drifted
#   scripts/publish.sh --repair     create missing tags, upload missing assets
#   scripts/publish.sh --only vX.Y.Z  publish one already-cut version
#   scripts/publish.sh --no-publish   cut and push only, no forge calls
#   scripts/publish.sh --no-fetch     inspect local refs only
#
# Safety: never force-pushes, never moves or deletes a tag, never overwrites an
# existing release asset, and refuses to run on a dirty tree, an unsynced main,
# or a failing gate.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/publish-common.sh
. "$SCRIPT_DIR/lib/publish-common.sh"

# Repo settings such as CODEBERG_TOKEN_OP_ITEM live in ./.env. Sourcing it is
# how the token item name reaches the scripts; nothing is printed.
if [ -f ./.env ]; then
    set -a ; . ./.env ; set +a
fi

ACTION=publish
ONLY=""
DO_FETCH=1
NO_PUBLISH=0
DIST=dist
MANIFEST_DIR=$DIST/manifests

usage () {
    sed -n '2,20p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
}

while [ $# -gt 0 ]; do
    case "$1" in
        --plan)       ACTION=plan ;;
        --check)      ACTION=check ;;
        --repair)     ACTION=repair ;;
        --only)       ONLY="${2:?--only needs a version}" ; shift ;;
        --no-publish) NO_PUBLISH=1 ;;
        --no-fetch)   DO_FETCH=0 ;;
        --help|-h)    usage ; exit 0 ;;
        *) printf 'Error: unknown argument %s\n\n' "$1" >&2 ; usage >&2 ; exit 1 ;;
    esac
    shift
done

# --- audit ----------------------------------------------------------------

LAST_TAG=""
PENDING=""            # "hash|subject" lines of commits a release would cover
NEXT_BUMP=""
NEXT_VERSION=""
DRIFT=()              # human-readable drift lines
UNPUBLISHED=()        # tags with no forge release (filled once the token is known)

audit_git () {
    LAST_TAG="$(pr_highest_tag)"
    local range="${LAST_TAG:+$LAST_TAG..}HEAD" line hash subject kind
    PENDING=""
    while IFS= read -r line; do
        [ -n "$line" ] || continue
        hash="${line%%|*}" ; subject="${line#*|}"
        kind="$(pr_classify "$subject")"
        [ "$kind" = skip ] && continue
        PENDING+="$hash|$subject|$kind"$'\n'
    done < <(git log --no-merges --pretty='%h|%s' "$range")
    if [ -n "$PENDING" ]; then
        NEXT_BUMP="$(pr_bump_of "$range")"
        NEXT_VERSION="$(pr_next_version "${LAST_TAG:-v0.0.0}" "$NEXT_BUMP")"
    fi
}

# Release commits on main must have a tag, the tag must point at that commit,
# and it must be on origin. Every gap here is what left v2.1-v2.4 unpublishable.
audit_tags () {
    local line hash subject version tag_commit remote_commit
    while IFS= read -r line; do
        [ -n "$line" ] || continue
        hash="${line%%|*}" ; subject="${line#*|}"
        version="${subject#chore: release }"
        tag_commit="$(pr_tag_commit "$version" || true)"
        if [ -z "$tag_commit" ]; then
            DRIFT+=("$version: release commit $hash has no tag")
            continue
        fi
        if [ "$tag_commit" != "$hash" ]; then
            DRIFT+=("$version: tag points at $tag_commit but its release commit is $hash")
            continue
        fi
        if [ "$DO_FETCH" = 1 ]; then
            remote_commit="$(pr_remote_tag_commit "$version" || true)"
            [ -n "$remote_commit" ] || DRIFT+=("$version: tag exists locally but not on origin")
        fi
        grep -qE "^## ${version//./\\.}( |\$)" CHANGELOG.md 2>/dev/null ||
            DRIFT+=("$version: no '## $version' section in CHANGELOG.md")
    done < <(pr_release_commits)
}

# Tags whose release is missing on the forge. Needs a token; skipped silently
# when 1Password is locked so --check still works offline.
audit_forge () {
    local tag floor
    floor="$(pr_floor)"
    UNPUBLISHED=()
    pr_forge_init
    PR_TOKEN="$(pr_silent_token)"
    [ -n "${PR_TOKEN:-}" ] || return 0
    while IFS= read -r tag; do
        [ -n "$tag" ] || continue
        pr_ge "$tag" "$floor" || continue
        [ -n "$(pr_remote_tag_commit "$tag")" ] || continue
        [ -n "$(pr_release_id "$tag")" ] || UNPUBLISHED+=("$tag")
    done < <(git tag --list | grep -E "$PR_SEMVER_RE" | sort -V)
}

report_audit () {
    local n=0 line
    while IFS= read -r line; do n=$((n + 1)) ; done < <(printf '%s' "$PENDING")
    if [ -z "$PENDING" ]; then
        pr_say "Commits needing a release: none (highest tag ${LAST_TAG:-none})"
    else
        pr_say "Commits needing a release: $n since ${LAST_TAG:-the start} -> $NEXT_VERSION ($NEXT_BUMP)"
        printf '%s' "$PENDING" | while IFS='|' read -r hash subject kind; do
            [ -n "$hash" ] && printf '  %s %s [%s]\n' "$hash" "$subject" "$kind"
        done
    fi
    if [ ${#DRIFT[@]} -gt 0 ]; then
        pr_say "Drift (run with --repair to fix):"
        printf '  %s\n' "${DRIFT[@]}"
    fi
    if [ -n "${PR_TOKEN:-}" ]; then
        if [ ${#UNPUBLISHED[@]} -gt 0 ]; then
            pr_say "Tags with no Codeberg release: ${UNPUBLISHED[*]}"
        else
            pr_say "Tags with no Codeberg release: none (at or above $(pr_floor))"
        fi
    else
        pr_say "Codeberg release state: not inspected (1Password locked)"
    fi
}

# --- publishing -----------------------------------------------------------

PRE_REF=""
restore_ref () {
    local ref="$PRE_REF"
    [ -n "$ref" ] || return 0
    PRE_REF=""
    git checkout -q "$ref" 2>/dev/null || pr_warn "Could not return to $ref"
}
trap restore_ref EXIT

pr_meta () {
    pr_expected_assets
}

publish_version () {
    local version="$1" log="$DIST/gate-$1.log" body body_json id assets_json missing=() name
    pr_step "Publishing $version"

    git rev-parse -q --verify "refs/tags/$version" >/dev/null ||
        pr_die "Tag $version does not exist locally"
    [ -n "$(pr_remote_tag_commit "$version")" ] ||
        pr_die "Tag $version is not on origin; push it first"

    PRE_REF="${PRE_REF:-$(git symbolic-ref -q --short HEAD || git rev-parse HEAD)}"
    git checkout -q "$version" || pr_die "Cannot check out $version"

    grep -qE "^## ${version//./\\.}( |\$)" CHANGELOG.md ||
        pr_die "CHANGELOG.md has no '## $version' section"

    mkdir -p "$DIST"
    pr_say "Gate: make build on $version ..."
    if ! make build >"$log" 2>&1; then
        tail -25 "$log" >&2
        pr_die "Gate failed for $version (full log: $log)"
    fi
    pr_say "Gate: ok"

    "$SCRIPT_DIR/build-dist.sh" "$version" "$DIST" >&2

    body="$(awk -v v="## $version" '
        index($0, v) == 1 {
            c = substr($0, length(v) + 1, 1)
            if (c == "" || c == " ") { f = 1; print; next }
        }
        f && /^## / { exit }
        f { print }
    ' CHANGELOG.md)"
    [ -n "$body" ] || pr_die "No release body found for $version"
    body_json="$(printf '%s' "$body" | python3 -c '
import json, sys
print(json.dumps({"tag_name": sys.argv[1], "name": sys.argv[1],
                  "body": sys.stdin.read(), "draft": False}))' "$version")"

    id="$(pr_release_id "$version")"
    if [ -z "$id" ]; then
        pr_say "Creating the Codeberg release ..."
        local created
        created="$(curl -sS --max-time 60 -w '\n%{http_code}' -X POST "$PR_API/releases" \
            -H "Authorization: token $PR_TOKEN" -H 'Content-Type: application/json' \
            -d "$body_json")" || pr_die "POST $PR_API/releases failed"
        local code="${created##*$'\n'}"
        [ "$code" = 201 ] || [ "$code" = 200 ] ||
            pr_die "Creating the release answered HTTP $code: ${created%$'\n'*}"
        id="$(printf '%s' "${created%$'\n'*}" |
            python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')"
        [ -n "$id" ] || pr_die "No release id in the create response"
    else
        pr_say "Release already exists (id $id); reconciling"
        curl -sS --max-time 60 -o /dev/null -X PATCH "$PR_API/releases/$id" \
            -H "Authorization: token $PR_TOKEN" -H 'Content-Type: application/json' \
            -d "$body_json" || pr_warn "Could not update the release notes"
    fi

    assets_json="$(pr_release_assets "$version")"
    while IFS= read -r name; do
        [ -n "$name" ] || continue
        if printf '%s\n' "$assets_json" | grep -qx "$name"; then
            pr_say "  present: $name"
            continue
        fi
        [ -f "$DIST/$name" ] || pr_die "Missing build artifact $DIST/$name"
        curl -fsSL --max-time 300 -X POST "$PR_API/releases/$id/assets?name=$name" \
            -H "Authorization: token $PR_TOKEN" -F "attachment=@$DIST/$name" >/dev/null ||
            pr_die "Upload of $name failed"
        pr_say "  uploaded: $name"
    done < <(pr_meta)

    # Converge: re-read the release and insist every asset is there.
    assets_json="$(pr_release_assets "$version")"
    while IFS= read -r name; do
        [ -n "$name" ] || continue
        printf '%s\n' "$assets_json" | grep -qx "$name" || missing+=("$name")
    done < <(pr_meta)
    [ ${#missing[@]} -eq 0 ] ||
        pr_die "Release $version is incomplete; missing: ${missing[*]}"

    mkdir -p "$MANIFEST_DIR"
    python3 - "$MANIFEST_DIR/$version.json" "$version" "$id" "$PR_OWNER/$PR_REPO" <<'PY'
import hashlib, json, subprocess, sys
from pathlib import Path
path, version, rid, repo = sys.argv[1:5]
commit = subprocess.run(["git", "rev-parse", "HEAD"],
                        capture_output=True, text=True).stdout.strip()
assets = []
for entry in Path("dist").glob("dingles-*.zip*"):
    digest = hashlib.sha256(entry.read_bytes()).hexdigest()
    assets.append({"name": entry.name, "bytes": entry.stat().st_size, "sha256": digest})
assets.sort(key=lambda a: a["name"])
json.dump({"version": version, "commit": commit, "release_id": rid,
           "repo": repo, "gate": "make build", "assets": assets},
          open(path, "w"), indent=2)
PY

    restore_ref
    pr_say "Manifest: $MANIFEST_DIR/$version.json"

    pr_say "Released $version: https://codeberg.org/$PR_OWNER/$PR_REPO/releases/tag/$version"
}

# --- actions --------------------------------------------------------------

do_check () {
    pr_forge_init
    audit_git
    audit_tags
    audit_forge
    report_audit
    if [ -n "$PENDING" ] || [ ${#DRIFT[@]} -gt 0 ] || [ ${#UNPUBLISHED[@]} -gt 0 ]; then
        [ -n "$PENDING" ] && printf 'PENDING: %s (%s commit(s))\n' "$NEXT_VERSION" \
            "$(printf '%s' "$PENDING" | grep -c . || true)"
        exit 1
    fi
    pr_say "Everything is released and in sync"
}

do_plan () {
    pr_forge_init
    audit_git
    audit_tags
    audit_forge
    report_audit
    if [ -n "$ONLY" ]; then
        pr_say "Plan: publish $ONLY only"
    elif [ -n "$PENDING" ]; then
        pr_say "Plan: cut $NEXT_VERSION, push main + tag, gate, build 6 binaries, publish 12 assets"
    fi
    if [ ${#DRIFT[@]} -gt 0 ]; then
        pr_say "Plan: --repair would fix the drift above"
    fi
    for tag in "${UNPUBLISHED[@]:-}"; do
        if [ -n "$tag" ]; then pr_say "Plan: back-fill the missing release for $tag" ; fi
    done
}

do_repair () {
    pr_forge_init
    pr_require_clean_main
    pr_sync
    audit_git
    audit_tags

    local line hash subject version tag_commit
    if [ ${#DRIFT[@]} -gt 0 ]; then
        pr_step "Repairing tags"
        while IFS= read -r line; do
            [ -n "$line" ] || continue
            hash="${line%%|*}" ; subject="${line#*|}" ; version="${subject#chore: release }"
            tag_commit="$(pr_tag_commit "$version" || true)"
            if [ -z "$tag_commit" ]; then
                pr_say "Tagging $version at $hash"
                git tag -a "$version" -m "Release $version" "$hash"
            elif [ "$tag_commit" != "$hash" ]; then
                pr_warn "$version: tag points at $tag_commit, release commit is $hash; not moving it"
                continue
            fi
            if [ -z "$(pr_remote_tag_commit "$version")" ]; then
                pr_say "Pushing tag $version"
                git push origin "refs/tags/$version"
            fi
        done < <(pr_release_commits)
        DRIFT=()
        audit_tags
    fi
    [ ${#DRIFT[@]} -eq 0 ] || { printf '  %s\n' "${DRIFT[@]}" ; pr_die "Drift remains; fix the lines above by hand" ; }

    PR_TOKEN="$(pr_token)"
    audit_forge
    [ ${#UNPUBLISHED[@]} -eq 0 ] || {
        pr_say "Back-filling releases: ${UNPUBLISHED[*]}"
        for tag in "${UNPUBLISHED[@]}"; do publish_version "$tag" ; done
    }
    pr_say "Repair complete"
}

do_publish () {
    pr_forge_init
    pr_require_clean_main
    if [ "$DO_FETCH" = 1 ]; then
        git fetch -q --prune --tags origin main || pr_die "Cannot fetch origin/main"
    fi
    pr_require_not_behind
    PR_ALLOW_AHEAD=1
    audit_git
    audit_tags
    if [ ${#DRIFT[@]} -gt 0 ]; then
        printf 'Error: the history drifts from the changelog/tags:\n' >&2
        printf '  %s\n' "${DRIFT[@]}" >&2
        pr_die "Run scripts/publish.sh --repair first"
    fi

    # Authenticate before any expensive step: a locked 1Password session is the
    # one interaction this command has, and it belongs at the top.
    pr_step "Checking the Codeberg token"
    PR_TOKEN="$(pr_token)"
    pr_say "Token: ok"

    audit_forge
    if [ -z "$PENDING" ] && [ ${#UNPUBLISHED[@]} -eq 0 ] && [ -z "$ONLY" ]; then
        pr_say "Nothing to publish: main is released and every tag has a release"
        return 0
    fi

    local version=""
    if [ -n "$ONLY" ]; then
        version="$ONLY"
        [ "$NO_PUBLISH" = 1 ] && { pr_say "Nothing to do with --only and --no-publish" ; return 0 ; }
    elif [ -n "$PENDING" ]; then
        pr_step "Cutting $NEXT_VERSION"
        version="$(pr_cut_release)"
        pr_say "Pushing main and $version"
        git push origin main "refs/tags/$version"
        [ "$NO_PUBLISH" = 1 ] && { pr_say "Cut $version and pushed; not publishing (--no-publish)" ; return 0 ; }
    fi

    local -a todo=()
    # Back-fill anything that never got a release, oldest first, then the new one.
    for v in "${UNPUBLISHED[@]:-}"; do
        [ -n "$v" ] || continue
        [ "$v" = "$version" ] && continue
        todo+=("$v")
    done
    [ -n "$version" ] && todo+=("$version")
    [ ${#todo[@]} -gt 0 ] || { pr_say "Nothing left to publish" ; return 0 ; }

    for v in "${todo[@]}"; do publish_version "$v" ; done
    restore_ref
    pr_step "Done"
    printf ' %s\n' "${todo[@]}"
}

case "$ACTION" in
    check)  do_check ;;
    plan)   do_plan ;;
    repair) do_repair ;;
    publish) do_publish ;;
esac