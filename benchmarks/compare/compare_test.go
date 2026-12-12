// Package compare runs the benchmarks/ programs on jswani, goja and
// go-quickjs so the engines can be compared directly. It is a separate Go
// module so that the main module depends on neither goja nor go-quickjs.
// Run with:
//
//	cd benchmarks/compare && go test -bench . -benchmem -run '^$' .
//
// Engine selection (Issue #29): by default all engines run. Select a
// subset without a -bench regex via the environment variable
// BENCH_ENGINES or the -bench-engines flag (the flag wins):
//
//	BENCH_ENGINES=jswani,goja go test -bench . -benchmem -run '^$' .
//	go test -bench . -benchmem -run '^$' . -bench-engines=jswani
//
// Accepted names: jswani, goja, quickjs (alias: go-quickjs) and
// quickjs-jit. "quickjs" is always the interpreter with no JIT
// optimisation (quickjs.New without WithJIT), so the no-JIT state can
// always be measured and checked on its own. "quickjs-jit" is opt-in
// (not part of the default set): it uses quickjs.WithJIT and only
// actually compiles natively in builds with -tags quickjs_jit on a
// supported platform; otherwise it silently falls back to the
// interpreter, so the harness logs a warning in that case.
package compare

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dop251/goja"
	"github.com/go-quickjs/go-quickjs"
	"github.com/kujirahand/jswani-go/jswani"
)

var benchEnginesFlag = flag.String("bench-engines", "", "comma-separated engines to run: jswani,goja,quickjs,quickjs-jit (default: jswani,goja,quickjs; overrides BENCH_ENGINES)")

// allEngines is the default set. quickjs-jit is deliberately not in
// it: without the quickjs_jit build tag it would silently duplicate
// the interpreter numbers under a different name.
var allEngines = []string{"jswani", "goja", "quickjs"}

// validEngines is every name parseEngines accepts.
var validEngines = []string{"jswani", "goja", "quickjs", "quickjs-jit"}

// parseEngines parses a comma-separated engine list. An empty string
// selects all engines. Names are case-insensitive; "go-quickjs" is an
// alias for "quickjs". Duplicates are dropped, order is preserved.
func parseEngines(s string) ([]string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return append([]string(nil), allEngines...), nil
	}
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(s, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		if name == "go-quickjs" {
			name = "quickjs"
		}
		if name == "" {
			continue
		}
		valid := false
		for _, e := range validEngines {
			if e == name {
				valid = true
				break
			}
		}
		if !valid {
			return nil, fmt.Errorf("unknown engine %q (want one of: %s)", part, strings.Join(validEngines, ", "))
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return append([]string(nil), allEngines...), nil
	}
	return out, nil
}

// selectedEngines resolves the flag / BENCH_ENGINES selection.
func selectedEngines() ([]string, error) {
	if benchEnginesFlag != nil && *benchEnginesFlag != "" {
		return parseEngines(*benchEnginesFlag)
	}
	return parseEngines(os.Getenv("BENCH_ENGINES"))
}

func mustEngines(tb testing.TB) []string {
	tb.Helper()
	engines, err := selectedEngines()
	if err != nil {
		tb.Fatal(err)
	}
	return engines
}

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
	"closure.js",
	"map-set.js",
	"async-promise.js",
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

// newQuickJS creates a go-quickjs runtime with a silent console.log. The
// caller must Close it.
//
// With jit=false the runtime is created with no options at all, which
// in go-quickjs means the interpreter only: no JIT optimisation is
// ever applied, regardless of build tags. With jit=true it passes
// WithJIT (compiling on the spot, deterministically, rather than in
// the background) — which only takes effect in quickjs_jit builds.
func newQuickJS(tb testing.TB, jit bool) *quickjs.Runtime {
	tb.Helper()

	var rt *quickjs.Runtime
	if jit {
		if !quickjsJITSupported {
			tb.Logf("warning: engine quickjs-jit selected but this build has no JIT support (needs -tags quickjs_jit on linux/amd64, windows/amd64, darwin/arm64 or linux/arm64); results will be interpreter results")
		}
		rt = quickjs.New(quickjs.WithJIT(), quickjs.WithJITBackground(false))
	} else {
		rt = quickjs.New()
	}
	console := map[string]interface{}{
		"log": func(call ...interface{}) interface{} {
			return nil
		},
	}
	if err := rt.Set("console", console); err != nil {
		rt.Close()
		tb.Fatal(err)
	}
	return rt
}

