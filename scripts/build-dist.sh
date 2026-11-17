#!/usr/bin/env bash
# Cross-build the release binaries: six GOOS/GOARCH pairs, each zip holding the
# binary and its sha256, plus the zip's own sha256 uploaded next to it.
# Shared by release.sh and publish.sh so there is one build implementation.
# Usage: scripts/build-dist.sh <version> [outdir]
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

VERSION="${1:?usage: scripts/build-dist.sh <version> [outdir]}"
OUT="${2:-dist}"
case "$VERSION" in
    v[0-9]*.[0-9]*.[0-9]*) ;;
    *) printf 'Error: version must look like vX.Y.Z, got %s\n' "$VERSION" >&2 ; exit 1 ;;
esac

mkdir -p "$OUT"
# Only remove what this script owns: earlier builds of the same layout.
rm -f "$OUT"/dingles-*.zip "$OUT"/dingles-*.zip.sha256 "$OUT"/dingles-*-"$VERSION" "$OUT"/dingles-*-"$VERSION".exe "$OUT"/dingles-*-"$VERSION".sha256

export CGO_ENABLED=0
for goos in linux darwin windows; do
    for goarch in amd64 arm64; do
        export GOOS="$goos" GOARCH="$goarch"
        binary="$OUT/dingles-${goos}-${goarch}-${VERSION}"
        [ "$goos" = windows ] && binary="$binary.exe"
        zipfile="$OUT/dingles-${goos}-${goarch}.zip"
        printf 'Building %s ...\n' "$binary" >&2
        go build -trimpath -ldflags "-X main.version=$VERSION -s -w" -o "$binary" ./cmd/dingles

        bname="${binary#"$OUT"/}"
        zname="${zipfile#"$OUT"/}"
        ( cd "$OUT" && sha256sum "$bname" > "$bname.sha256" )

        rm -f "$zipfile"
        zip -qj "$zipfile" "$binary" "$OUT/$bname.sha256"
        ( cd "$OUT" && sha256sum "$zname" > "$zname.sha256" )
    done
done
printf 'Built 6 binaries for %s in %s\n' "$VERSION" "$OUT" >&2