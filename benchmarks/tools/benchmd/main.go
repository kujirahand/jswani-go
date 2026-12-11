// Command benchmd renders benchmark CSV results as a comparison table.
package main

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
)

func run() error {
	if len(os.Args) != 3 {
		return fmt.Errorf("usage: benchmd input.csv output.md")
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		return err
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return err
	}
	if len(rows) < 2 {
		return fmt.Errorf("CSV has no benchmark results")
	}
	columns := map[string]int{}
	for i, name := range rows[0] {
		columns[name] = i
	}
	for _, name := range []string{"benchmark", "engine", "ns_per_op"} {
		if _, ok := columns[name]; !ok {
			return fmt.Errorf("missing column %s", name)
		}
	}
	values := map[string]map[string]float64{}
	for _, row := range rows[1:] {
		name, engine := row[columns["benchmark"]], row[columns["engine"]]
		if engine != "jswani" && engine != "goja" && engine != "quickjs" {
			continue
		}
		v, err := strconv.ParseFloat(row[columns["ns_per_op"]], 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return fmt.Errorf("invalid ns_per_op for %s/%s", name, engine)
		}
		if values[name] == nil {
			values[name] = map[string]float64{}
		}
		if _, exists := values[name][engine]; exists {
			return fmt.Errorf("duplicate result for %s/%s", name, engine)
		}
		values[name][engine] = v
	}
	if len(values) == 0 {
		return fmt.Errorf("no supported engine results")
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("# Benchmark comparison\n\nTime per operation (ms/op); ratios are relative to jswani. Lower is faster.\n\n| Benchmark | jswani | goja | quickjs |\n|---|---:|---:|---:|\n")
	totals := map[string]float64{}
	for _, name := range names {
		v := values[name]
		for _, engine := range []string{"jswani", "goja", "quickjs"} {
			if _, ok := v[engine]; !ok {
				return fmt.Errorf("missing result for %s/%s", name, engine)
			}
			totals[engine] += v[engine]
		}
		fmt.Fprintf(&b, "| %s | %.2f | %.2f (x%.2f) | %.2f (x%.2f) |\n", strings.ReplaceAll(name, "|", "\\|"), v["jswani"]/1000000, v["goja"]/1000000, v["goja"]/v["jswani"], v["quickjs"]/1000000, v["quickjs"]/v["jswani"])
	}
	fmt.Fprintf(&b, "| **total** | **%.2f** | **%.2f (x%.2f)** | **%.2f (x%.2f)** |\n", totals["jswani"]/1000000, totals["goja"]/1000000, totals["goja"]/totals["jswani"], totals["quickjs"]/1000000, totals["quickjs"]/totals["jswani"])
	b.WriteString("\nTotal is the sum of ms/op across the listed benchmarks.\n")
	return os.WriteFile(os.Args[2], []byte(b.String()), 0644)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "benchmd:", err)
		os.Exit(1)
	}
}
