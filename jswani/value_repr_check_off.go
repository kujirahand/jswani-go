//go:build !jswani_reprcheck

package jswani

// reprCheck enables kind verification in the unchecked Value accessors of
// value_repr.go. It is a constant so the checks vanish from normal builds.
const reprCheck = false

func reprCheckFail(Value, valueKind) {}
