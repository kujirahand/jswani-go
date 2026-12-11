// Command benchcsv converts `go test -bench` text output into CSV and
// compares two benchmark CSV files (Issue #29).
//
// Convert (reads stdin when no file is given):
//
//	go test -bench . -benchmem -run '^$' ./benchmarks | go run ./benchmarks/tools/benchcsv -o bench.csv
//	go run ./benchmarks/tools/benchcsv -o before.csv before.txt
//
// Compare (allocs regression report):
//
//	go run ./benchmarks/tools/benchcsv diff before.csv after.csv
//	go run ./benchmarks/tools/benchcsv diff -threshold 5 -fail-on-regression before.csv after.csv
//
// CSV columns: benchmark,engine,iterations,ns_per_op,b_per_op,allocs_per_op,measured_at,git_revision
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

type record struct {
	Benchmark   string
	Engine      string
	Iterations  int64
	NsPerOp     float64
	BPerOp      int64
	AllocsPerOp int64
	MeasuredAt  string
	GitRevision string
	HasNs       bool
	HasB        bool
	HasAllocs   bool
}

// parseBenchmarkLine parses one line of `go test -bench` output.
// It returns ok=false for non-benchmark lines (goos:, PASS, ...).
func parseBenchmarkLine(line, defaultEngine string) (record, bool) {
	fields := strings.Fields(line)
	if len(fields) < 3 || !strings.HasPrefix(fields[0], "Benchmark") {
		return record{}, false
	}
	name := strings.TrimPrefix(fields[0], "Benchmark")
	// Strip the trailing -<GOMAXPROCS> suffix from the last segment.
	if idx := strings.LastIndex(name, "-"); idx >= 0 {
		if _, err := strconv.Atoi(name[idx+1:]); err == nil {
			name = name[:idx]
		}
	}
	parts := strings.Split(name, "/")
	bench := parts[0]
	if bench == "" {
		return record{}, false
	}
	engine := defaultEngine
	if len(parts) > 1 && parts[1] != "" {
		engine = parts[1]
	}
	// Normalise the go-quickjs sub-benchmark name.
	if engine == "go-quickjs" {
		engine = "quickjs"
	}
	iter, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return record{}, false
	}
	rec := record{Benchmark: bench, Engine: engine, Iterations: iter}
	// Remaining fields are value/unit pairs.
	for i := 2; i+1 < len(fields); i += 2 {
		val, unit := fields[i], fields[i+1]
		switch unit {
		case "ns/op":
			if v, err := strconv.ParseFloat(val, 64); err == nil {
				rec.NsPerOp, rec.HasNs = v, true
			}
		case "B/op":
			if v, err := strconv.ParseInt(val, 10, 64); err == nil {
				rec.BPerOp, rec.HasB = v, true
			}
		case "allocs/op":
			if v, err := strconv.ParseInt(val, 10, 64); err == nil {
				rec.AllocsPerOp, rec.HasAllocs = v, true
			}
		default:
			// Unknown metric (e.g. MB/s): skip this pair only.
		}
	}
	if !rec.HasNs {
		return record{}, false
	}
	return rec, true
}

func parseBenchmarkOutput(r io.Reader, defaultEngine, measuredAt, rev string) ([]record, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var out []record
	for _, line := range strings.Split(string(data), "\n") {
		if rec, ok := parseBenchmarkLine(strings.TrimSpace(line), defaultEngine); ok {
			rec.MeasuredAt = measuredAt
			rec.GitRevision = rev
			out = append(out, rec)
		}
	}
	return out, nil
}

// checkComplete rejects records that lack B/op or allocs/op, which
// happens when the benchmark run did not use -benchmem. Writing 0 for
// an unmeasured metric would make diffs silently wrong.
func checkComplete(recs []record) error {
	for _, r := range recs {
		if !r.HasB || !r.HasAllocs {
			return fmt.Errorf("benchmark %s/%s lacks B/op or allocs/op: run benchmarks with -benchmem", r.Benchmark, r.Engine)
		}
	}
	return nil
}

