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
		t.Logf("result %s %q", file, vm.Get("__result").String())

		// Issue #35 call-path counters: prove the fast construct path
		// and the slim context switch are actually exercised by the
		// call-heavy programs (the Issue #34 lesson).
		newFast, ctxSlim := jswani.CallPathCounts()
		callDirect := jswani.CallDirectCount()
		fmt.Fprintf(&tsv, "%s\t%s\t%d\n", file, "callpath.newFast", newFast)
		fmt.Fprintf(&tsv, "%s\t%s\t%d\n", file, "callpath.ctxSlim", ctxSlim)
		fmt.Fprintf(&tsv, "%s\t%s\t%d\n", file, "callpath.callDirect", callDirect)
		switch file {
		case "binary-trees.js":
			// 135,854 `new` expressions, all on plain constructors.
			if newFast < 100000 {
				t.Errorf("%s: newFast = %d, want >= 100000", file, newFast)
			}
			if ctxSlim < 100000 {
				t.Errorf("%s: ctxSlim = %d, want >= 100000", file, ctxSlim)
			}
			// Issue #78: bottomUpTree/itemCheck recurse 271,708 times.
			if callDirect < 270000 {
				t.Errorf("%s: callDirect = %d, want >= 270000", file, callDirect)
			}
		case "recursive.js":
			// 385,894 plain-function calls, all slot-free.
			if ctxSlim < 300000 {
				t.Errorf("%s: ctxSlim = %d, want >= 300000", file, ctxSlim)
			}
			// Issue #78: nearly all calls take the direct-enter path
			// and the stashless enter is no longer dispatched.
			if callDirect < 385000 {
				t.Errorf("%s: callDirect = %d, want >= 385000", file, callDirect)
			}
			if got := counts["jswani.enterFuncStashless"]; got > 10 {
				t.Errorf("%s: enterFuncStashless dispatched %d times, want <= 10", file, got)
			}
		case "spectral-norm.js":
			// Issue #78: A(i, j) alone is called 400,000 times.
			if callDirect < 400000 {
				t.Errorf("%s: callDirect = %d, want >= 400000", file, callDirect)
			}
		}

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
