package main

import (
	"bytes"
	"strings"
	"testing"
)

const sample = `goos: linux
goarch: amd64
pkg: github.com/kujirahand/jswani-go/benchmarks
cpu: AMD EPYC 9D25 126-Core Processor
BenchmarkMandelbrot-4            5   264964104 ns/op   45673852 B/op   5708880 allocs/op
BenchmarkNBody-4                 5   100 ns/op   200 B/op   3 allocs/op
PASS
ok  	github.com/kujirahand/jswani-go/benchmarks	1.234s
`

const sampleCompare = `BenchmarkMandelbrot/jswani-4     5   300 ns/op   100 B/op   10 allocs/op
BenchmarkMandelbrot/goja-4       5   400 ns/op   110 B/op   11 allocs/op
BenchmarkMandelbrot/quickjs-4    5   50 ns/op   20 B/op   1 allocs/op
BenchmarkMandelbrot/quickjs-jit-4  5   30 ns/op   20 B/op   1 allocs/op
BenchmarkJSON/jswani-4           5   500 ns/op   300 B/op   30 allocs/op
`

func TestParseTopLevel(t *testing.T) {
	recs, err := parseBenchmarkOutput(strings.NewReader(sample), "jswani", "2026-12-11T00:00:00+09:00", "abc123")
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("got %d records, want 2: %+v", len(recs), recs)
	}
	r := recs[0]
	if r.Benchmark != "Mandelbrot" || r.Engine != "jswani" || r.NsPerOp != 264964104 || r.BPerOp != 45673852 || r.AllocsPerOp != 5708880 || r.Iterations != 5 {
		t.Fatalf("bad record: %+v", r)
	}
	if r.MeasuredAt == "" || r.GitRevision != "abc123" {
		t.Fatalf("metadata missing: %+v", r)
	}
}

func TestParseCompareSubBenchmarks(t *testing.T) {
	recs, err := parseBenchmarkOutput(strings.NewReader(sampleCompare), "jswani", "t", "r")
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 5 {
		t.Fatalf("got %d, want 5", len(recs))
	}
	wantEngines := []string{"jswani", "goja", "quickjs", "quickjs-jit", "jswani"}
	for i, w := range wantEngines {
		if recs[i].Engine != w {
			t.Errorf("rec %d engine=%q want %q", i, recs[i].Engine, w)
		}
	}
	if recs[4].Benchmark != "JSON" {
		t.Errorf("benchmark=%q want JSON", recs[4].Benchmark)
	}
}

func TestParseIgnoresNonBenchmarkLines(t *testing.T) {
	if _, ok := parseBenchmarkLine("PASS", "jswani"); ok {
		t.Fatal("PASS line should be ignored")
	}
	if _, ok := parseBenchmarkLine("BenchmarkBroken-4 notanumber", "jswani"); ok {
		t.Fatal("broken line should be ignored")
	}
}

func TestWriteAndReadCSVRoundTrip(t *testing.T) {
	recs, _ := parseBenchmarkOutput(strings.NewReader(sampleCompare), "jswani", "2026-12-11T00:00:00+09:00", "deadbeef")
	var buf bytes.Buffer
	if err := writeCSV(&buf, recs); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(buf.String(), "benchmark,engine,iterations,ns_per_op,b_per_op,allocs_per_op,measured_at,git_revision\n") {
		t.Fatalf("bad header: %q", buf.String())
	}
	back, err := readCSV(strings.NewReader(buf.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(back) != len(recs) {
		t.Fatalf("round trip len %d want %d", len(back), len(recs))
	}
	for i := range recs {
		if back[i].Benchmark != recs[i].Benchmark || back[i].Engine != recs[i].Engine || back[i].AllocsPerOp != recs[i].AllocsPerOp || back[i].NsPerOp != recs[i].NsPerOp {
			t.Errorf("mismatch %d: %+v vs %+v", i, back[i], recs[i])
		}
	}
}

func TestDiffRecordsRegression(t *testing.T) {
	base := []record{{Benchmark: "Mandelbrot", Engine: "jswani", NsPerOp: 100, AllocsPerOp: 1000}, {Benchmark: "NBody", Engine: "jswani", NsPerOp: 100, AllocsPerOp: 500}}
	cur := []record{{Benchmark: "Mandelbrot", Engine: "jswani", NsPerOp: 110, AllocsPerOp: 1200}, {Benchmark: "NBody", Engine: "jswani", NsPerOp: 90, AllocsPerOp: 490}, {Benchmark: "JSON", Engine: "jswani", NsPerOp: 10, AllocsPerOp: 10}}
	rows := diffRecords(base, cur, 5)
	// Sorted by benchmark: JSON, Mandelbrot, NBody
	if len(rows) != 3 {
		t.Fatalf("rows=%d", len(rows))
	}
	var mandel *diffRow
	for i := range rows {
		if rows[i].Benchmark == "Mandelbrot" {
			mandel = &rows[i]
		}
	}
	if mandel == nil || !mandel.Regression || mandel.AllocsDiffPct != 20 {
		t.Fatalf("mandelbrot row: %+v", mandel)
	}
}

func TestReadCSVRejectsBadValues(t *testing.T) {
	bad := "benchmark,engine,iterations,ns_per_op,b_per_op,allocs_per_op,measured_at,git_revision\nMandelbrot,jswani,1,notanumber,100,10,t,r\n"
	if _, err := readCSV(strings.NewReader(bad)); err == nil {
		t.Fatal("expected error for non-numeric ns_per_op")
	}
	short := "benchmark,engine,iterations,ns_per_op,b_per_op,allocs_per_op,measured_at,git_revision\nMandelbrot,jswani,1\n"
	if _, err := readCSV(strings.NewReader(short)); err == nil {
		t.Fatal("expected error for short row")
	}
	empty := "benchmark,engine,iterations,ns_per_op,b_per_op,allocs_per_op,measured_at,git_revision\nMandelbrot,jswani,1,100,,10,t,r\n"
	if _, err := readCSV(strings.NewReader(empty)); err == nil {
		t.Fatal("expected error for empty b_per_op")
	}
}

func TestCheckCompleteRejectsMissingBenchmem(t *testing.T) {
	recs, _ := parseBenchmarkOutput(strings.NewReader("BenchmarkX-4  1  100 ns/op\n"), "jswani", "t", "r")
	if len(recs) != 1 {
		t.Fatalf("recs=%d", len(recs))
	}
	if err := checkComplete(recs); err == nil {
		t.Fatal("expected error when B/op and allocs/op are missing")
	}
	good, _ := parseBenchmarkOutput(strings.NewReader(sample), "jswani", "t", "r")
	if err := checkComplete(good); err != nil {
		t.Fatalf("complete records rejected: %v", err)
	}
}

func TestPctDiffZeroBase(t *testing.T) {
	if pctDiff(0, 0) != 0 || pctDiff(0, 5) != 100 {
		t.Fatal("zero base handling wrong")
	}
}
