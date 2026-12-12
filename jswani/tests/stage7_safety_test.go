package tests

// Issue #37 stage 7: safety-net test added after mutation testing found
// that the float fast path of _mulToTmp (the fused (a*b)+/-X form used
// when numeric expression mode does not take over, e.g. when the tree
// contains a string literal) was not detected by the existing suite: a
// mutant turning the float product af*bf into af-bf survived everything
// in the short suite. These cases pin the product through the string
// shapes that force the generic fused path, with operands that take
// _mulToTmp's float branch (not both int, not both non-numeric).

import "testing"

func TestStage7MulToTmpFloatProduct(t *testing.T) {
	runValueSemantics(t, []valueSemanticsCase{
		{"mulAddString", `String(1.5 * 2.5 + 'x')`, "3.75x"},
		{"mulSubNumericString", `String(1.5 * 2.5 - '1')`, "2.75"},
		{"mulAddStringMixedIntFloat", `String(2 * 2.5 + 'x')`, "5x"},
		{"mulAddStringNested", `var a = 1.5, b = 2.5, c = 1; String(a * b + (c + 'x'))`, "3.751x"},
	})
}
