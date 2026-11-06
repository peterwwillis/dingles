#!/usr/bin/env bash
# Publish an already-tagged version: test, build, push, create the Codeberg
# release. The version and its CHANGELOG.md section are created by bump.sh.
# Usage: scripts/release.sh vX.Y.Z      (CODEBERG_TOKEN_OP_ITEM must be set)

[ "${DEBUG:-0}" = "1" ] && set -x
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
VERSION="$1"

_die () { printf "Error: %s\n" "$*" 1>&2 ; exit 1 ; }

git status --porcelain --untracked-files=no         || _die "Working tree must be clean"
[ "$(git rev-parse --abbrev-ref HEAD)" = main ]     || _die "Must be on main branch"
git fetch origin main                               || _die "Cannot fetch origin/main"
[ "$(git rev-list --count HEAD..origin/main)" = 0 ] || _die "Local branch not in sync with remote"
CODEBERG_TOKEN="$(op item get "$CODEBERG_TOKEN_OP_ITEM" --fields label=credential --reveal)"
[[ "$(grep -m1 '^## ' CHANGELOG.md)" == "## $VERSION"* ]] || _die "First section of CHANGELOG.md must start with '## $VERSION'"
git rev-parse -q --verify "refs/tags/$VERSION" >/dev/null || _die "Tag $VERSION does not exist; run scripts/bump.sh first"

make build
rm -rf dist

export CGO_ENABLED=0

for GOOS in linux darwin windows ; do
    for GOARCH in amd64 arm64 ; do
        export GOOS GOARCH
        binary="dist/dingles-${GOOS}-${GOARCH}"
        [ "$GOOS" = "windows" ] && binary="dist/dingles-${GOOS}-${GOARCH}.exe"
        go build -trimpath -ldflags "-X main.version=$VERSION -s -w" -o "$binary" ./cmd/dingles
        zip -qj dist/dingles-"$GOOS"-"$GOARCH".zip "$binary"
    done
done

git push origin main "$VERSION"

# The release note is the '## $VERSION' section of CHANGELOG.md itself.
BODY="$(awk -v v="## $VERSION" 'index($0, v) == 1 { f = 1; print; next } f && /^## / { exit } f { print }' CHANGELOG.md)"

OWNER="$(git remote get-url origin | sed -E 's#.*[:/]([^/]+)/[^/]+(\.git)?$#\1#')"
REPO="$(git remote get-url origin | sed -E 's#.*[:/][^/]+/([^/.]+)(\.git)?$#\1#')"
API="https://codeberg.org/api/v1/repos/$OWNER/$REPO"
RELEASE_ID="$(curl -sf \
      -X POST \
      "$API/releases" \
      -H "Authorization: token $CODEBERG_TOKEN" \
      -H "Content-Type: application/json" \
      -d "$(printf '%s' "$BODY" | python3 -c 'import json,sys; print(json.dumps({"tag_name": sys.argv[1], "name": sys.argv[1], "body": sys.stdin.read(), "draft": False}))' "$VERSION")" \
    | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])'
)"


for GOOS in linux darwin windows ; do
    for GOARCH in amd64 arm64 ; do
        curl -sf \
            -X POST \
            -H "Authorization: token $CODEBERG_TOKEN" \
            -F "attachment=@dist/dingles-${GOOS}-${GOARCH}.zip" \
            "$API/releases/$RELEASE_ID/assets?name=dingles-${GOOS}-${GOARCH}.zip"
    done
done
echo "Released $VERSION: https://codeberg.org/$OWNER/$REPO/releases/tag/$VERSION"
