#!/usr/bin/env bash
# Cross-build the release binaries: six GOOS/GOARCH pairs, each zip holding the
# binary and its sha256, plus the zip's own sha256 uploaded next to it.
# Shared by release.sh and publish.sh so there is one build implementation.
#
# The binaries are built inside the same pinned image the gate uses
# (scripts/docker/test.Dockerfile), so the compiler that gated the candidate is
# the compiler that produced the artifacts. Set DINGLES_BUILD_IN_DOCKER=0 to
# build with the host toolchain instead; that path exists for a machine without
# Docker and is recorded as such in the release manifest.
#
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
OUT="$(cd "$OUT" && pwd)"
# Only remove what this script owns: earlier builds of the same layout.
rm -f "$OUT"/dingles-*.zip "$OUT"/dingles-*.zip.sha256 "$OUT"/dingles-*-"$VERSION" "$OUT"/dingles-*-"$VERSION".exe "$OUT"/dingles-*-"$VERSION".sha256

BUILD_IN_DOCKER="${DINGLES_BUILD_IN_DOCKER:-1}"
if [ "$BUILD_IN_DOCKER" = 1 ] && [ ! -x scripts/docker-run ]; then
    printf 'Error: scripts/docker-run is missing; the pinned build is the default.\n' >&2
    printf 'Set DINGLES_BUILD_IN_DOCKER=0 to build with the host toolchain instead.\n' >&2
    exit 1
fi

build_one () {
    local goos="$1" goarch="$2" binary="$3" name
    name="${binary#"$OUT"/}"
    printf 'Building %s ...\n' "$name" >&2
    if [ "$BUILD_IN_DOCKER" = 1 ]; then
        OUT_DIR="$OUT" scripts/docker-run \
            "CGO_ENABLED=0 GOOS=$goos GOARCH=$goarch go build -trimpath -ldflags '-X main.version=$VERSION -s -w' -o /out/$name ./cmd/dingles" >&2
    else
        CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
            go build -trimpath -ldflags "-X main.version=$VERSION -s -w" -o "$binary" ./cmd/dingles
    fi
}

for goos in linux darwin windows; do
    for goarch in amd64 arm64; do
        binary="$OUT/dingles-${goos}-${goarch}-${VERSION}"
        [ "$goos" = windows ] && binary="$binary.exe"
        zipfile="$OUT/dingles-${goos}-${goarch}.zip"

        build_one "$goos" "$goarch" "$binary"
        [ -f "$binary" ] || { printf 'Error: %s was not produced\n' "$binary" >&2 ; exit 1 ; }

        bname="${binary#"$OUT"/}"
        zname="${zipfile#"$OUT"/}"
        ( cd "$OUT" && sha256sum "$bname" > "$bname.sha256" )

        rm -f "$zipfile"
        zip -qj "$zipfile" "$binary" "$OUT/$bname.sha256"
        ( cd "$OUT" && sha256sum "$zname" > "$zname.sha256" )
    done
done
printf 'Built 6 binaries for %s in %s\n' "$VERSION" "$OUT" >&2
