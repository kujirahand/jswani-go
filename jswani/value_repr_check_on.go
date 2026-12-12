//go:build jswani_reprcheck

package jswani

import "fmt"

// reprCheck enables kind verification in the unchecked Value accessors of
// value_repr.go (build tag jswani_reprcheck).
const reprCheck = true

func reprCheckFail(v Value, want valueKind) {
	panic(fmt.Sprintf("jswani: Value kind mismatch: have %d, want %d", v.kind(), want))
}
