package benchmarks

import (
	"embed"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

//go:embed *.js
var programs embed.FS

// newRuntime creates a runtime with a silent console.log so that the final
// print of each program is cheap.
func newRuntime(tb testing.TB) *jswani.Runtime {
	tb.Helper()

	vm := jswani.New()
	console := vm.NewObject()
	noop := func(call jswani.FunctionCall) jswani.Value {
		return jswani.Undefined()
	}
	if err := console.Set("log", noop); err != nil {
		tb.Fatal(err)
	}
	if err := vm.Set("console", console); err != nil {
		tb.Fatal(err)
	}
	return vm
}

func compile(tb testing.TB, file string) *jswani.Program {
	tb.Helper()

	src, err := programs.ReadFile(file)
	if err != nil {
		tb.Fatal(err)
	}
	prg, err := jswani.Compile(file, string(src), false)
	if err != nil {
		tb.Fatalf("compile %s: %v", file, err)
	}
	return prg
}

func runBenchmark(b *testing.B, file string) {
	prg := compile(b, file)
	vm := newRuntime(b)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := vm.RunProgram(prg); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBinaryTrees(b *testing.B) {
	runBenchmark(b, "binary-trees.js")
}

func BenchmarkFannkuchRedux(b *testing.B) {
	runBenchmark(b, "fannkuch-redux.js")
}

func BenchmarkMandelbrot(b *testing.B) {
	runBenchmark(b, "mandelbrot.js")
}

func BenchmarkNBody(b *testing.B) {
	runBenchmark(b, "n-body.js")
}

func BenchmarkNSieve(b *testing.B) {
	runBenchmark(b, "nsieve.js")
}

func BenchmarkPartialSums(b *testing.B) {
	runBenchmark(b, "partial-sums.js")
}

func BenchmarkRecursive(b *testing.B) {
	runBenchmark(b, "recursive.js")
}

func BenchmarkSpectralNorm(b *testing.B) {
	runBenchmark(b, "spectral-norm.js")
}

func BenchmarkStringConcat(b *testing.B) {
	runBenchmark(b, "string-concat.js")
}

func BenchmarkStringOps(b *testing.B) {
	runBenchmark(b, "string-ops.js")
}

func BenchmarkStringRegexp(b *testing.B) {
	runBenchmark(b, "string-regexp.js")
}

func BenchmarkObjectAccess(b *testing.B) {
	runBenchmark(b, "object-access.js")
}

func BenchmarkSorting(b *testing.B) {
	runBenchmark(b, "sorting.js")
}

func BenchmarkArrayOps(b *testing.B) {
	runBenchmark(b, "array-ops.js")
}

func BenchmarkStringLarge(b *testing.B) {
	runBenchmark(b, "string-large.js")
}

func BenchmarkJSON(b *testing.B) {
	runBenchmark(b, "json.js")
}

func BenchmarkClosure(b *testing.B) {
	runBenchmark(b, "closure.js")
}

func BenchmarkMapSet(b *testing.B) {
	runBenchmark(b, "map-set.js")
}

func BenchmarkAsyncPromise(b *testing.B) {
	runBenchmark(b, "async-promise.js")
}

// TestBenchmarkProgramsRun is a smoke test: every embedded program must run
// without error in a fresh runtime. Expected values are documented in the
// header comment of each program.
func TestBenchmarkProgramsRun(t *testing.T) {
	entries, err := programs.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no benchmark programs embedded")
	}

	for _, e := range entries {
		file := e.Name()
		t.Run(file, func(t *testing.T) {
			prg := compile(t, file)
			vm := newRuntime(t)
			if _, err := vm.RunProgram(prg); err != nil {
				t.Fatalf("run %s: %v", file, err)
			}
		})
	}
}
