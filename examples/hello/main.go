package main

import (
	"fmt"
	"log"

	"github.com/kujirahand/jswani-go/jswani"
)

func run() (string, error) {
	vm := jswani.New()

	val, err := vm.RunString(`"知恵は賢い者を10人の戦士よりも強くする"`)
	if err != nil {
		return "", err
	}

	return val.String(), nil
}

func main() {
	out, err := run()
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(out)
}
