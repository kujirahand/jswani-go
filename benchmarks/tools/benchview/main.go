// Command benchview renders live progress, colorful bar charts, awards, and a
// summary for `go test -bench` output (or an existing bench.csv file).
package main

import (
	"bufio"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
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
	HasNs       bool
	HasB        bool
	HasAllocs   bool
}

type palette struct {
	enabled bool
}

func (p palette) wrap(code, s string) string {
	if !p.enabled {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (p palette) bold(s string) string      { return p.wrap("1", s) }
func (p palette) dim(s string) string       { return p.wrap("2", s) }
func (p palette) red(s string) string       { return p.wrap("31", s) }
func (p palette) green(s string) string     { return p.wrap("32", s) }
func (p palette) yellow(s string) string    { return p.wrap("33", s) }
func (p palette) cyan(s string) string      { return p.wrap("36", s) }
func (p palette) magenta(s string) string   { return p.wrap("35", s) }
func (p palette) boldGreen(s string) string { return p.wrap("1;32", s) }
func (p palette) boldCyan(s string) string  { return p.wrap("1;36", s) }
func (p palette) boldYel(s string) string   { return p.wrap("1;33", s) }
func (p palette) boldMag(s string) string   { return p.wrap("1;35", s) }
func (p palette) boldRed(s string) string   { return p.wrap("1;31", s) }

func (p palette) engineColor(engine, s string) string {
	switch engine {
	case "jswani":
		return p.boldGreen(s)
	case "goja":
		return p.yellow(s)
	case "quickjs":
		return p.cyan(s)
	case "quickjs-jit":
		return p.magenta(s)
	default:
		return s
	}
}

func engineIcon(engine string) string {
	switch engine {
	case "jswani":
		return "🐊"
	case "goja":
		return "🐢"
	case "quickjs":
		return "⚡"
	case "quickjs-jit":
		return "🚀"
	default:
		return "•"
	}
}

func parseBenchmarkLine(line, defaultEngine string) (record, bool) {
	fields := strings.Fields(line)
	if len(fields) < 3 || !strings.HasPrefix(fields[0], "Benchmark") {
		return record{}, false
	}
	name := strings.TrimPrefix(fields[0], "Benchmark")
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
	if engine == "go-quickjs" {
		engine = "quickjs"
	}
	iter, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return record{}, false
	}
	rec := record{Benchmark: bench, Engine: engine, Iterations: iter}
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
		}
	}
	if !rec.HasNs {
		return record{}, false
	}
	return rec, true
}

func readCSVFile(path string) ([]record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 {
		return nil, fmt.Errorf("CSV has no benchmark results")
	}
	cols := map[string]int{}
	for i, c := range rows[0] {
		cols[c] = i
	}
	for _, req := range []string{"benchmark", "engine", "ns_per_op"} {
		if _, ok := cols[req]; !ok {
			return nil, fmt.Errorf("missing column %s", req)
		}
	}
	var out []record
	for _, row := range rows[1:] {
		ns, err := strconv.ParseFloat(row[cols["ns_per_op"]], 64)
		if err != nil {
			return nil, err
		}
		rec := record{
			Benchmark: row[cols["benchmark"]],
			Engine:    row[cols["engine"]],
			NsPerOp:   ns,
			HasNs:     true,
		}
		if idx, ok := cols["iterations"]; ok && idx < len(row) {
			rec.Iterations, _ = strconv.ParseInt(row[idx], 10, 64)
		}
		if idx, ok := cols["b_per_op"]; ok && idx < len(row) {
			if v, err := strconv.ParseInt(row[idx], 10, 64); err == nil {
				rec.BPerOp, rec.HasB = v, true
			}
		}
		if idx, ok := cols["allocs_per_op"]; ok && idx < len(row) {
			if v, err := strconv.ParseInt(row[idx], 10, 64); err == nil {
				rec.AllocsPerOp, rec.HasAllocs = v, true
			}
		}
		out = append(out, rec)
	}
	return out, nil
}

