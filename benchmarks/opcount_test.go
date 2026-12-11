//go:build jswani_opcount

package benchmarks

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestOpCounts runs each benchmark program once and reports how many times
// each instruction type was executed.
//
//	go test -tags jswani_opcount -run TestOpCounts -v ./benchmarks
//
// If JSWANI_OPCOUNT_OUT is set, a TSV (program, instruction, count) is also
// written to that file.
func TestOpCounts(t *testing.T) {
	entries, err := programs.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}

	var tsv strings.Builder
	total := map[string]uint64{}
	for _, e := range entries {
		file := e.Name()
		prg := compile(t, file)
		vm := newRuntime(t)

		jswani.ResetOpCounts()
		if _, err := vm.RunProgram(prg); err != nil {
			t.Fatalf("run %s: %v", file, err)
		}
		counts := jswani.OpCounts()

		names := make([]string, 0, len(counts))
		var sum uint64
		for n, c := range counts {
			names = append(names, n)
			sum += c
			total[n] += c
		}
		sort.Slice(names, func(i, j int) bool {
			if counts[names[i]] != counts[names[j]] {
				return counts[names[i]] > counts[names[j]]
			}
			return names[i] < names[j]
		})

		var sb strings.Builder
		fmt.Fprintf(&sb, "%s: %d instructions\n", file, sum)
		for _, n := range names {
			fmt.Fprintf(&sb, "  %-40s %14d %6.2f%%\n", n, counts[n], 100*float64(counts[n])/float64(sum))
			fmt.Fprintf(&tsv, "%s\t%s\t%d\n", file, n, counts[n])
		}
		t.Log("\n" + sb.String())
	}

	names := make([]string, 0, len(total))
	var sum uint64
	for n, c := range total {
		names = append(names, n)
		sum += c
	}
	sort.Slice(names, func(i, j int) bool {
		if total[names[i]] != total[names[j]] {
			return total[names[i]] > total[names[j]]
		}
		return names[i] < names[j]
	})
	var sb strings.Builder
	fmt.Fprintf(&sb, "TOTAL: %d instructions\n", sum)
	for _, n := range names {
		fmt.Fprintf(&sb, "  %-40s %14d %6.2f%%\n", n, total[n], 100*float64(total[n])/float64(sum))
		fmt.Fprintf(&tsv, "TOTAL\t%s\t%d\n", n, total[n])
	}
	t.Log("\n" + sb.String())

	if out := os.Getenv("JSWANI_OPCOUNT_OUT"); out != "" {
		if err := os.WriteFile(out, []byte(tsv.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
