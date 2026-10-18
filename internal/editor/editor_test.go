package editor

import (
	"os"
	"path/filepath"
	"testing"
)

// writeFakeProgram creates an executable stub with the given name so that
// exec.LookPath resolves it in tests that override PATH.
func writeFakeProgram(t *testing.T, dir, name string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestSplitSingleWord(t *testing.T) {
	program, args := Split("vi")
	if program != "vi" || args != nil {
		t.Fatalf("Split(\"vi\") = %q, %v; want \"vi\", nil", program, args)
	}
}

func TestSplitProgramWithArguments(t *testing.T) {
	fakeBinDir := t.TempDir()
	writeFakeProgram(t, fakeBinDir, "sed")
	t.Setenv("PATH", fakeBinDir)
	program, args := Split("sed -i 's/^priority: 1$/priority: 3/'")
	if program != "sed" {
		t.Fatalf("program = %q, want %q", program, "sed")
	}
	want := []string{"-i", "s/^priority: 1$/priority: 3/"}
	if len(args) != len(want) {
		t.Fatalf("args = %v, want %v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("args[%d] = %q, want %q", i, args[i], want[i])
		}
	}
}

func TestSplitDoubleQuotesAndBackslashes(t *testing.T) {
	fakeBinDir := t.TempDir()
	writeFakeProgram(t, fakeBinDir, "myed")
	t.Setenv("PATH", fakeBinDir)
	program, args := Split(`myed "some arg" it\'s`)
	if program != "myed" {
		t.Fatalf("program = %q, want %q", program, "myed")
	}
	want := []string{"some arg", "it's"}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("args[%d] = %q, want %q", i, args[i], want[i])
		}
	}
}

func TestSplitExtraWhitespace(t *testing.T) {
	fakeBinDir := t.TempDir()
	writeFakeProgram(t, fakeBinDir, "emacs")
	t.Setenv("PATH", fakeBinDir)
	program, args := Split("  emacs   -nw  ")
	if program != "emacs" {
		t.Fatalf("program = %q, want %q", program, "emacs")
	}
	if len(args) != 1 || args[0] != "-nw" {
		t.Fatalf("args = %v, want [-nw]", args)
	}
}

func TestSplitPathWithSpacesFallsBackToWholeString(t *testing.T) {
	dir := t.TempDir()
	whole := filepath.Join(dir, "Sublime Text")
	if err := os.WriteFile(whole, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	program, args := Split(whole)
	if program != whole {
		t.Fatalf("program = %q, want whole path %q", program, whole)
	}
	if args != nil {
		t.Fatalf("args = %v, want nil", args)
	}
}

func TestSplitUnknownFirstWordFallsBackToWholeString(t *testing.T) {
	// "definitely not a command 4f9d2" cannot resolve as a program, so the
	// whole string must be preserved as a single path.
	program, args := Split("definitely not a command 4f9d2")
	if program != "definitely not a command 4f9d2" {
		t.Fatalf("program = %q, want whole string", program)
	}
	if args != nil {
		t.Fatalf("args = %v, want nil", args)
	}
}

func TestSplitEmpty(t *testing.T) {
	program, _ := Split("")
	if program != "" {
		t.Fatalf("program = %q, want empty", program)
	}
}
