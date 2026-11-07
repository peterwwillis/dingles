#!/usr/bin/env bash
# Publish an already-pushed version: test, build, create the Codeberg
# release. The tag must already be on origin; this script never pushes.
# The changelog section is created by bump.sh.
# Each zip contains the binary and its sha256; the zip's own sha256 is uploaded next to it.
# Usage: scripts/release.sh vX.Y.Z      (CODEBERG_TOKEN_OP_ITEM must be set)

[ "${DEBUG:-0}" = "1" ] && set -x
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
set -a ; . ./.env ; set +a
VERSION="$1"

_die () { printf "Error: %s\n" "$*" 1>&2 ; exit 1 ; }

[ -z "$(git status --porcelain --untracked-files=no)" ] || _die "Working tree must be clean"
[ "$(git rev-parse --abbrev-ref HEAD)" = main ]     || _die "Must be on main branch"
git fetch --tags origin main                               || _die "Cannot fetch origin/main"
[ "$(git rev-list --count HEAD..origin/main)" = 0 ] || _die "Local branch not in sync with remote"

CODEBERG_TOKEN="${CODEBERG_TOKEN:-$(op item get "$CODEBERG_TOKEN_OP_ITEM" --fields label=credential --reveal)}"

grep -qE "^## ${VERSION//./\.}( |\$)" CHANGELOG.md || _die "CHANGELOG.md has no '## $VERSION' section"
git ls-remote --exit-code origin "refs/tags/$VERSION" >/dev/null || _die "Tag $VERSION is not on origin; push it first"

# Do the release on the tagged commit; return to the original checkout when done.
PRE_REF="$(git symbolic-ref -q --short HEAD || git rev-parse HEAD)"
trap 'git checkout -q "$PRE_REF"' EXIT
git checkout -q "$VERSION" || _die "Cannot check out $VERSION"

make build
rm -rf dist

export CGO_ENABLED=0

for GOOS in linux darwin windows ; do
    for GOARCH in amd64 arm64 ; do
        export GOOS GOARCH
        binary="dist/dingles-${GOOS}-${GOARCH}-${VERSION}"
        [ "$GOOS" = "windows" ] && binary="$binary.exe"
        echo "Building $binary ..."
        go build -trimpath -ldflags "-X main.version=$VERSION -s -w" -o "$binary" ./cmd/dingles
        zipfile="dist/dingles-${GOOS}-${GOARCH}.zip"
        bname="${binary#dist/}"
        zname="${zipfile#dist/}"

        # sha256 of the binary ships inside the zip.
        ( cd dist && sha256sum "$bname" > "$bname.sha256" )

        rm -f "$zipfile"
        zip -qj "$zipfile" "$binary" "dist/$bname.sha256"

        # sha256 of the zip itself is uploaded alongside the zip.
        ( cd dist && sha256sum "$zname" > "$zname.sha256" )
    done
done

# The release note is the '## $VERSION' section of CHANGELOG.md itself.
BODY="$(awk -v v="## $VERSION" '
    index($0, v) == 1 {
        # Exact section heading: "## vX.Y.Z" alone or followed by a space.
        c = substr($0, length(v) + 1, 1)
        if (c == "" || c == " ") { f = 1; print; next }
    }
    f && /^## / { exit }
    f { print }
' CHANGELOG.md)"
[ -n "$BODY" ] || _die "No release body found"
BODY_JSON="$(printf '%s' "$BODY" \
    | python3 -c 'import json,sys; print(json.dumps({"tag_name": sys.argv[1], "name": sys.argv[1], "body": sys.stdin.read(), "draft": False}))' "$VERSION"
)"
[ -n "$BODY_JSON" ] || _die "No release body text found"

URL="$(git remote get-url origin)"
URL="${URL%.git}"
# Works for SSH and HTTPS remotes, and for repo names containing dots.
OWNER="${URL%/*}" ; OWNER="${OWNER##*[/:]}"
REPO="${URL##*[/:]}"
API="https://codeberg.org/api/v1/repos/$OWNER/$REPO"

echo "Creating release on $API ..."
RELEASE="$(curl -sf \
      -X POST \
      "$API/releases" \
      -H "Authorization: token $CODEBERG_TOKEN" \
      -H "Content-Type: application/json" \
      -d "$BODY_JSON"
)"
[ -n "$RELEASE" ] || _die "Error: No remote release data found"

RELEASE_ID="$(printf "%s" "$RELEASE" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')"
[ -n "$RELEASE_ID" ] || _die "Error: No release ID found in '$RELEASE'"


for GOOS in linux darwin windows ; do
    for GOARCH in amd64 arm64 ; do
        for asset in "dingles-${GOOS}-${GOARCH}.zip" "dingles-${GOOS}-${GOARCH}.zip.sha256" ; do
            UPLOAD_URL="$API/releases/$RELEASE_ID/assets?name=$asset"
            echo "Uploading to $UPLOAD_URL ..."
            curl -fsSL \
                -X POST \
                "$UPLOAD_URL" \
                -H "Authorization: token $CODEBERG_TOKEN" \
                -F "attachment=@dist/$asset"
        done
    done
done

echo "Released $VERSION: https://codeberg.org/$OWNER/$REPO/releases/tag/$VERSION"