func writeCSV(w io.Writer, recs []record) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"benchmark", "engine", "iterations", "ns_per_op", "b_per_op", "allocs_per_op", "measured_at", "git_revision"}); err != nil {
		return err
	}
	for _, r := range recs {
		row := []string{
			r.Benchmark, r.Engine, strconv.FormatInt(r.Iterations, 10),
			strconv.FormatFloat(r.NsPerOp, 'f', -1, 64),
			strconv.FormatInt(r.BPerOp, 10), strconv.FormatInt(r.AllocsPerOp, 10),
			r.MeasuredAt, r.GitRevision,
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func readCSV(r io.Reader) ([]record, error) {
	cr := csv.NewReader(r)
	rows, err := cr.ReadAll()
	if err != nil {
		return nil, err
	}
	var out []record
	for i, row := range rows {
		if i == 0 && len(row) > 0 && row[0] == "benchmark" {
			continue
		}
		if len(row) < 6 {
			return nil, fmt.Errorf("line %d: want at least 6 columns, got %d", i+1, len(row))
		}
		parseF := func(col int, name string) (float64, error) {
			v, err := strconv.ParseFloat(row[col], 64)
			if err != nil {
				return 0, fmt.Errorf("line %d: bad %s %q: %w", i+1, name, row[col], err)
			}
			return v, nil
		}
		parseI := func(col int, name string) (int64, error) {
			v, err := strconv.ParseInt(row[col], 10, 64)
			if err != nil {
				return 0, fmt.Errorf("line %d: bad %s %q: %w", i+1, name, row[col], err)
			}
			return v, nil
		}
		ns, err := parseF(3, "ns_per_op")
		if err != nil {
			return nil, err
		}
		bv, err := parseI(4, "b_per_op")
		if err != nil {
			return nil, err
		}
		av, err := parseI(5, "allocs_per_op")
		if err != nil {
			return nil, err
		}
		it, err := parseI(2, "iterations")
		if err != nil {
			return nil, err
		}
		rec := record{Benchmark: row[0], Engine: row[1], Iterations: it, NsPerOp: ns, BPerOp: bv, AllocsPerOp: av, HasNs: true, HasB: true, HasAllocs: true}
		if len(row) > 6 {
			rec.MeasuredAt = row[6]
		}
		if len(row) > 7 {
			rec.GitRevision = row[7]
		}
		out = append(out, rec)
	}
	return out, nil
}

type diffRow struct {
	Benchmark, Engine string
	Base, Cur         record
	HasBase, HasCur   bool
	AllocsDiffPct     float64
	NsDiffPct         float64
	Regression        bool
}

func pctDiff(base, cur float64) float64 {
	if base == 0 {
		if cur == 0 {
			return 0
		}
		return 100
	}
	return (cur - base) / base * 100
}

func diffRecords(base, cur []record, threshold float64) []diffRow {
	key := func(r record) string { return r.Benchmark + "\x00" + r.Engine }
	bm := map[string]record{}
	for _, r := range base {
		bm[key(r)] = r
	}
	cm := map[string]record{}
	for _, r := range cur {
		cm[key(r)] = r
	}
	seen := map[string]bool{}
	var rows []diffRow
	for _, r := range cur {
		k := key(r)
		seen[k] = true
		b, ok := bm[k]
		row := diffRow{Benchmark: r.Benchmark, Engine: r.Engine, Cur: r, HasCur: true, HasBase: ok, Base: b}
		if ok {
			row.AllocsDiffPct = pctDiff(float64(b.AllocsPerOp), float64(r.AllocsPerOp))
			row.NsDiffPct = pctDiff(b.NsPerOp, r.NsPerOp)
			row.Regression = row.AllocsDiffPct > threshold
		}
		rows = append(rows, row)
	}
	for _, r := range base {
		if !seen[key(r)] {
			rows = append(rows, diffRow{Benchmark: r.Benchmark, Engine: r.Engine, Base: r, HasBase: true})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Benchmark != rows[j].Benchmark {
			return rows[i].Benchmark < rows[j].Benchmark
		}
		return rows[i].Engine < rows[j].Engine
	})
	return rows
}

func gitRevision() string {
	out, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func runConvert(args []string) error {
	fs := flag.NewFlagSet("benchcsv", flag.ContinueOnError)
	outPath := fs.String("o", "", "output CSV file (default stdout)")
	engine := fs.String("engine", "jswani", "engine name for benchmarks without a sub-benchmark")
	rev := fs.String("rev", "", "git revision (default: git rev-parse HEAD)")
	measured := fs.String("time", "", "measured_at value in RFC3339 (default: now)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *rev == "" {
		*rev = gitRevision()
	}
	if *measured == "" {
		*measured = time.Now().Format(time.RFC3339)
	}
	var in io.Reader = os.Stdin
	if fs.NArg() > 0 {
		f, err := os.Open(fs.Arg(0))
		if err != nil {
			return err
		}
		defer f.Close()
		in = f
	}
	recs, err := parseBenchmarkOutput(in, *engine, *measured, *rev)
	if err != nil {
		return err
	}
	if len(recs) == 0 {
		return fmt.Errorf("no benchmark lines found in input")
	}
	if err := checkComplete(recs); err != nil {
		return err
	}
	var out io.Writer = os.Stdout
	if *outPath != "" {
		f, err := os.Create(*outPath)
		if err != nil {
			return err
		}
		defer f.Close()
		out = f
	}
	return writeCSV(out, recs)
}

func runDiff(args []string) error {
	fs := flag.NewFlagSet("benchcsv diff", flag.ContinueOnError)
	threshold := fs.Float64("threshold", 5, "allocs/op increase percent above which a row is flagged as a regression")
	failOn := fs.Bool("fail-on-regression", false, "exit with status 1 when any regression is found")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 2 {
		return fmt.Errorf("usage: benchcsv diff [flags] before.csv after.csv")
	}
	read := func(path string) ([]record, error) {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return readCSV(f)
	}
	base, err := read(fs.Arg(0))
	if err != nil {
		return err
	}
	cur, err := read(fs.Arg(1))
	if err != nil {
		return err
	}
	rows := diffRecords(base, cur, *threshold)
	fmt.Printf("%-20s %-8s %14s %14s %10s %10s  %s\n", "benchmark", "engine", "allocs base", "allocs cur", "allocs %", "ns %", "note")
	anyRegression := false
	for _, r := range rows {
		switch {
		case !r.HasBase:
			fmt.Printf("%-20s %-8s %14s %14d %10s %10s  %s\n", r.Benchmark, r.Engine, "-", r.Cur.AllocsPerOp, "-", "-", "new")
		case !r.HasCur:
			fmt.Printf("%-20s %-8s %14d %14s %10s %10s  %s\n", r.Benchmark, r.Engine, r.Base.AllocsPerOp, "-", "-", "-", "missing")
		default:
			note := ""
			if r.Regression {
				note = "⚠ regression"
				anyRegression = true
			}
			fmt.Printf("%-20s %-8s %14d %14d %+9.1f%% %+9.1f%%  %s\n", r.Benchmark, r.Engine, r.Base.AllocsPerOp, r.Cur.AllocsPerOp, r.AllocsDiffPct, r.NsDiffPct, note)
		}
	}
	if anyRegression && *failOn {
		return fmt.Errorf("regression above threshold %.1f%% found", *threshold)
	}
	return nil
}

func main() {
	var err error
	if len(os.Args) > 1 && os.Args[1] == "diff" {
		err = runDiff(os.Args[2:])
	} else {
		err = runConvert(os.Args[1:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "benchcsv:", err)
		os.Exit(1)
	}
}
