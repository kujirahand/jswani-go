package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/kujirahand/jswani-go/jswani"
)

func formatConsoleArgs(args []jswani.Value) string {
	parts := make([]string, len(args))
	for i, arg := range args {
		if arg.IsZero() {
			parts[i] = "undefined"
		} else {
			parts[i] = arg.String()
		}
	}
	return strings.Join(parts, " ")
}

func newRuntime(stdout, stderr io.Writer) (*jswani.Runtime, error) {
	vm := jswani.New()

	writeLine := func(w io.Writer) func(jswani.FunctionCall) jswani.Value {
		return func(call jswani.FunctionCall) jswani.Value {
			fmt.Fprintln(w, formatConsoleArgs(call.Arguments))
			return jswani.Undefined()
		}
	}

	consoleObj := vm.NewObject()
	for name, w := range map[string]io.Writer{
		"log":   stdout,
		"info":  stdout,
		"warn":  stderr,
		"error": stderr,
	} {
		if err := consoleObj.Set(name, writeLine(w)); err != nil {
			return nil, err
		}
	}

	if err := vm.Set("console", consoleObj); err != nil {
		return nil, err
	}

	return vm, nil
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("jswani", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var evalCode string
	fs.StringVar(&evalCode, "e", "", "evaluate JavaScript code")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: jswani [-e code] [file.js]")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	evalSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "e" {
			evalSet = true
		}
	})

	var (
		name string
		src  string
	)

	switch {
	case evalSet:
		name = "<eval>"
		src = evalCode
	case fs.NArg() > 0 && fs.Arg(0) != "-":
		name = fs.Arg(0)
		data, err := os.ReadFile(name)
		if err != nil {
			fmt.Fprintf(stderr, "jswani: %v\n", err)
			return 1
		}
		src = string(data)
	default:
		name = "<stdin>"
		data, err := io.ReadAll(stdin)
		if err != nil {
			fmt.Fprintf(stderr, "jswani: %v\n", err)
			return 1
		}
		src = string(data)
	}

	vm, err := newRuntime(stdout, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "jswani: %v\n", err)
		return 1
	}

	if _, err := vm.RunScript(name, src); err != nil {
		fmt.Fprintf(stderr, "jswani: %v\n", err)
		return 1
	}

	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
