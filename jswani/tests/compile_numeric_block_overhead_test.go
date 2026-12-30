package tests

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// Issue #121: the numeric block pass (fuseNumericBlocks / buildNumericBlock)
// used to allocate a numericBlock, a register map and the input/op slices
// for every candidate instruction, even for candidates that were rejected.
// Rejected candidates now run a type-only pre-scan and keep their scratch
// state on the stack, so the rejection path allocates nothing. The tests
// below pin that with fixed AllocsPerRun limits on Compile, and check that
// the blocks that are still formed compute the same results.

// overheadFunctions is the number of generated functions per script. Each
// one contributes at least one rejected numeric block candidate.
const overheadFunctions = 24

// nonNumericScript is dominated by string and object work. Its candidates
// are constant loads (loadVal) that are not followed by _toNum.
func nonNumericScript() string {
	var sb strings.Builder
	sb.WriteString(`var o = {name: "a", tag: "b"}; var out = [];` + "\n")
	for i := range overheadFunctions {
		fmt.Fprintf(&sb, `function s%d(o) { var parts = []; parts.push(o.name + "-" + o.tag); parts.push("k%d"); return parts.join("/"); }`+"\n", i, i)
		fmt.Fprintf(&sb, "out.push(s%d(o));\n", i)
	}
	sb.WriteString(`out.join(",");`)
	return sb.String()
}

// smallNumericScript contains only short numeric expressions whose result
// is boxed for a return. Boxing-only exits are never turned into blocks, so
// every candidate here is rejected, after scanning loads and operators.
func smallNumericScript() string {
	var sb strings.Builder
	sb.WriteString("var sum = 0;\n")
	for i := range overheadFunctions {
		fmt.Fprintf(&sb, "function b%d(x, y) { return x * y + %d; }\n", i, i)
		fmt.Fprintf(&sb, "sum += b%d(2, 3);\n", i)
	}
	sb.WriteString("sum;")
	return sb.String()
}

// Allocation limits for Compile of the two scripts above.
//
// The *Before values are AllocsPerRun measured with the pre-#121
// implementation (main baf6ec2) on 2026-12-31 in this VM: nonNumeric 4529,
// smallNumeric 2836. With the fix they drop to 4454 and 2571. The limits are
// derived from the before values so the
// intent stays explicit: the old rejection path allocated at least one
// numericBlock for every rejected candidate (plus, on longer scans, the
// register map storage and the input/op slices), and each generated
// function has at least one rejected candidate, so the new implementation
// is expected to be at least overheadFunctions allocations below the old
// value. The limit takes only half of that guaranteed saving, which keeps
// it clearly below the old value while leaving the other half as headroom
// for unrelated allocation noise in the parser and compiler.
const (
	nonNumericCompileAllocsBefore   = 4529 // measured on baf6ec2, 2026-12-31
	smallNumericCompileAllocsBefore = 2836 // measured on baf6ec2, 2026-12-31

	rejectedCandidateSavingMin = overheadFunctions

	nonNumericCompileAllocsLimit   = nonNumericCompileAllocsBefore - rejectedCandidateSavingMin/2
	smallNumericCompileAllocsLimit = smallNumericCompileAllocsBefore - rejectedCandidateSavingMin/2
)

func compileAllocs(t *testing.T, name, src string) float64 {
	t.Helper()
	if _, err := jswani.Compile(name, src, false); err != nil {
		t.Fatalf("compile %s: %v", name, err)
	}
	return testing.AllocsPerRun(20, func() {
		if _, err := jswani.Compile(name, src, false); err != nil {
			t.Fatal(err)
		}
	})
}

func TestCompileNumericBlockOverheadAllocs(t *testing.T) {
	for _, tc := range []struct {
		name  string
		src   string
		limit float64
	}{
		{"nonNumeric", nonNumericScript(), nonNumericCompileAllocsLimit},
		{"smallNumeric", smallNumericScript(), smallNumericCompileAllocsLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := compileAllocs(t, tc.name+".js", tc.src)
			t.Logf("Compile allocs/run = %.0f (limit %.0f)", got, tc.limit)
			if got > tc.limit {
				t.Fatalf("Compile allocates %.0f times per run, limit %.0f; the numeric block rejection path may allocate again", got, tc.limit)
			}
		})
	}
}

