// Package compare runs the benchmarks/ programs on both jswani and goja so
// the two engines can be compared directly. It is a separate Go module so
// that the main module does not depend on goja. Run with:
//
//	cd benchmarks/compare && go test -bench . -benchmem -run '^$' .
package compare

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dop251/goja"
	"github.com/kujirahand/jswani-go/jswani"
)

var programFiles = []string{
	"binary-trees.js",
	"fannkuch-redux.js",
	"mandelbrot.js",
	"n-body.js",
	"nsieve.js",
	"partial-sums.js",
	"recursive.js",
	"spectral-norm.js",
	"string-concat.js",
	"string-ops.js",
	"string-regexp.js",
	"object-access.js",
	"sorting.js",
	"array-ops.js",
	"string-large.js",
	"json.js",
}

func readSource(tb testing.TB, file string) string {
	tb.Helper()

	src, err := os.ReadFile(filepath.Join("..", file))
	if err != nil {
		tb.Fatal(err)
	}
	return string(src)
}

// newJswani creates a jswani runtime with a silent console.log.
func newJswani(tb testing.TB) *jswani.Runtime {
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

// newGoja creates a goja runtime with a silent console.log.
func newGoja(tb testing.TB) *goja.Runtime {
	tb.Helper()

	vm := goja.New()
	console := map[string]interface{}{
		"log": func(call goja.FunctionCall) goja.Value {
			return goja.Undefined()
		},
	}
	if err := vm.Set("console", console); err != nil {
		tb.Fatal(err)
	}
	return vm
}

func compileJswani(tb testing.TB, file string) *jswani.Program {
	tb.Helper()

	prg, err := jswani.Compile(file, readSource(tb, file), false)
	if err != nil {
		tb.Fatalf("jswani compile %s: %v", file, err)
	}
	return prg
}

func compileGoja(tb testing.TB, file string) *goja.Program {
	tb.Helper()

	prg, err := goja.Compile(file, readSource(tb, file), false)
	if err != nil {
		tb.Fatalf("goja compile %s: %v", file, err)
	}
	return prg
}

func benchProgram(b *testing.B, file string) {
	b.Run("jswani", func(b *testing.B) {
		prg := compileJswani(b, file)
		vm := newJswani(b)

		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := vm.RunProgram(prg); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("goja", func(b *testing.B) {
		prg := compileGoja(b, file)
		vm := newGoja(b)

		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := vm.RunProgram(prg); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkBinaryTrees(b *testing.B) {
	benchProgram(b, "binary-trees.js")
}

func BenchmarkFannkuchRedux(b *testing.B) {
	benchProgram(b, "fannkuch-redux.js")
}

func BenchmarkMandelbrot(b *testing.B) {
	benchProgram(b, "mandelbrot.js")
}

func BenchmarkNBody(b *testing.B) {
	benchProgram(b, "n-body.js")
}

func BenchmarkNSieve(b *testing.B) {
	benchProgram(b, "nsieve.js")
}

func BenchmarkPartialSums(b *testing.B) {
	benchProgram(b, "partial-sums.js")
}

func BenchmarkRecursive(b *testing.B) {
	benchProgram(b, "recursive.js")
}

func BenchmarkSpectralNorm(b *testing.B) {
	benchProgram(b, "spectral-norm.js")
}

func BenchmarkStringConcat(b *testing.B) {
	benchProgram(b, "string-concat.js")
}

func BenchmarkStringOps(b *testing.B) {
	benchProgram(b, "string-ops.js")
}

func BenchmarkStringRegexp(b *testing.B) {
	benchProgram(b, "string-regexp.js")
}

func BenchmarkObjectAccess(b *testing.B) {
	benchProgram(b, "object-access.js")
}

func BenchmarkSorting(b *testing.B) {
	benchProgram(b, "sorting.js")
}

func BenchmarkArrayOps(b *testing.B) {
	benchProgram(b, "array-ops.js")
}

func BenchmarkStringLarge(b *testing.B) {
	benchProgram(b, "string-large.js")
}

func BenchmarkJSON(b *testing.B) {
	benchProgram(b, "json.js")
}

// TestCompareProgramsRun is a smoke test: every program must run once
// without error on both engines.
func TestCompareProgramsRun(t *testing.T) {
	for _, file := range programFiles {
		t.Run(file, func(t *testing.T) {
			if _, err := newJswani(t).RunProgram(compileJswani(t, file)); err != nil {
				t.Fatalf("jswani run %s: %v", file, err)
			}
			if _, err := newGoja(t).RunProgram(compileGoja(t, file)); err != nil {
				t.Fatalf("goja run %s: %v", file, err)
			}
		})
	}
}
