package jswani

import (
	"strings"
	"testing"
)

// countSlotBinConstArgs counts the stackMathCall arguments that the
// stage 1b absorption produced (Issue #206).
func countSlotBinConstArgs(p *Program) int {
	n := 0
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if mc, ok := ins.(*stackMathCall); ok {
				for _, a := range mc.args {
					if a.kind == strArgSlotBinConst {
						n++
					}
				}
			}
		}
	})
	return n
}

const partialSumsBody = `
function partial(n) {
	var a1 = 0.0; var a2 = 0.0; var a3 = 0.0; var a4 = 0.0; var a5 = 0.0;
	var a6 = 0.0; var a7 = 0.0; var a8 = 0.0; var a9 = 0.0;
	var twothirds = 2.0 / 3.0;
	var alt = -1.0;
	var out = [];
	for (var k = 1; k <= n; k++) {
		var k2 = k * k;
		var k3 = k2 * k;
		var sk = Math.sin(k);
		var ck = Math.cos(k);
		alt = -alt;
		__INJECT__
		a1 += Math.pow(twothirds, k - 1);
		a2 += 1.0 / Math.sqrt(k);
		a3 += 1.0 / (k * (k + 1.0));
		a4 += 1.0 / (k3 * sk * sk);
		a5 += 1.0 / (k3 * ck * ck);
		a6 += 1.0 / k;
		a7 += 1.0 / k2;
		a8 += alt / (2.0 * k - 1.0);
		a9 += alt / k;
		out.push(a1);
	}
	return out.join(',');
}
partial(6);
`

// TestMathPowSlotBinConstFallback exercises the fallback branch of
// readSlotBinConst in the shape where the fusion actually fires:
// the full PartialSums body, whose `k - 1` argument is absorbed as
// strArgSlotBinConst (in a small function the same expression is a
// regBin instead, so the semantic tests in jswani/tests never reach
// the new reader). Each variant stores a non-numeric or out-of-range
// value into the induction variable's numeric slot mid-loop; the
// fused reader must decline and let the original instructions run.
// Results are compared differentially against the same source
// compiled with the Math-call fusion disabled.
func TestMathPowSlotBinConstFallback(t *testing.T) {
	variants := map[string]string{
		"plain":      ``,
		"string":     `if (k === 2) { k = '5'; }`,
		"valueOf":    `if (k === 2) { k = { valueOf: function () { return 4; } }; }`,
		"bigInt":     `if (k === 2) { try { k = 1n; Math.pow(twothirds, k - 1); } catch (e) { out.push(e.name); k = 3; } }`,
		"undefinedV": `if (k === 2) { k = undefined; }`,
		"largeInt":   `if (k === 2) { k = 9007199254740991; }`,
	}
	for name, inject := range variants {
		t.Run(name, func(t *testing.T) {
			src := strings.Replace(partialSumsBody, "__INJECT__", inject, 1)
			on := compileMathCallTest(t, src, true)
			if name == "plain" && countSlotBinConstArgs(on) == 0 {
				t.Fatal("no strArgSlotBinConst argument in the full-body shape; the fallback tests would not exercise the new reader")
			}
			off := compileMathCallTest(t, src, false)
			run := func(p *Program) string {
				r := New()
				v, err := r.RunProgram(p)
				if err != nil {
					return "ERR:" + err.Error()
				}
				return v.String()
			}
			gotOn, gotOff := run(on), run(off)
			if gotOn != gotOff {
				t.Fatalf("fusion on/off mismatch:\n on: %s\noff: %s\nsrc: %s", gotOn, gotOff, src)
			}
		})
	}
}
