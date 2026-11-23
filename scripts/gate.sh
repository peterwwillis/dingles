#!/usr/bin/env bash
# The local gate. `make build` runs this and then builds the binary, so a green
# `make build` means every required check actually ran.
#
# What it runs, all inside the pinned image (scripts/docker/test.Dockerfile):
#
#   1. gofmt — no file may need formatting
#   2. go vet — required static analysis, always run
#   3. unit tests        (internal/..., cmd/...) with -json, skip-checked
#   4. integration tests (integration/...)      with -json, skip-checked
#   5. e2e tests         (e2e/...)              with -json, skip-checked
#   6. the binary build
#
# A skipped test fails the gate unless it is in scripts/test-skip-allowlist.txt
# with a reason. The allowlist is deliberately narrow: "git is not installed" is
# not a reason here, because this image has git. A layer that produces no test
# events fails too, which is how a wrapper that silently stopped running tests
# gets caught.
#
# Missing prerequisites are hard failures with instructions. There is no fallback
# to the host Go toolchain, no "skipping" message that still exits 0, and no
# network access beyond the documented first build of the image.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

ALLOWLIST="scripts/test-skip-allowlist.txt"

die () { printf 'gate: %s\n' "$*" >&2 ; exit 1 ; }
step () { printf '\n== %s\n' "$*" >&2 ; }

[ -f scripts/docker/test.Dockerfile ] || die "scripts/docker/test.Dockerfile is missing"
command -v docker >/dev/null 2>&1 || die "docker is required for the gate; install it (or fix PATH) and rerun"
[ -x scripts/docker-run ] || die "scripts/docker-run is missing or not executable"

IMAGE="${DINGLES_TEST_IMAGE:-dingles-test:local}"

# Build (or report) the image once, then never install anything per run.
step "Toolchain"
scripts/docker-run "go version" >&2
IMAGE_ID="$(docker --context default image inspect --format '{{.Id}}' "$IMAGE" 2>/dev/null || true)"
[ -n "$IMAGE_ID" ] || die "the pinned image $IMAGE is not available"
printf 'image: %s (%s)\n' "$IMAGE" "$IMAGE_ID" >&2

step "Formatting (gofmt)"
if ! scripts/docker-run '
    bad=$(gofmt -l $(find . -name "*.go" -not -path "./.git/*"))
    if [ -n "$bad" ]; then
        printf "gofmt needed for:\n%s\n" "$bad" >&2
        exit 1
    fi
' >&2; then
    die "formatting check failed; run 'make fmt' and commit the result"
fi

step "Static analysis (go vet)"
scripts/docker-run "go vet ./..." >&2 || die "go vet reported problems"

# Each layer runs in the image and is checked there, so the checker and the tests
# use the same pinned toolchain and a layer cannot pass by producing no events.
run_layer () {
    local name="$1" packages="$2"
    step "$name"
    if ! scripts/docker-run "
        git init -q -b main >/dev/null &&
        git config user.email test@test.com &&
        git config user.name Test &&
        git commit --allow-empty -m init >/dev/null &&
        go test -json $packages | go run ./tools/testjson -layer $name -allowlist $ALLOWLIST
    " >&2; then
        die "$name failed"
    fi
}

run_layer "unit" "./internal/... ./cmd/..."
run_layer "integration" "./integration/..."
run_layer "e2e" "./e2e/..."

step "Build"
VERSION="${VERSION:-$(git describe --tags --always 2>/dev/null || echo dev)}"
OUT_DIR="$(pwd)" scripts/docker-run \
    "go build -trimpath -ldflags '-X main.version=$VERSION' -o /out/dingles ./cmd/dingles" >&2
[ -x ./dingles ] || die "the build produced no ./dingles binary"
printf 'built ./dingles (%s)\n' "$VERSION" >&2

printf '\ngate: ok\n' >&2
