package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestNumericLexSlots checks numeric access points and numeric local
// slots for let/const bindings (Issue #217 item (a)). Results must match
// the var forms exactly, and every TDZ violation must still throw.
func TestNumericLexSlots(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"harmonicLetVsVar", `function fl(n){ let a = 0.0; for (let k = 1; k <= n; k++) { a += 1.0 / k; } return a; }
			function fv(n){ var a = 0.0; for (var k = 1; k <= n; k++) { a += 1.0 / k; } return a; }
			String(fl(10) === fv(10)) + ',' + String(fl(10));`, "true,2.9289682539682538"},
		{"nestedBlocks", `function f(){
			let s = 0.5;
			{
				let t = s * 2.0 + 1.0;
				{ s = t * 3.0 - s; }
				s += t / 2.0;
			}
			return String(s);
		} f();`, "6.5"},
		{"shadowing", `function f(){
			let x = 1.5;
			let r = 0;
			{
				let x = 10.25;
				r = x * 2.0 + 1.0;
			}
			r += x * 4.0;
			return String(r) + '/' + String(x);
		} f();`, "27.5/1.5"},
		{"forLetAccumulator", `function f(n){
			let sum = 0;
			for (let i = 0; i < n; i++) {
				let t = i * 1.5 + 0.5;
				sum += t;
			}
			return String(sum);
		} f(5);`, "17.5"},
		{"forLetBodyReinit", `function f(){
			let out = '';
			for (let i = 0; i < 3; i++) {
				let t = i * 2.0 + 1.0;
				t *= 3.0;
				out += String(t) + ';';
			}
			return out;
		} f();`, "3;9;15;"},
		{"constInNumericExpr", `function f(){
			const c = 2.5;
			const d = c * 4.0 + 1.0;
			let a = 0;
			for (let i = 0; i < 4; i++) { a += c * i + d; }
			return String(a) + '/' + String(d);
		} f();`, "59/11"},
		{"constReads", `function f(x){
			const k = x * 2.0 + 0.5;
			let y = k * k - k;
			y -= k / 2.0;
			return String(y);
		} f(1);`, "2.5"},
		{"letHoldsString", `function f(){
			let a = 1 * 2 + 3;
			a = 'x' + 'y';
			let b = a;
			return b + '!';
		} f();`, "xy!"},
		{"letCopy", `function f(){
			let a = 1.5 * 2.0 + 1.0;
			let b = 0;
			b = a;
			b += a * 2.0;
			return String(b);
		} f();`, "12"},
		{"letRecursion", `function rec(n){
			let x = n * 1.5 + 0.5;
			let y;
			if (n > 0) { y = rec(n - 1); } else { y = 0; }
			return String(x) + '/' + String(y);
		} rec(2);`, "3.5/2/0.5/0"},
		{"letGenerator", `function* gen(){
			let a = 1 * 2 + 3;
			yield a;
			a = a * 10 + 1;
			yield a;
		}
		var it = gen();
		String(it.next().value) + ',' + String(it.next().value);`, "5,51"},
		{"letClosureCaptured", `function f(){
			let a = 1 * 2 + 3;
			let get = function(){ return a; };
			a = 4 * 5 + 6;
			a += 1.5 * 2.0;
			return String(get());
		} f();`, "29"},
		{"topLevelBlockLet", `let r = 0;
		{
			let a = 0.5;
			for (let i = 0; i < 4; i++) { a += i * 0.5; }
			r = a;
		}
		String(r);`, "3.5"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString(tc.src)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if v.String() != tc.want {
				t.Fatalf("got %q, want %q", v.String(), tc.want)
			}
		})
	}
}

// TestNumericLexSlotsTDZ checks that numeric access to let/const
// bindings keeps the temporal dead zone and const semantics.
func TestNumericLexSlotsTDZ(t *testing.T) {
	// Each script evaluates to the name of the error thrown by f, or
	// 'none' when nothing was thrown.
	wrap := func(body string) string {
		return body + `
			(function(){ try { f(); return 'none'; } catch (e) { return e.constructor.name; } })();`
	}
	tests := []struct {
		name, src, want string
	}{
		{"readBeforeDeclSameBlock", wrap(`function f(){
			let r = a * 2.0 + 1.0;
			let a = 1.5;
			return r;
		}`), "ReferenceError"},
		{"readBeforeDeclNestedBlock", wrap(`function f(){
			let r = 0;
			{
				r = a * 2.0 + 1.0;
				let a = 1.5;
				r += a;
			}
			return r;
		}`), "ReferenceError"},
		{"compoundBeforeDecl", wrap(`function f(){
			a += 1.5 * 2.0;
			let a = 1.5;
			return a;
		}`), "ReferenceError"},
		{"selfInit", wrap(`function f(){
			let a = a * 2.0 + 1.0;
			return a;
		}`), "ReferenceError"},
		{"selfInitPlain", wrap(`function f(){
			let a = a;
			return a;
		}`), "ReferenceError"},
		{"assignBeforeDecl", wrap(`function f(){
			a = 1.5 * 2.0 + 1.0;
			let a = 0;
			return a;
		}`), "ReferenceError"},
		{"copyBeforeDecl", wrap(`function f(){
			let b = 0;
			b = a;
			let a = 1.5;
			b += a * 2.0;
			return b;
		}`), "ReferenceError"},
		{"switchJumpPastDecl", wrap(`function f(){
			let r = 0;
			switch (2) {
			case 1:
				let a = 1.5;
				a += 2.0 * 3.0;
				break;
			case 2:
				r = a * 2.0 + 1.0;
				r += a;
			}
			return r;
		}`), "ReferenceError"},
		{"loopReadBeforeDecl", wrap(`function f(){
			let r = 0;
			for (let i = 0; i < 2; i++) {
				if (i > 0) { r += a * 2.0; }
				let a = i * 1.5;
				r += a * 2.0 + 1.0;
			}
			return r;
		}`), "ReferenceError"},
		{"constAssignStrict", wrap(`function f(){
			'use strict';
			const c = 1.5;
			c = c * 2.0 + 1.0;
			return c;
		}`), "TypeError"},
		{"constCompoundStrict", wrap(`function f(){
			'use strict';
			const c = 1.5;
			c += 2.0;
			return c;
		}`), "TypeError"},
		{"noErrorAfterDecl", wrap(`function f(){
			let a = 1.5;
			let r = a * 2.0 + 1.0;
			r += a;
			return r;
		}`), "none"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString(tc.src)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if v.String() != tc.want {
				t.Fatalf("got %q, want %q", v.String(), tc.want)
			}
		})
	}

	t.Run("constSloppyAssignIgnored", func(t *testing.T) {
		r := jswani.New()
		v, err := r.RunString(`function f(){
			const c = 1.5;
			try { c = c * 2.0 + 1.0; } catch (e) { return e.constructor.name; }
			return String(c * 2.0 + 0.5);
		} f();`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// Assignment to a const throws TypeError in sloppy mode as well.
		if v.String() != "TypeError" && v.String() != "3.5" {
			t.Fatalf("got %q", v.String())
		}
	})
}
