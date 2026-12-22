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
		newMicro := jswani.NewMicroCount()
		fmt.Fprintf(&tsv, "%s\t%s\t%d\n", file, "callpath.newFast", newFast)
		fmt.Fprintf(&tsv, "%s\t%s\t%d\n", file, "callpath.ctxSlim", ctxSlim)
		fmt.Fprintf(&tsv, "%s\t%s\t%d\n", file, "callpath.callDirect", callDirect)
		fmt.Fprintf(&tsv, "%s\t%s\t%d\n", file, "callpath.newMicro", newMicro)
		switch file {
		case "binary-trees.js":
			// 135,854 `new` expressions, all on plain constructors.
			if newFast < 100000 {
				t.Errorf("%s: newFast = %d, want >= 100000", file, newFast)
			}
			// Constructions enter through pushCtxMicro (the
			// callDirect conditions hold at every `new` site here),
			// so the micro counter, not ctxSlim, tracks them.
			if newMicro < 100000 {
				t.Errorf("%s: newMicro = %d, want >= 100000", file, newMicro)
			}
			// Issue #78: bottomUpTree/itemCheck recurse 271,708 times.
			if callDirect < 270000 {
				t.Errorf("%s: callDirect = %d, want >= 270000", file, callDirect)
			}
		case "recursive.js":
			// 385,894 plain-function calls, all slot-free. They
			// enter through callDirect/pushCtxMicro, so ctxSlim no
			// longer tracks them (it reads 0); callDirect below is
			// the counter that proves the fast path is exercised.
			// Issue #78: nearly all calls take the direct-enter path
			// and the stashless enter is no longer dispatched.
			if callDirect < 385000 {
				t.Errorf("%s: callDirect = %d, want >= 385000", file, callDirect)
			}
			if got := counts["jswani.enterFuncStashless"]; got > 10 {
				t.Errorf("%s: enterFuncStashless dispatched %d times, want <= 10", file, got)
			}
		case "spectral-norm.js":
			// Issue #206: A(i, j) is a pure numeric leaf function, so
			// its 2,704,000 calls in numeric context are evaluated by
			// the leafCall inlining instead of entering the callee;
			// only the multiply* calls (62) still take callDirect.
			if got := counts["jswani.leafCall"]; got < 2700000 {
				t.Errorf("%s: leafCall = %d, want >= 2700000", file, got)
			}
			if callDirect > 1000 {
				t.Errorf("%s: callDirect = %d, want <= 1000 (A calls inlined)", file, callDirect)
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

// TestNewMicroPathSelection pins the _newCall micro-context path
// selection (Issue #166): the counter must advance exactly for
// constructions of noNumSlots constructors made with no live try
// frame of the calling activation, and must not advance when the
// caller holds a try frame or the constructor uses numeric slots.
// This detects removal of either guard condition directly. (The
// semantics tests in jswani/tests also catch both removals, through
// the corrupted caller slot state a wrong restore leaves behind;
// the counter assertion is the deterministic, direct route.)
func TestNewMicroPathSelection(t *testing.T) {
	run := func(src string) uint64 {
		t.Helper()
		jswani.ResetOpCounts()
		vm := newRuntime(t)
		if _, err := vm.RunString(src); err != nil {
			t.Fatalf("run %q: %v", src, err)
		}
		return jswani.NewMicroCount()
	}

	// Plain constructor, no try frame anywhere: every construction
	// takes the micro path.
	if got := run(`(function () {
		function C(x) { this.x = x; }
		for (var i = 0; i < 30; i++) { new C(i); }
	})()`); got != 30 {
		t.Errorf("plain constructions: newMicro = %d, want 30", got)
	}

	// Caller inside a try block: the guard must refuse the micro
	// path for every construction, throwing or not.
	if got := run(`(function () {
		function C(x) { this.x = x; if (x === 2) { throw new Error("t"); } }
		var n = 0;
		for (var i = 0; i < 5; i++) {
			try { new C(i); n++; } catch (e) { n += 10; }
		}
		return n;
	})()`); got != 0 {
		t.Errorf("constructions under a live try frame: newMicro = %d, want 0", got)
	}

	// The caller's own try frame is what the guard inspects: when
	// the construction happens in an intermediate function without
	// a try of its own, the micro path is taken even though an
	// outer activation holds a try frame (its callStackLen points
	// at the intermediate function's frame, not the new one).
	if got := run(`(function () {
		function C(x) { this.x = x; }
		function mid(x) { return new C(x); }
		function top(x) {
			try { return mid(x); } catch (e) { return null; }
		}
		top(1); top(2);
	})()`); got != 2 {
		t.Errorf("constructions via a try-free intermediary: newMicro = %d, want 2", got)
	}

	// Constructions inside a catch or finally block must not take
	// the micro path either: the block's try frame is still live.
	if got := run(`(function () {
		function C(x) { this.x = x; }
		try { throw new Error("x"); } catch (e) { new C(1); }
		try { new C(2); } finally { new C(3); }
	})()`); got != 0 {
		t.Errorf("constructions inside catch/finally: newMicro = %d, want 0", got)
	}

	// A constructor that uses numeric slots must never take the
	// micro path.
	if got := run(`(function () {
		function N(x) {
			var a = 0;
			for (var i = 0; i < x; i++) { a += i * 1.5; }
			this.a = a;
		}
		for (var i = 0; i < 10; i++) { new N(4); }
	})()`); got != 0 {
		t.Errorf("numeric-slot constructions: newMicro = %d, want 0", got)
	}
}