func formatBytes(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/float64(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func formatCount(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	secs := int(d.Round(time.Second).Seconds())
	m := secs / 60
	s := secs % 60
	return fmt.Sprintf("%02d:%02d", m, s)
}

func renderBar(ratio float64, width int) string {
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	blocks := []rune{' ', '▏', '▎', '▍', '▌', '▋', '▊', '▉', '█'}
	exact := ratio * float64(width)
	full := int(math.Floor(exact))
	rem := int(math.Round((exact - float64(full)) * 8))
	if rem == 8 {
		full++
		rem = 0
	}
	if full > width {
		full = width
		rem = 0
	}
	if full == 0 && rem == 0 && ratio > 0 {
		rem = 1
	}
	var sb strings.Builder
	for i := 0; i < full; i++ {
		sb.WriteRune('█')
	}
	if full < width && rem > 0 {
		sb.WriteRune(blocks[rem])
		full++
	}
	for i := full; i < width; i++ {
		sb.WriteRune(' ')
	}
	return sb.String()
}

func engineOrder(e string) int {
	switch e {
	case "jswani":
		return 0
	case "goja":
		return 1
	case "quickjs":
		return 2
	case "quickjs-jit":
		return 3
	default:
		return 4
	}
}

func renderReport(w io.Writer, recs []record, p palette, benchtime, envInfo string, elapsed time.Duration) {
	byBench := map[string]map[string]record{}
	engineSet := map[string]bool{}
	for _, r := range recs {
		if byBench[r.Benchmark] == nil {
			byBench[r.Benchmark] = map[string]record{}
		}
		byBench[r.Benchmark][r.Engine] = r
		engineSet[r.Engine] = true
	}

	benches := make([]string, 0, len(byBench))
	for name := range byBench {
		benches = append(benches, name)
	}
	sort.Strings(benches)

	engines := make([]string, 0, len(engineSet))
	for e := range engineSet {
		engines = append(engines, e)
	}
	sort.Slice(engines, func(i, j int) bool {
		oi, oj := engineOrder(engines[i]), engineOrder(engines[j])
		if oi != oj {
			return oi < oj
		}
		return engines[i] < engines[j]
	})

	line := p.dim(strings.Repeat("━", 74))
	fmt.Fprintln(w)
	fmt.Fprintln(w, line)
	title := "📊 Benchmark Comparison (ms/op · lower is faster)"
	if benchtime != "" {
		title += fmt.Sprintf("  [benchtime=%s]", benchtime)
	}
	fmt.Fprintln(w, p.bold(title))
	if envInfo != "" {
		fmt.Fprintln(w, p.dim("   "+envInfo))
	}
	fmt.Fprintln(w, line)

	const barWidth = 30

	totals := map[string]float64{}
	engineCounts := map[string]int{}
	totalAllocs := map[string]int64{}
	hasAllocs := map[string]bool{}

	var (
		gojaWins, gojaLosses int
		logSumGoja           float64
		countGoja            int
		logSumQJS            float64
		countQJS             int

		bestVsGojaName   string
		bestVsGojaRatio  float64
		fastestName      string
		fastestNs        = math.MaxFloat64
		heaviestName     string
		heaviestNs       float64
		closestQJSName   string
		closestQJSRatio  float64
		bestAllocRedName string
		bestAllocRedPct  = -math.MaxFloat64
		cleanestName     string
		cleanestAllocs   int64 = math.MaxInt64
	)

	for _, name := range benches {
		em := byBench[name]
		maxNs := 0.0
		for _, e := range engines {
			if r, ok := em[e]; ok && r.NsPerOp > maxNs {
				maxNs = r.NsPerOp
			}
		}
		jw, hasJW := em["jswani"]
		gj, hasGJ := em["goja"]
		qj, hasQJ := em["quickjs"]

		badge := ""
		if hasJW && hasGJ {
			ratio := gj.NsPerOp / jw.NsPerOp
			logSumGoja += math.Log(ratio)
			countGoja++
			if jw.NsPerOp <= gj.NsPerOp {
				gojaWins++
				if ratio >= 2.0 {
					badge = p.boldGreen(fmt.Sprintf("🏆 %.2fx faster than goja!", ratio))
				} else {
					badge = p.green(fmt.Sprintf("🏆 %.2fx faster than goja", ratio))
				}
			} else {
				gojaLosses++
				badge = p.red(fmt.Sprintf("💦 %.2fx slower than goja", jw.NsPerOp/gj.NsPerOp))
			}
			if ratio > bestVsGojaRatio {
				bestVsGojaRatio = ratio
				bestVsGojaName = name
			}
			if jw.HasAllocs && gj.HasAllocs && gj.AllocsPerOp > 0 {
				redPct := (1.0 - float64(jw.AllocsPerOp)/float64(gj.AllocsPerOp)) * 100.0
				if redPct > bestAllocRedPct {
					bestAllocRedPct = redPct
					bestAllocRedName = name
				}
			}
		}
		if hasJW {
			if jw.NsPerOp < fastestNs {
				fastestNs = jw.NsPerOp
				fastestName = name
			}
			if jw.NsPerOp > heaviestNs {
				heaviestNs = jw.NsPerOp
				heaviestName = name
			}
			if jw.HasAllocs && jw.AllocsPerOp < cleanestAllocs {
				cleanestAllocs = jw.AllocsPerOp
				cleanestName = name
			}
		}
		if hasJW && hasQJ {
			ratio := qj.NsPerOp / jw.NsPerOp
			logSumQJS += math.Log(ratio)
			countQJS++
			if ratio > closestQJSRatio {
				closestQJSRatio = ratio
				closestQJSName = name
			}
		}

		fmt.Fprintf(w, "\n%s  %s\n", p.bold(name), badge)
		for _, e := range engines {
			r, ok := em[e]
			if !ok {
				engPad := p.engineColor(e, fmt.Sprintf("%-11s", e))
				fmt.Fprintf(w, "  %s %s %s\n", engineIcon(e), engPad, p.dim("N/A (unsupported)"))
				continue
			}
			totals[e] += r.NsPerOp
			engineCounts[e]++
			if r.HasAllocs {
				totalAllocs[e] += r.AllocsPerOp
				hasAllocs[e] = true
			}
			barRatio := 0.0
			if maxNs > 0 {
				barRatio = r.NsPerOp / maxNs
			}
			bar := p.engineColor(e, renderBar(barRatio, barWidth))
			ms := r.NsPerOp / 1e6
			relRaw := ""
			if hasJW {
				if e == "jswani" {
					relRaw = "(base)"
				} else {
					relRaw = fmt.Sprintf("(x%.2f)", r.NsPerOp/jw.NsPerOp)
				}
			}
			relPad := fmt.Sprintf("%-8s", relRaw)
			if e == "jswani" {
				relPad = p.dim(relPad)
			}
			allocInfo := ""
			if r.HasAllocs {
				allocInfo = p.dim(fmt.Sprintf(" %7s allocs", formatCount(r.AllocsPerOp)))
			}
			engPad := p.engineColor(e, fmt.Sprintf("%-11s", e))
			fmt.Fprintf(w, "  %s %s %s %7.1f ms %s%s\n",
				engineIcon(e), engPad, bar, ms, relPad, allocInfo)
		}
	}

	// Highlights & Awards
	fmt.Fprintln(w)
	fmt.Fprintln(w, line)
	fmt.Fprintln(w, p.bold("🏅 Highlights & Awards"))
	fmt.Fprintln(w, line)
	if bestVsGojaName != "" {
		fmt.Fprintf(w, "  🚀 %-26s %s  %s\n",
			"Biggest Win vs goja:",
			p.boldGreen(bestVsGojaName),
			p.green(fmt.Sprintf("(%.2fx faster!)", bestVsGojaRatio)))
	}
	if fastestName != "" {
		fmt.Fprintf(w, "  👑 %-26s %s  %s\n",
			"Fastest (jswani):",
			p.boldCyan(fastestName),
			p.dim(fmt.Sprintf("(%.1f ms/op)", fastestNs/1e6)))
	}
	if heaviestName != "" {
		fmt.Fprintf(w, "  🏋️ %-26s %s  %s\n",
			"Heaviest (jswani):",
			p.boldYel(heaviestName),
			p.dim(fmt.Sprintf("(%.1f ms/op)", heaviestNs/1e6)))
	}
	if closestQJSName != "" {
		fmt.Fprintf(w, "  ⚡ %-26s %s  %s\n",
			"Closest to quickjs:",
			p.boldMag(closestQJSName),
			p.dim(fmt.Sprintf("(quickjs x%.2f)", closestQJSRatio)))
	}
	if bestAllocRedName != "" && bestAllocRedPct > 0 {
		fmt.Fprintf(w, "  🧹 %-26s %s  %s\n",
			"Best Alloc Cut vs goja:",
			p.boldGreen(bestAllocRedName),
			p.green(fmt.Sprintf("(-%.2f%% allocs)", bestAllocRedPct)))
	}
	if cleanestName != "" {
		fmt.Fprintf(w, "  💎 %-26s %s  %s\n",
			"Cleanest Memory (jswani):",
			p.boldCyan(cleanestName),
			p.dim(fmt.Sprintf("(%s allocs/op)", formatCount(cleanestAllocs))))
	}

	// Overall Summary
	fmt.Fprintln(w)
	fmt.Fprintln(w, line)
	fmt.Fprintln(w, p.bold("🎯 Overall Summary"))
	fmt.Fprintln(w, line)
	if countGoja > 0 {
		sweep := ""
		if gojaLosses == 0 {
			sweep = "  " + p.boldGreen("🎉 PERFECT SWEEP!")
		}
		fmt.Fprintf(w, "  🐊 vs goja Score:      %s%s\n",
			p.bold(fmt.Sprintf("%d wins - %d losses", gojaWins, gojaLosses)), sweep)
		geomean := math.Exp(logSumGoja / float64(countGoja))
		if geomean >= 1.0 {
			fmt.Fprintf(w, "  📈 Geomean vs goja:    %s\n",
				p.boldGreen(fmt.Sprintf("jswani is %.2fx faster", geomean)))
		} else {
			fmt.Fprintf(w, "  📈 Geomean vs goja:    %s\n",
				p.boldRed(fmt.Sprintf("goja is %.2fx faster", 1.0/geomean)))
		}
	}
	if countQJS > 0 {
		geomean := math.Exp(logSumQJS / float64(countQJS))
		fmt.Fprintf(w, "  ⚡ Geomean vs quickjs: %s\n",
			p.cyan(fmt.Sprintf("quickjs x%.2f (%.2fx faster than jswani)", geomean, 1.0/geomean)))
	}

	// Totals per engine
	if len(engines) > 0 {
		fmt.Fprintln(w, "  ⏱️ Total Time (sum of ms/op):")
		jwTotal := totals["jswani"]
		for _, e := range engines {
			tot := totals[e]
			if tot <= 0 {
				continue
			}
			relRaw := ""
			if jwTotal > 0 {
				if e == "jswani" {
					relRaw = "(base)"
				} else if engineCounts[e] == engineCounts["jswani"] {
					relRaw = fmt.Sprintf("(x%.2f)", tot/jwTotal)
				} else {
					relRaw = fmt.Sprintf("(%d/%d)", engineCounts[e], len(benches))
				}
			}
			relPad := fmt.Sprintf("%-8s", relRaw)
			if e == "jswani" {
				relPad = p.dim(relPad)
			}
			allocStr := ""
			if hasAllocs[e] {
				allocStr = p.dim(fmt.Sprintf(" | %7s total allocs", formatCount(totalAllocs[e])))
			}
			engPad := p.engineColor(e, fmt.Sprintf("%-11s", e))
			fmt.Fprintf(w, "     %s %s %8.1f ms  %s%s\n",
				engineIcon(e), engPad, tot/1e6, relPad, allocStr)
		}
	}
	if hasAllocs["jswani"] && hasAllocs["goja"] && totalAllocs["goja"] > 0 {
		red := (1.0 - float64(totalAllocs["jswani"])/float64(totalAllocs["goja"])) * 100.0
		fmt.Fprintf(w, "  📦 Total Alloc Diff:   %s\n",
			p.green(fmt.Sprintf("jswani uses %.1f%% fewer allocs than goja (%s vs %s)",
				red, formatCount(totalAllocs["jswani"]), formatCount(totalAllocs["goja"]))))
	}
	if elapsed > 0 {
		fmt.Fprintf(w, "  ⏳ Wall-clock Time:    %s\n", p.dim(formatDuration(elapsed)))
	}
	fmt.Fprintln(w, line)
}

func run() error {
	benchtime := flag.String("benchtime", "", "benchtime label to display in header")
	totalExpected := flag.Int("total", 57, "expected number of benchmark runs for progress display")
	fromCSV := flag.String("from-csv", "", "render report from an existing CSV file instead of stdin")
	noColor := flag.Bool("no-color", false, "disable ANSI color output")
	defaultEngine := flag.String("engine", "jswani", "default engine name when sub-benchmark is absent")
	flag.Parse()

	colorEnabled := !*noColor && os.Getenv("NO_COLOR") == ""
	p := palette{enabled: colorEnabled}

	if *fromCSV != "" {
		recs, err := readCSVFile(*fromCSV)
		if err != nil {
			return err
		}
		renderReport(os.Stdout, recs, p, *benchtime, "", 0)
		return nil
	}

	start := time.Now()
	header := "🐊 jswani Benchmark Arena"
	if *benchtime != "" {
		header += fmt.Sprintf("  (benchtime=%s)", *benchtime)
	}
	fmt.Fprintln(os.Stdout, p.boldGreen(header))
	fmt.Fprintln(os.Stdout, p.dim(strings.Repeat("━", 74)))

	var (
		recs     []record
		goos     string
		goarch   string
		cpu      string
		envShown bool
		jwNs     = map[string]float64{}
	)

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(line, "goos: "):
			goos = strings.TrimPrefix(line, "goos: ")
		case strings.HasPrefix(line, "goarch: "):
			goarch = strings.TrimPrefix(line, "goarch: ")
		case strings.HasPrefix(line, "cpu: "):
			cpu = strings.TrimPrefix(line, "cpu: ")
			if !envShown {
				envShown = true
				fmt.Fprintf(os.Stdout, "💻 %s\n\n", p.dim(fmt.Sprintf("%s/%s · %s", goos, goarch, cpu)))
			}
		}

		if strings.HasPrefix(line, "--- SKIP: Benchmark") {
			fields := strings.Fields(line)
			if len(fields) >= 3 {
				sub := strings.TrimPrefix(fields[2], "Benchmark")
				parts := strings.SplitN(sub, "/", 2)
				if len(parts) == 2 {
					benchPad := p.bold(fmt.Sprintf("%-15s", parts[0]))
					engPad := p.engineColor(parts[1], fmt.Sprintf("%-8s", parts[1]))
					fmt.Fprintf(os.Stdout, "%s %s %s %s %s\n",
						p.dim("[ skip ]"),
						engineIcon(parts[1]),
						benchPad,
						engPad,
						p.dim("N/A (unsupported)"),
					)
				}
			}
			continue
		}

		rec, ok := parseBenchmarkLine(line, *defaultEngine)
		if !ok {
			continue
		}
		recs = append(recs, rec)
		if rec.Engine == "jswani" {
			jwNs[rec.Benchmark] = rec.NsPerOp
		}

		done := len(recs)
		total := *totalExpected
		if done > total {
			total = done
		}
		elapsed := time.Since(start)
		etaStr := ""
		if done < total {
			eta := time.Duration(float64(elapsed) / float64(done) * float64(total-done))
			etaStr = fmt.Sprintf(" | ETA ~%s", formatDuration(eta))
		}
		progress := p.dim(fmt.Sprintf("[%2d/%2d | %s%s]", done, total, formatDuration(elapsed), etaStr))

		comment := ""
		if rec.Engine == "goja" {
			if jn, ok := jwNs[rec.Benchmark]; ok && jn > 0 {
				ratio := rec.NsPerOp / jn
				if ratio >= 1.0 {
					comment = "  " + p.green(fmt.Sprintf("🔥 jswani %.2fx faster!", ratio))
				} else {
					comment = "  " + p.red(fmt.Sprintf("💦 goja %.2fx faster", 1.0/ratio))
				}
			}
		}

		memInfo := ""
		if rec.HasB && rec.HasAllocs {
			memInfo = p.dim(fmt.Sprintf("  %8s/op  %7s allocs", formatBytes(rec.BPerOp), formatCount(rec.AllocsPerOp)))
		}

		benchPad := p.bold(fmt.Sprintf("%-15s", rec.Benchmark))
		engPad := p.engineColor(rec.Engine, fmt.Sprintf("%-8s", rec.Engine))
		fmt.Fprintf(os.Stdout, "%s %s %s %s %7.1f ms/op%s%s\n",
			progress,
			engineIcon(rec.Engine),
			benchPad,
			engPad,
			rec.NsPerOp/1e6,
			memInfo,
			comment,
		)
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if len(recs) == 0 {
		return fmt.Errorf("no benchmark lines found in input")
	}

	envInfo := ""
	if goos != "" || cpu != "" {
		envInfo = fmt.Sprintf("%s/%s · %s", goos, goarch, cpu)
	}
	renderReport(os.Stdout, recs, p, *benchtime, envInfo, time.Since(start))
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "benchview:", err)
		os.Exit(1)
	}
}
