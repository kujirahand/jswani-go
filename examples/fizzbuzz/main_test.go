package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	var buf bytes.Buffer
	if err := run(&buf, 20); err != nil {
		t.Fatalf("run() returned unexpected error: %v", err)
	}

	want := strings.Join([]string{
		"1",
		"2",
		"Fizz",
		"4",
		"Buzz",
		"Fizz",
		"7",
		"8",
		"Fizz",
		"Buzz",
		"11",
		"Fizz",
		"13",
		"14",
		"FizzBuzz",
		"16",
		"17",
		"Fizz",
		"19",
		"Buzz",
	}, "\n") + "\n"

	if got := buf.String(); got != want {
		t.Errorf("run(20) output mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestRunZero(t *testing.T) {
	var buf bytes.Buffer
	if err := run(&buf, 0); err != nil {
		t.Fatalf("run(0) returned unexpected error: %v", err)
	}

	if got := buf.String(); got != "" {
		t.Errorf("run(0) = %q, want empty string", got)
	}
}
