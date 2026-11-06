#!/usr/bin/env bash
# One-shot release: test, changelog, build, commit, tag, push, publish.
# Usage: scripts/release.sh vX.Y.Z      (CODEBERG_TOKEN must be exported)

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


make build
rm -rf dist
./scripts/generate-changelog.sh >/dev/null

python3 - "$VERSION" <<'PY'   # fold dist/CHANGELOG.md into CHANGELOG.md, keeping Unreleased bullets as Highlights
import re, sys
version, changelog, section = sys.argv[1], open("CHANGELOG.md").read(), open("dist/CHANGELOG.md").read().strip()
m = re.search(r"^## Unreleased\n(.*?)(?=^## |\Z)", changelog, re.M | re.S)
if m and m.group(1).strip():
    section = "### Highlights (hand-kept notes)\n\n" + m.group(1).strip() + "\n\n" + section
changelog = re.sub(r"^(# Changelog\n)", r"\1\n" + section + "\n\n", changelog, count=1, flags=re.M)
changelog = re.sub(r"^## Unreleased\n.*?(?=^## |\Z)", "## Unreleased\n\n_(nothing yet)_\n\n", changelog, flags=re.M | re.S)
open("CHANGELOG.md", "w").write(changelog)
PY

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

git add CHANGELOG.md dist/CHANGELOG.md dist/VERSION
git commit -m "chore: release $VERSION"
git tag -a "$VERSION" -m "Release $VERSION"
git push origin main "$VERSION"

OWNER="$(git remote get-url origin | sed -E 's#.*[:/]([^/]+)/[^/]+(\.git)?$#\1#')"
REPO="$(git remote get-url origin | sed -E 's#.*[:/][^/]+/([^/.]+)(\.git)?$#\1#')"
API="https://codeberg.org/api/v1/repos/$OWNER/$REPO"
RELEASE_ID="$(curl -sf \
      -X POST \
      "$API/releases" \
      -H "Authorization: token $CODEBERG_TOKEN" \
      -H "Content-Type: application/json" \
      -d "$(python3 -c 'import json,sys; print(json.dumps({"tag_name": sys.argv[1], "name": sys.argv[1], "body": open("dist/CHANGELOG.md").read(), "draft": False}))' "$VERSION")" \
    | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])'
)"


for GOOS in linux darwin windows ; do
    for GOARCH in amd64 arm64 ; do
        curl -sf \
            -X POST \
            -H "Authorization: token $CODEBERG_TOKEN" \
            -F "attachment=@dist/dingles-${GOOS}-${GOARCH}.tar.gz" \
            "$API/releases/$RELEASE_ID/assets?name=dingles-${GOOS}-${GOARCH}.zip"
        echo "Released $VERSION: https://codeberg.org/$OWNER/$REPO/releases/tag/$VERSION"
    done
done
