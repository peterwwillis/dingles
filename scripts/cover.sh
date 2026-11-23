#!/bin/sh
# Measure coverage per test layer and as one merged total.
#
# Usage: scripts/cover.sh [all|unit|integration|e2e|check]
#
#   all          unit + integration + e2e, merged (default)
#   unit         unit tests with -coverpkg, profile only
#   integration  integration tests with -coverpkg
#   e2e          instrumented CLI, coverage from GOCOVERDIR
#   check        unit coverage of ./internal/... against COVERAGE_FLOOR
#
# Why this script exists: `make test-cover` used to run `go test
# -coverprofile=coverage.out` inside a container that deleted its own working
# directory, so the profile never reached the host and `go tool cover -html`
# always ran before the file existed. It also passed no -coverpkg, so code a
# test in another package exercised was never attributed to it.
#
# Every layer's profile is pinned to the package set it can reach. The e2e layer
# is different in kind: each test runs the CLI as a subprocess, so the binary is
# built with -cover and its counters are collected through GOCOVERDIR. A plain
# -coverprofile records only the test process and reports e2e as 0%.

set -eu

MODE=${1:-all}
COVERPKG="./internal/...,./cmd/..."

# The floor the project agrees to defend for unit coverage of internal/. It is
# deliberately below the current number: it catches a real regression without
# failing on noise.
COVERAGE_FLOOR=${COVERAGE_FLOOR:-70}

WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

unit() {
  OUT_DIR="$WORK" scripts/docker-test-git \
    "-coverpkg=$COVERPKG -coverprofile=/out/unit.cover ./internal/... ./cmd/..."
}

integration() {
  OUT_DIR="$WORK" scripts/docker-test-git \
    "-coverpkg=$COVERPKG -coverprofile=/out/integration.cover ./integration/..."
}

# e2e builds its own instrumented binary, so the coverage directory has to be
# mounted into the container and named to the subprocesses.
e2e() {
  mkdir -p "$WORK/e2e"
  OUT_DIR="$WORK/e2e" \
  CONTAINER_ENV="DINGLES_E2E_COVERAGE=1 GOCOVERDIR=/out" \
    scripts/docker-test-git ./e2e/...
  go tool covdata textfmt -i="$WORK/e2e" -o="$WORK/e2e.cover"
}

report() {
  go run ./tools/covermerge -out coverage.out \
    -prefix "peterw.io/dingles/internal/,peterw.io/dingles/cmd/,peterw.io/dingles/e2e/,peterw.io/dingles/integration/" \
    "$@"
  go tool cover -func=coverage.out | tail -1
  go tool cover -html=coverage.out -o coverage.html
  echo "wrote coverage.out and coverage.html"
}

case "$MODE" in
  unit)
    unit
    cp "$WORK/unit.cover" coverage.out
    go tool cover -func=coverage.out | tail -1
    ;;
  integration)
    integration
    cp "$WORK/integration.cover" coverage.out
    go tool cover -func=coverage.out | tail -1
    ;;
  e2e)
    e2e
    cp "$WORK/e2e.cover" coverage.out
    go tool cover -func=coverage.out | tail -1
    ;;
  check)
    unit
    go run ./tools/covermerge -out "$WORK/unit-merged.cover" \
      -floor "$COVERAGE_FLOOR" -floor-prefix "peterw.io/dingles/internal/" \
      "$WORK/unit.cover"
    ;;
  all)
    unit
    integration
    e2e
    report "$WORK/unit.cover" "$WORK/integration.cover" "$WORK/e2e.cover"
    ;;
  *)
    echo "usage: scripts/cover.sh [all|unit|integration|e2e|check]" >&2
    exit 2
    ;;
esac
