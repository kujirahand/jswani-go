package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestNumericCompoundAssign checks compound assignment (+=, -=, *=,
// /=) compiled through the numeric access points (Issue #21, PR-3).
// The target is read before the right-hand side is evaluated and
// both operands are converted by the operator, exactly as in the
// generic path.
func TestNumericCompoundAssign(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{"plus", "var a = 1.5; a += 2.25; return String(a)", "3.75"},
		{"minus", "var a = 5; a -= 1.5; return String(a)", "3.5"},
		{"mul", "var a = 1.5; a *= 4; return String(a)", "6"},
		{"div", "var a = 7; a /= 2; return String(a)", "3.5"},
		{"divZero", "var a = 1; a /= 0; return String(a)", "Infinity"},
		{"treeRHS", "var a = 1; a += 2 * 3 + 4; return String(a)", "11"},
		{"targetInRHS", "var a = 3; a *= a + 1; return String(a)", "12"},
		{"accumulator", "var s = 0; for (var i = 1; i <= 4; i++) { s += i * 0.5 } return String(s)", "5"},
		{"asValue", "var a = 1; var b = (a += 2) + 10; return String(a) + '/' + String(b)", "3/13"},
		{"stringTarget", "var s = 'a'; s += 'b'; s += 1; return s", "ab1"},
		{"stringVarRHS", "var s = 'a'; var t = 'b'; s += t; return s", "ab"},
		{"bigint", "var a = 10n; a += 5n; a *= 2n; return String(a)", "30"},
		{"bigintMixThrows", "var a = 10n; try { a += 5; return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : 'other' }", "TypeError"},
		{"nullTarget", "var a = null; a += 1; return String(a)", "1"},
		{"undefinedTarget", "var a; a += 1; return String(a)", "NaN"},
		{"negZero", "var a = 0; a += -0; return String(Object.is(-0, a))", "false"},
		{"nanTarget", "var a = NaN; a *= 2; return String(a)", "NaN"},
		// The target is read before the right-hand side runs: a
		// right-hand side that reassigns the target must not affect
		// the value being added to.
		{"rhsMutatesTarget", "var a = 10; a += (a = 100); return String(a)", "110"},
		{"rhsCallMutatesTarget", `var a = 10;
			function f(){ a = 100; return 5; }
			a += f(); return String(a)`, "15"},
		{"valueOfOrder", `var log = '';
			var a = { valueOf(){ log += 'a'; return 10; } };
			var b = { valueOf(){ log += 'b'; return 1; } };
			a += b; return log + '/' + String(a)`, "ab/11"},
		{"conversionAfterRHS", `var log = '';
			function f(){ log += 'f'; return 2; }
			var a = { valueOf(){ log += 'a'; return 10; } };
			a *= f(); return log + '/' + String(a)`, "fa/20"},
		{"modStaysGeneric", "var a = 10; a %= 3; return String(a)", "1"},
		{"expStaysGeneric", "var a = 2; a **= 3; return String(a)", "8"},
		{"bitwiseStaysGeneric", "var a = 6; a &= 3; a |= 8; return String(a)", "10"},
		{"inLoopCondition", "var a = 100; var n = 0; while (a > 1) { a /= 2; n++ } return String(n)", "7"},
		// A nested compound assignment in the right-hand side must
		// not overwrite the saved target value (Sol review finding).
		{"nestedCompound", "var a = 10; var b = 1; a += (b += 2); return String(a) + '/' + String(b)", "13/3"},
		{"nestedAssignTree", "var a = 10; var b = 1; var c = 3; a += (b = c * 2 + 1); return String(a) + '/' + String(b)", "17/7"},
		{"nestedCompoundInTreeLeaf", "var a = 10; var b = 1; a += (b += 2) * 3; return String(a) + '/' + String(b)", "19/3"},
		{"nestedFunctionAccumulator", `return (function(){
				var total = 0;
				function add(v){ total += v * 2; }
				add(1); add(2); return String(total);
			})()`, "6"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString("function f(){" + tc.body + "} f();")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if v.String() != tc.want {
				t.Fatalf("got %q, want %q", v.String(), tc.want)
			}
		})
	}
}