func compileJswani(tb testing.TB, file string) *jswani.Program {
	tb.Helper()

	prg, err := jswani.Compile(file, readSource(tb, file), false)
	if err != nil {
		tb.Fatalf("jswani compile %s: %v", file, err)
	}
	return prg
}

func compileGoja(tb testing.TB, file string) (*goja.Program, error) {
	tb.Helper()

	return goja.Compile(file, readSource(tb, file), false)
}

func compileQuickJS(tb testing.TB, file string) *quickjs.Program {
	tb.Helper()

	prg, err := quickjs.Compile(file, readSource(tb, file))
	if err != nil {
		tb.Fatalf("quickjs compile %s: %v", file, err)
	}
	return prg
}

func benchProgram(b *testing.B, file string) {
	for _, engine := range mustEngines(b) {
		switch engine {
		case "jswani":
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
		case "goja":
			b.Run("goja", func(b *testing.B) {
				prg, err := compileGoja(b, file)
				if err != nil {
					b.Skipf("goja unsupported (%s): %v", file, err)
				}
				vm := newGoja(b)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := vm.RunProgram(prg); err != nil {
						b.Skipf("goja runtime error (%s): %v", file, err)
					}
				}
			})
		case "quickjs", "quickjs-jit":
			engine := engine
			b.Run(engine, func(b *testing.B) {
				prg := compileQuickJS(b, file)
				rt := newQuickJS(b, engine == "quickjs-jit")
				defer rt.Close()
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := rt.RunProgram(prg); err != nil {
						b.Fatal(err)
					}
					if rt.HasPendingJobs() {
						if err := rt.RunJobs(); err != nil {
							b.Fatal(err)
						}
					}
				}
			})
		}
	}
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

func BenchmarkClosure(b *testing.B) {
	benchProgram(b, "closure.js")
}

func BenchmarkMapSet(b *testing.B) {
	benchProgram(b, "map-set.js")
}

func BenchmarkAsyncPromise(b *testing.B) {
	benchProgram(b, "async-promise.js")
}

// TestCompareProgramsRun is a smoke test: every program must run once
// without error on the selected engines (skipping engines that do not support
// the program's syntax/features, such as goja on async/await) and leave the
// same string in __result on all supported engines.
func TestCompareProgramsRun(t *testing.T) {
	engines := mustEngines(t)
	for _, file := range programFiles {
		t.Run(file, func(t *testing.T) {
			results := map[string]string{}
			var ranEngines []string
			for _, engine := range engines {
				switch engine {
				case "jswani":
					jvm := newJswani(t)
					if _, err := jvm.RunProgram(compileJswani(t, file)); err != nil {
						t.Fatalf("jswani run %s: %v", file, err)
					}
					results[engine] = jvm.Get("__result").String()
					ranEngines = append(ranEngines, engine)
				case "goja":
					prg, err := compileGoja(t, file)
					if err != nil {
						t.Logf("goja unsupported (%s): %v", file, err)
						continue
					}
					gvm := newGoja(t)
					if _, err := gvm.RunProgram(prg); err != nil {
						t.Logf("goja runtime error (%s): %v", file, err)
						continue
					}
					results[engine] = gvm.Get("__result").String()
					ranEngines = append(ranEngines, engine)
				case "quickjs", "quickjs-jit":
					rt := newQuickJS(t, engine == "quickjs-jit")
					if _, err := rt.RunProgram(compileQuickJS(t, file)); err != nil {
						rt.Close()
						t.Fatalf("quickjs run %s: %v", file, err)
					}
					if rt.HasPendingJobs() {
						if err := rt.RunJobs(); err != nil {
							rt.Close()
							t.Fatalf("quickjs RunJobs %s: %v", file, err)
						}
					}
					v, err := rt.Global().Get("__result")
					if err != nil {
						rt.Close()
						t.Fatalf("quickjs get __result %s: %v", file, err)
					}
					results[engine] = v.String()
					rt.Close()
					ranEngines = append(ranEngines, engine)
				}
			}
			var first string
			var firstEngine string
			for i, engine := range ranEngines {
				if i == 0 {
					first, firstEngine = results[engine], engine
					continue
				}
				if results[engine] != first {
					t.Fatalf("%s: __result mismatch: %s=%q %s=%q", file, firstEngine, first, engine, results[engine])
				}
			}
		})
	}
}
