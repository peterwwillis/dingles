package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"peterw.io/dingles/internal/types"
)

// benchProjectRoot walks up from the test's working directory to the module
// root, the same way findProjectRoot does for tests.
func benchProjectRoot(b *testing.B) string {
	b.Helper()
	dir, err := os.Getwd()
	if err != nil {
		b.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			b.Fatal("go.mod not found")
		}
		dir = parent
	}
}

// benchBuildBinary builds the CLI once for the benchmark set.
func benchBuildBinary(b *testing.B) string {
	b.Helper()
	bin := filepath.Join(b.TempDir(), "dingles")
	cmd := exec.Command("go", dinglesBuildArgs(bin)...)
	cmd.Dir = benchProjectRoot(b)
	if out, err := cmd.CombinedOutput(); err != nil {
		b.Fatalf("build failed: %v\n%s", err, out)
	}
	return bin
}

// benchFixtureRepo creates a branch-mode repository with n committed tickets
// and warms the parsed index cache, so the timed commands run the warm path.
func benchFixtureRepo(b *testing.B, bin string, n int) (string, []string) {
	b.Helper()
	dir := filepath.Join(b.TempDir(), "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		b.Fatal(err)
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			b.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	runDingles := func(args ...string) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			b.Fatalf("dingles %v failed: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "Test")
	runGit("commit", "--allow-empty", "-m", "init")
	runDingles("init", "--mode", "branch")

	now := time.Now().UTC()
	ids := make([]string, 0, n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("ding-%08x", i+1)
		ids = append(ids, id)
		issue := types.Issue{
			ID:          id,
			Title:       fmt.Sprintf("Bench ticket %d", i),
			Description: "A description of the ticket, long enough to be realistic for storage parsing.",
			Type:        types.TypeTask,
			Priority:    types.Priority(i % 5),
			Status:      types.StatusOpen,
			CreatedAt:   now.Add(-time.Duration(i) * time.Second),
			UpdatedAt:   now.Add(-time.Duration(i) * time.Second),
			Version:     1,
		}
		issue.Hash = issue.CalculateHash()
		hash := id[len("ding-"):]
		mid := len(hash) / 2
		path := filepath.Join(dir, ".dingles", "issues", hash[:mid], hash[mid:], id+".json")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			b.Fatal(err)
		}
		data, err := json.MarshalIndent(&issue, "", "  ")
		if err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			b.Fatal(err)
		}
	}
	// Commit the working copy to the issues branch.
	runDingles("sync")
	// Warm the parsed index cache for the tip.
	runDingles("list")
	return dir, ids
}

// BenchmarkE2ECommands benchmarks the real CLI end to end for list, ready,
// show and claim at 110, 1 000 and 4 000 tickets. Run with:
//
//	go test ./e2e -run '^$' -bench BenchmarkE2ECommands -benchtime 3x
func BenchmarkE2ECommands(b *testing.B) {
	bin := benchBuildBinary(b)
	for _, n := range []int{110, 1000, 4000} {
		b.Run(fmt.Sprintf("tickets=%d", n), func(b *testing.B) {
			dir, ids := benchFixtureRepo(b, bin, n)
			run := func(args ...string) {
				cmd := exec.Command(bin, args...)
				cmd.Dir = dir
				cmd.Stdout = io.Discard
				cmd.Stderr = io.Discard
				if err := cmd.Run(); err != nil {
					b.Fatalf("dingles %v failed: %v", args, err)
				}
			}
			b.Run("list", func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					run("list")
				}
			})
			b.Run("ready", func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					run("ready")
				}
			})
			b.Run("show", func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					run("show", ids[i%len(ids)])
				}
			})
			b.Run("claim", func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					run("claim", "--assignee", "bench", "--force", ids[i%len(ids)])
				}
			})
		})
	}
}
