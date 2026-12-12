package main

import (
	"strings"
	"testing"
)

func TestRenderMarkdownWithMissingEngine(t *testing.T) {
	rows := [][]string{
		{"benchmark", "engine", "ns_per_op"},
		{"AsyncPromise", "jswani", "500000000"},
		{"AsyncPromise", "quickjs", "180000000"},
		{"Closure", "jswani", "500000000"},
		{"Closure", "goja", "550000000"},
		{"Closure", "quickjs", "200000000"},
	}
	md, err := renderMarkdown(rows)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| AsyncPromise | 500.00 | N/A | 180.00 (x0.36) |",
		"| Closure | 500.00 | 550.00 (x1.10) | 200.00 (x0.40) |",
		"| **total (common 1)** | **500.00** | **550.00 (x1.10)** | **200.00 (x0.40)** |",
		"N/A indicates the benchmark could not run on that engine",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q\n--- md ---\n%s", want, md)
		}
	}
}
