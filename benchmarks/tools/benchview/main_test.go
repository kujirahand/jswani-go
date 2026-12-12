package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestParseBenchmarkLine(t *testing.T) {
	line := "BenchmarkMandelbrot/jswani-10   20   488183292 ns/op   2888 B/op   22 allocs/op"
	rec, ok := parseBenchmarkLine(line, "jswani")
	if !ok {
		t.Fatal("expected parse ok")
	}
	if rec.Benchmark != "Mandelbrot" || rec.Engine != "jswani" || rec.Iterations != 20 || rec.NsPerOp != 488183292 || rec.BPerOp != 2888 || rec.AllocsPerOp != 22 {
		t.Fatalf("unexpected record: %+v", rec)
	}
}

func TestRenderBar(t *testing.T) {
	if got := renderBar(1.0, 10); got != strings.Repeat("█", 10) {
		t.Fatalf("full bar = %q", got)
	}
	if got := renderBar(0.0, 10); got != strings.Repeat(" ", 10) {
		t.Fatalf("empty bar = %q", got)
	}
	if got := len([]rune(renderBar(0.37, 20))); got != 20 {
		t.Fatalf("bar rune width = %d, want 20", got)
	}
}

func TestRenderReport(t *testing.T) {
	recs := []record{
		{Benchmark: "Mandelbrot", Engine: "jswani", NsPerOp: 500e6, AllocsPerOp: 22, HasNs: true, HasAllocs: true},
		{Benchmark: "Mandelbrot", Engine: "goja", NsPerOp: 1250e6, AllocsPerOp: 5000000, HasNs: true, HasAllocs: true},
		{Benchmark: "Mandelbrot", Engine: "quickjs", NsPerOp: 60e6, AllocsPerOp: 32, HasNs: true, HasAllocs: true},
		{Benchmark: "JSON", Engine: "jswani", NsPerOp: 480e6, AllocsPerOp: 4000000, HasNs: true, HasAllocs: true},
		{Benchmark: "JSON", Engine: "goja", NsPerOp: 960e6, AllocsPerOp: 20000000, HasNs: true, HasAllocs: true},
		{Benchmark: "JSON", Engine: "quickjs", NsPerOp: 160e6, AllocsPerOp: 1000000, HasNs: true, HasAllocs: true},
	}
	var buf bytes.Buffer
	renderReport(&buf, recs, palette{enabled: false}, "10s", "darwin/arm64 · Apple M4", 30*time.Second)
	out := buf.String()

	for _, want := range []string{
		"Benchmark Comparison",
		"[benchtime=10s]",
		"Mandelbrot",
		"JSON",
		"Highlights & Awards",
		"Biggest Win vs goja:",
		"Fastest (jswani):",
		"Heaviest (jswani):",
		"Closest to quickjs:",
		"Best Alloc Cut vs goja:",
		"Cleanest Memory (jswani):",
		"Overall Summary",
		"2 wins - 0 losses",
		"PERFECT SWEEP!",
		"Wall-clock Time:",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report missing %q\n--- output ---\n%s", want, out)
		}
	}
}

func TestRenderReportWithMissingEngine(t *testing.T) {
	recs := []record{
		{Benchmark: "AsyncPromise", Engine: "jswani", NsPerOp: 500e6, AllocsPerOp: 20000000, HasNs: true, HasAllocs: true},
		{Benchmark: "AsyncPromise", Engine: "quickjs", NsPerOp: 180e6, AllocsPerOp: 5000000, HasNs: true, HasAllocs: true},
		{Benchmark: "Closure", Engine: "jswani", NsPerOp: 500e6, AllocsPerOp: 9000000, HasNs: true, HasAllocs: true},
		{Benchmark: "Closure", Engine: "goja", NsPerOp: 550e6, AllocsPerOp: 21000000, HasNs: true, HasAllocs: true},
		{Benchmark: "Closure", Engine: "quickjs", NsPerOp: 200e6, AllocsPerOp: 2300000, HasNs: true, HasAllocs: true},
	}
	var buf bytes.Buffer
	renderReport(&buf, recs, palette{enabled: false}, "10s", "", 0)
	out := buf.String()
	for _, want := range []string{
		"AsyncPromise",
		"N/A (unsupported)",
		"1 wins - 0 losses",
		"(1/2)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report missing %q\n--- output ---\n%s", want, out)
		}
	}
}
