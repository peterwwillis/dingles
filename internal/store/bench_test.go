package store

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"peterw.io/dingles/internal/git"
	"peterw.io/dingles/internal/types"
)

// benchRepoWithIssues builds a branch-mode repository holding n committed
// tickets and returns the repo directory, the git client and the ticket IDs.
func benchRepoWithIssues(b *testing.B, n int) (string, *git.Git, []string) {
	b.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		b.Skip("git is not installed")
	}
	dir := b.TempDir()
	runGit := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			b.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "Test")
	runGit("commit", "--allow-empty", "-m", "init")

	gitClient, err := git.New(dir)
	if err != nil {
		b.Fatal(err)
	}
	if err := gitClient.CreateOrphanBranch("issues", "dingles: initialize issue storage"); err != nil {
		b.Fatal(err)
	}
	dinglesPath := filepath.Join(dir, ".dingles")
	if err := os.MkdirAll(filepath.Join(dinglesPath, "issues"), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dinglesPath, "config.json"),
		[]byte(`{"schema_version":2,"storage_mode":"branch","issues_branch":"issues","auto_commit":true}`), 0o644); err != nil {
		b.Fatal(err)
	}

	s, err := New(dinglesPath, types.ModeBranch, gitClient)
	if err != nil {
		b.Fatal(err)
	}
	bs := s.(*BranchStore)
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
		path := bs.issuePath(id)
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
	if err := bs.Commit("seed benchmark tickets"); err != nil {
		b.Fatal(err)
	}
	return dir, gitClient, ids
}

// BenchmarkBranchStoreCommands measures the branch-mode store operations behind
// list, ready, show and claim at 110, 1 000 and 4 000 tickets. Each iteration
// opens a fresh store, as a new command process does, and the index cache is
// warm.
func BenchmarkBranchStoreCommands(b *testing.B) {
	for _, n := range []int{110, 1000, 4000} {
		b.Run(fmt.Sprintf("tickets=%d", n), func(b *testing.B) {
			repo, g, ids := benchRepoWithIssues(b, n)
			dinglesPath := filepath.Join(repo, ".dingles")
			open := func() *BranchStore {
				s, err := New(dinglesPath, types.ModeBranch, g)
				if err != nil {
					b.Fatal(err)
				}
				return s.(*BranchStore)
			}
			// Warm the index cache for the tip.
			if _, err := open().ListIssues(); err != nil {
				b.Fatal(err)
			}

			b.Run("list", func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					if _, err := open().ListIssues(); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("ready", func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					if _, err := open().GetReadyIssues(ReadyFilter{}); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("show", func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					if _, err := open().GetIssue(ids[i%len(ids)]); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("claim", func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					if _, err := open().ClaimIssueWithComment(ids[i%len(ids)], "bench", "", "", true); err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}
