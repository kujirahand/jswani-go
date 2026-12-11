package main

import (
	"fmt"
	"io"
	"log"
	"os"

	"github.com/kujirahand/jswani-go/jswani"
)

func run(w io.Writer, n int) error {
	vm := jswani.New()

	if err := vm.Set("n", n); err != nil {
		return err
	}
	if err := vm.Set("console", map[string]any{
		"log": func(args ...any) {
			fmt.Fprintln(w, args...)
		},
	}); err != nil {
		return err
	}

	const script = `
for (let i = 1; i <= n; i++) {
	if (i % 15 === 0) {
		console.log("FizzBuzz");
	} else if (i % 3 === 0) {
		console.log("Fizz");
	} else if (i % 5 === 0) {
		console.log("Buzz");
	} else {
		console.log(i);
	}
}
`
	_, err := vm.RunString(script)
	return err
}

func main() {
	if err := run(os.Stdout, 20); err != nil {
		log.Fatal(err)
	}
}
