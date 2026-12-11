package tests

// Issue #37 stage 3: safety-net tests added after mutation testing found
// that the TypedArray exact-conversion boundary behaviour (the
// toUint8Exact / toInt8Exact / ... helpers in typedarrays.go, rewritten
// to kindOf + accessors in stage 3b) was not detected by the existing
// suite: a mutant narrowing the uint8 range from <= 255 to < 255
// survived everything, including Test262. These tests pin the range
// boundaries of the exact conversions through indexOf / includes,
// which are the JS-visible consumers of the helpers.

import "testing"

func TestStage3TypedArrayExactBoundaries(t *testing.T) {
	runValueSemantics(t, []valueSemanticsCase{
		{"uint8MaxInt", `String(new Uint8Array([255]).indexOf(255))`, "0"},
		{"uint8MaxFloat", `String(new Uint8Array([255]).indexOf(255.0))`, "0"},
		{"uint8IncludesMax", `String(new Uint8Array([255]).includes(255))`, "true"},
		{"uint8Zero", `String(new Uint8Array([0]).indexOf(0))`, "0"},
		{"int8Min", `String(new Int8Array([-128]).indexOf(-128))`, "0"},
		{"int8Max", `String(new Int8Array([127]).includes(127))`, "true"},
		{"uint16Max", `String(new Uint16Array([65535]).indexOf(65535))`, "0"},
		{"int16Min", `String(new Int16Array([-32768]).indexOf(-32768))`, "0"},
		{"int16Max", `String(new Int16Array([32767]).includes(32767))`, "true"},
		{"uint32Max", `String(new Uint32Array([4294967295]).indexOf(4294967295))`, "0"},
		{"int32Min", `String(new Int32Array([-2147483648]).indexOf(-2147483648))`, "0"},
		{"int32Max", `String(new Int32Array([2147483647]).includes(2147483647))`, "true"},
		{"uint8OutOfRange", `String(new Uint8Array([255]).indexOf(256))`, "-1"},
		{"uint8Fraction", `String(new Uint8Array([255]).indexOf(254.5))`, "-1"},
	})
}
