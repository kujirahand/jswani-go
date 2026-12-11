package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEvalConsoleLog(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-e", "console.log('hello')"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	if got, want := stdout.String(), "hello\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}

func TestEvalConsoleMultipleArgsAndError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	script := `console.log('a', 42, true, null, undefined); console.error('warn:', 123);`
	code := run([]string{"-e", script}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	if got, want := stdout.String(), "a 42 true null undefined\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if got, want := stderr.String(), "warn: 123\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestEvalEmptyString(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-e", ""}, strings.NewReader("console.log('should not run')"), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
}

func TestRunFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.js")
	if err := os.WriteFile(path, []byte("console.log(1 + 2 + 3)\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{path}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	if got, want := stdout.String(), "6\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestRunStdin(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(nil, strings.NewReader("console.log('from stdin')"), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	if got, want := stdout.String(), "from stdin\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestRunRuntimeError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-e", "throw new Error('boom')"}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "boom") {
		t.Errorf("stderr = %q, want it to contain %q", stderr.String(), "boom")
	}
}
