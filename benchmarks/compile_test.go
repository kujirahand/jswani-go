//go:build jswani_compilebench

package benchmarks

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// BenchmarkCompileSuite compiles every embedded script once per iteration.
// Keep source loading, runtime creation and execution out of the measurement.
func BenchmarkCompileSuite(b *testing.B) {
	entries, err := programs.ReadDir(".")
	if err != nil {
		b.Fatal(err)
	}
	type source struct{ name, text string }
	sources := make([]source, 0, len(entries))
	for _, entry := range entries {
		data, err := programs.ReadFile(entry.Name())
		if err != nil {
			b.Fatal(err)
		}
		sources = append(sources, source{entry.Name(), string(data)})
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, src := range sources {
			if _, err := jswani.Compile(src.name, src.text, false); err != nil {
				b.Fatal(err)
			}
		}
	}
}