// TestCompileNumericBlockOverheadScripts checks that the scripts used for the
// allocation limits still run correctly. The nonNumeric result is compared in
// full, so every generated function and the call order are covered.
func TestCompileNumericBlockOverheadScripts(t *testing.T) {
	v, err := jswani.New().RunString(nonNumericScript())
	if err != nil {
		t.Fatal(err)
	}
	parts := make([]string, overheadFunctions)
	for i := range parts {
		parts[i] = fmt.Sprintf("a-b/k%d", i)
	}
	if got, want := v.String(), strings.Join(parts, ","); got != want {
		t.Fatalf("nonNumeric: got %q, want %q", got, want)
	}
	v, err = jswani.New().RunString(smallNumericScript())
	if err != nil {
		t.Fatal(err)
	}
	// sum of (6 + i) for i in [0, overheadFunctions).
	want := 6*overheadFunctions + overheadFunctions*(overheadFunctions-1)/2
	if v.String() != fmt.Sprint(want) {
		t.Fatalf("smallNumeric: got %q, want %d", v.String(), want)
	}
}

// TestCompileNumericBlockOverheadEquivalence runs the representative block
// shapes (stack and slot stores, compare exits, fused three-operand and
// immediate operators, merged assignment chains, folded constants) and
// checks their results, including the guard-miss paths.
func TestCompileNumericBlockOverheadEquivalence(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"stackStore", `function f(x,y){var a=x*x-y*y+x;return a} f(1.5,2.25)`, "-1.3125"},
		{"slotStore", `function f(x){var a=0;function g(){return a}a=x*x+2*x;return g()} f(3)`, "15"},
		{"compareExit", `function f(x,y){if(x*x+y*y>4)return 'out';return 'in'} f(1,1)+f(2,1)`, "inout"},
		{"compareLoop", `function f(cr,ci){var zr=0,zi=0,n=0;for(var i=0;i<50;i++){var tr=zr*zr-zi*zi+cr;var ti=2.0*zr*zi+ci;zr=tr;zi=ti;if(zr*zr+zi*zi>4.0)break;n++}return n} f(0,0)+','+f(1,1)`, "50,1"},
		{"immediateFirst", `function f(x){var a=x*x;a=40-a/2;var b=(a+2)*(a-2)/8;return [a,b].join(',')} f(6)`, "22,60"},
		{"chainMerge", `function f(y){var a=2;a=a*a+1;var b=a*y+2;a=b/2-1;return [a,b].join(',')} f(3)`, "7.5,17"},
		{"constantFold", `function f(x){var a=x*(2*3)+(10-4);return a} f(2)`, "18"},
		{"negZero", `function f(x){var a=x*1-0;return Object.is(a,-0)} f(-0)`, "true"},
		{"nan", `function f(x){var a=x*0+0/0;return String(a)} f(1)`, "NaN"},
		{"valueOfGuardMiss", `var calls=0;function f(x){var a=x*2+1;var b=a*a-1;return [a,b,calls].join(',')} [f(3),f({valueOf(){calls++;return 3}})].join('|')`, "7,48,0|7,48,1"},
		{"stringOperand", `function f(x){var a=x+1;var b=a*2+1;return [a,b].join(',')} f('2')`, "21,43"},
		{"valueContextStore", `function f(x){var a=x;var b=(a=a*a+1)+(a=a-2);return [a,b].join(',')} f(3)`, "8,18"},
		{"arguments", `function f(x){var a=x*x+2*x;return arguments[0]+a} f(3)`, "18"},
		{"longChain", `function f(x){var a=` + strings.Repeat("x*2+", 40) + `x;return a} f(1)`, "81"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, err := jswani.New().RunString(tc.src)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if v.String() != tc.want {
				t.Fatalf("got %q, want %q", v.String(), tc.want)
			}
		})
	}
}
