package e2e

import (
	"os"
)

// e2eCoveragePkgs is the package set an instrumented CLI reports on. It is the
// code the subprocess can plausibly reach: the command wiring and internals.
const e2eCoveragePkgs = "./internal/...,./cmd/..."

// dinglesBuildArgs returns the `go build` arguments every e2e test uses to
// produce the CLI it exercises.
//
// A plain `go test -coverprofile` only records the test process, and every e2e
// test runs the CLI as a subprocess, so e2e coverage was structurally 0%. With
// DINGLES_E2E_COVERAGE set, the binary is built with -cover and the runtime
// writes its counters into $GOCOVERDIR (which the caller creates and reads with
// `go tool covdata`). The normal gate does not set it, so it keeps its speed.
func dinglesBuildArgs(bin string) []string {
	args := []string{"build"}
	if os.Getenv("DINGLES_E2E_COVERAGE") != "" {
		args = append(args, "-cover", "-coverpkg="+e2eCoveragePkgs)
	}
	return append(args, "-o", bin, "./cmd/dingles")
}
