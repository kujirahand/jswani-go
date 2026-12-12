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

var supportedEngines = []string{"jswani", "goja", "quickjs"}

func renderMarkdown(rows [][]string) (string, error) {
	if len(rows) < 2 {
		return "", fmt.Errorf("CSV has no benchmark results")
	}
	columns := map[string]int{}
	for i, name := range rows[0] {
		columns[name] = i
	}
	for _, name := range []string{"benchmark", "engine", "ns_per_op"} {
		if _, ok := columns[name]; !ok {
			return "", fmt.Errorf("missing column %s", name)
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
			return "", fmt.Errorf("invalid ns_per_op for %s/%s", name, engine)
		}
		if values[name] == nil {
			values[name] = map[string]float64{}
		}
		if _, exists := values[name][engine]; exists {
			return "", fmt.Errorf("duplicate result for %s/%s", name, engine)
		}
		values[name][engine] = v
	}
	if len(values) == 0 {
		return "", fmt.Errorf("no supported engine results")
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)

	var b strings.Builder
	b.WriteString("# Benchmark comparison\n\nTime per operation (ms/op); ratios are relative to jswani. Lower is faster.\n\n| Benchmark | jswani | goja | quickjs |\n|---|---:|---:|---:|\n")

	totals := map[string]float64{}
	counts := map[string]int{}
	commonTotals := map[string]float64{}
	commonCount := 0
	anyMissing := false

	formatCell := func(val float64, ok bool, base float64, hasBase bool, isBase bool) string {
		if !ok {
			return "N/A"
		}
		if isBase || !hasBase || base <= 0 {
			return fmt.Sprintf("%.2f", val/1e6)
		}
		return fmt.Sprintf("%.2f (x%.2f)", val/1e6, val/base)
	}

	for _, name := range names {
		v := values[name]
		allPresent := true
		for _, engine := range supportedEngines {
			val, ok := v[engine]
			if ok {
				totals[engine] += val
				counts[engine]++
			} else {
				allPresent = false
				anyMissing = true
			}
		}
		if allPresent {
			commonCount++
			for _, engine := range supportedEngines {
				commonTotals[engine] += v[engine]
			}
		}
		jw, hasJW := v["jswani"]
		gj, hasGJ := v["goja"]
		qj, hasQJ := v["quickjs"]
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n",
			strings.ReplaceAll(name, "|", "\\|"),
			formatCell(jw, hasJW, jw, hasJW, true),
			formatCell(gj, hasGJ, jw, hasJW, false),
			formatCell(qj, hasQJ, jw, hasJW, false),
		)
	}

	if !anyMissing {
		fmt.Fprintf(&b, "| **total** | **%.2f** | **%.2f (x%.2f)** | **%.2f (x%.2f)** |\n",
			totals["jswani"]/1e6,
			totals["goja"]/1e6, totals["goja"]/totals["jswani"],
			totals["quickjs"]/1e6, totals["quickjs"]/totals["jswani"],
		)
		b.WriteString("\nTotal is the sum of ms/op across the listed benchmarks.\n")
	} else {
		totalCell := func(engine string) string {
			c := counts[engine]
			if c == 0 {
				return "**N/A**"
			}
			if c == len(names) && engine != "jswani" && counts["jswani"] == len(names) {
				return fmt.Sprintf("**%.2f (x%.2f)**", totals[engine]/1e6, totals[engine]/totals["jswani"])
			}
			return fmt.Sprintf("**%.2f (%d/%d)**", totals[engine]/1e6, c, len(names))
		}
		fmt.Fprintf(&b, "| **total** | %s | %s | %s |\n",
			totalCell("jswani"), totalCell("goja"), totalCell("quickjs"))
		if commonCount > 0 {
			fmt.Fprintf(&b, "| **total (common %d)** | **%.2f** | **%.2f (x%.2f)** | **%.2f (x%.2f)** |\n",
				commonCount,
				commonTotals["jswani"]/1e6,
				commonTotals["goja"]/1e6, commonTotals["goja"]/commonTotals["jswani"],
				commonTotals["quickjs"]/1e6, commonTotals["quickjs"]/commonTotals["jswani"],
			)
		}
		b.WriteString("\nN/A indicates the benchmark could not run on that engine (unsupported feature or error).\n")
	}
	return b.String(), nil
}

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
	out, err := renderMarkdown(rows)
	if err != nil {
		return err
	}
	return os.WriteFile(os.Args[2], []byte(out), 0644)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "benchmd:", err)
		os.Exit(1)
	}
}
