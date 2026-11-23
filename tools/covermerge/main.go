// Command covermerge merges Go coverage profiles from several test layers into
// one profile and reports what the total actually means.
//
// The three layers are measured differently and their profiles cannot simply be
// concatenated: `go test -coverprofile` writes a text profile per layer, and the
// instrumented e2e CLI writes binary counter files that `go tool covdata
// textfmt` turns into the same text format. Merging is a sum of hit counts per
// block, which is what this tool does — no external dependency, because the
// repository's toolchain has to work offline.
//
// It also exists to keep the numbers honest: it prints the total for each
// path prefix it is asked about, so TESTING.md can quote "internal/..." and
// "whole repository" separately instead of conflating them, and it can fail when
// a floor stops being met.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// block is one coverage block: a file, a line/column range and the number of
// statements it holds.
type block struct {
	file     string
	start    string
	end      string
	stmts    int
	hitCount int64
}

// profile accumulates blocks by identity so a block covered by two layers is
// one row with the sum of their hit counts.
type profile struct {
	blocks map[string]*block
	order  []string
}

func newProfile() *profile {
	return &profile{blocks: map[string]*block{}}
}

func (p *profile) add(b *block) {
	key := b.file + "|" + b.start + "|" + b.end + "|" + strconv.Itoa(b.stmts)
	if existing, ok := p.blocks[key]; ok {
		existing.hitCount += b.hitCount
		return
	}
	copied := *b
	p.blocks[key] = &copied
	p.order = append(p.order, key)
}

// readProfile parses one text profile. A "set" mode block contributes 1 when it
// was executed, so merging a set profile with a count profile still counts each
// layer at most once per block, which is what "was this code run by any layer"
// asks.
func readProfile(path string) (*profile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	p := newProfile()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	mode := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "mode: ") {
			mode = strings.TrimSpace(strings.TrimPrefix(line, "mode: "))
			continue
		}
		b, err := parseBlock(line)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if mode == "set" && b.hitCount > 0 {
			b.hitCount = 1
		}
		p.add(b)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

// parseBlock parses "<file>:<start>,<end> <stmts> <count>", where start and end
// are "line.column" pairs.
func parseBlock(line string) (*block, error) {
	colon := strings.LastIndex(line, ":")
	if colon < 0 {
		return nil, fmt.Errorf("malformed block %q", line)
	}
	file, rest := line[:colon], line[colon+1:]
	fields := strings.Fields(rest)
	if len(fields) != 3 {
		return nil, fmt.Errorf("malformed block %q", line)
	}
	start, end, ok := strings.Cut(fields[0], ",")
	if !ok {
		return nil, fmt.Errorf("malformed range %q", fields[0])
	}
	stmts, err := strconv.Atoi(fields[1])
	if err != nil {
		return nil, fmt.Errorf("malformed statement count %q: %w", fields[1], err)
	}
	count, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("malformed hit count %q: %w", fields[2], err)
	}
	return &block{file: file, start: start, end: end, stmts: stmts, hitCount: count}, nil
}

// coverage sums statements for the blocks matching prefix and returns the
// covered and total statement counts.
func (p *profile) coverage(prefix string) (covered, total int) {
	for _, key := range p.order {
		b := p.blocks[key]
		if !strings.HasPrefix(b.file, prefix) {
			continue
		}
		total += b.stmts
		if b.hitCount > 0 {
			covered += b.stmts
		}
	}
	return covered, total
}

func percent(covered, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(covered) * 100 / float64(total)
}

// write emits one merged profile in count mode, in a stable order so a rerun
// produces identical bytes.
func (p *profile) write(path string) error {
	keys := make([]string, len(p.order))
	copy(keys, p.order)
	sort.Slice(keys, func(i, j int) bool {
		a, b := p.blocks[keys[i]], p.blocks[keys[j]]
		if a.file != b.file {
			return a.file < b.file
		}
		if a.start != b.start {
			return a.start < b.start
		}
		return a.end < b.end
	})

	var out strings.Builder
	out.WriteString("mode: count\n")
	for _, key := range keys {
		b := p.blocks[key]
		fmt.Fprintf(&out, "%s:%s,%s %d %d\n", b.file, b.start, b.end, b.stmts, b.hitCount)
	}

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(out.String()); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func main() {
	out := flag.String("out", "coverage.out", "merged profile to write")
	prefix := flag.String("prefix", "", "path prefix to summarise (repeatable, comma-separated)")
	floor := flag.Float64("floor", 0, "fail when the coverage of -floor-prefix is below this percentage")
	floorPrefix := flag.String("floor-prefix", "", "path prefix the floor applies to (default: all packages)")
	flag.Parse()

	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "covermerge: at least one profile is required")
		flag.Usage()
		os.Exit(2)
	}

	merged := newProfile()
	for _, path := range flag.Args() {
		p, err := readProfile(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "covermerge: %v\n", err)
			os.Exit(2)
		}
		for _, key := range p.order {
			merged.add(p.blocks[key])
		}
	}

	if err := merged.write(*out); err != nil {
		fmt.Fprintf(os.Stderr, "covermerge: %v\n", err)
		os.Exit(2)
	}

	prefixes := []string{""}
	if strings.TrimSpace(*prefix) != "" {
		prefixes = nil
		for _, p := range strings.Split(*prefix, ",") {
			if p = strings.TrimSpace(p); p != "" {
				prefixes = append(prefixes, p)
			}
		}
	}
	for _, p := range prefixes {
		covered, total := merged.coverage(p)
		label := "all packages"
		if p != "" {
			label = p
		}
		fmt.Printf("coverage of %s: %.1f%% of %d statements\n", label, percent(covered, total), total)
	}

	if *floor > 0 {
		covered, total := merged.coverage(*floorPrefix)
		label := "all packages"
		if *floorPrefix != "" {
			label = *floorPrefix
		}
		got := percent(covered, total)
		fmt.Printf("floor: %s: %.1f%% of %d statements (floor %.1f%%)\n", label, got, total, *floor)
		if got < *floor {
			fmt.Fprintf(os.Stderr, "covermerge: %s is at %.1f%%, below the %.1f%% floor\n", label, got, *floor)
			os.Exit(1)
		}
	}
}
