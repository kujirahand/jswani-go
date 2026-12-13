package jswani

import (
	"fmt"
	"testing"
)

// tmplICScripts exercise the inline cache for built-in (templated)
// objects and the string length fast path (Issue #90 round 27): every way
// an own property of a built-in object or of the global object can change
// after the cache has warmed up, and strings of every representation.
var tmplICScripts = []string{
	// Math methods and constants in a hot loop.
	`(function () {
		var s = 0;
		for (var i = 1; i < 200; i++) { s += Math.sqrt(i) + Math.pow(i, 0.5) * Math.PI - Math.floor(i / 3); }
		return s.toFixed(6);
	})()`,
	// Strings of every representation and a String object, with a getter
	// on Object.prototype.length that the own length must shadow.
	`(function () {
		var log = "";
		Object.defineProperty(Object.prototype, "length", {get: function () { log += "P"; return -1; }, configurable: true});
		function len(s) { return s.length; }
		function lenNum(s) { return s.length * 2; }
		var c = "ab"; for (var i = 0; i < 20; i++) { c = c + i; }
		var xs = ["", "abc", "日本語", "😀x", c, c + "😀", new String("wrap"), String.fromCharCode(0xD800)];
		var out = [];
		for (var k = 0; k < 3; k++) { xs.forEach(function (s) { out.push(len(s), lenNum(s)); }); }
		delete Object.prototype.length;
		return out.join() + " " + log;
	})()`,
}

func init() {
	// Each mutation runs after the cache of every reading site has warmed
	// up; the reads after it must see the change.
	muts := []string{
		`Math.sqrt = function (x) { log += "s"; return -x; };`,
		`delete Math.sqrt;`,
		`Object.defineProperty(Math, "sqrt", {get: function () { log += "g"; return function () { return 42; }; }, configurable: true});`,
		`Object.defineProperty(Math, "sqrt", {value: function () { return 7; }, writable: false});`,
		`Object.assign(Math, {sqrt: function () { return 9; }});`,
		`Reflect.set(Math, "sqrt", function () { return 11; });`,
		`Object.freeze(Math); Math.sqrt = function () { return 13; };`,
		`Object.setPrototypeOf(Math, {sqrt: function () { return 15; }}); delete Math.sqrt;`,
		`JSON.stringify = function () { return "J"; };`,
		`Object.keys = function () { return ["K"]; };`,
		`gv = 2;`,
		`globalThis.gv = 3;`,
		`var gv = 4;`,
		`delete globalThis.gv;`,
		`Object.defineProperty(globalThis, "gv", {get: function () { log += "G"; return 5; }, configurable: true});`,
		`eval("var gv = 6");`,
	}
	for _, m := range muts {
		tmplICScripts = append(tmplICScripts, fmt.Sprintf(`
		var log = "";
		globalThis.gv = 1; // configurable, unlike a var
		function readAll() {
			var r = [];
			try { r.push(Math.sqrt(16)); } catch (e) { r.push(e.name); }
			try { r.push(typeof Math.sqrt); } catch (e) { r.push(e.name); }
			try { r.push(JSON.stringify({a: 1})); } catch (e) { r.push(e.name); }
			try { r.push(Object.keys({b: 1}).join()); } catch (e) { r.push(e.name); }
			r.push(globalThis.gv, this.gv);
			return r.join("|");
		}
		var out = [];
		for (var i = 0; i < 4; i++) { out.push(readAll()); }
		%s
		for (var i = 0; i < 4; i++) { out.push(readAll()); }
		out.join("\n") + "\n" + log;`, m))
	}
}

func tmplICRun(t *testing.T, src string, on bool) string {
	t.Helper()
	defer func(a, b bool) { enableTmplIC, enableStringLengthFast = a, b }(enableTmplIC, enableStringLengthFast)
	enableTmplIC, enableStringLengthFast = on, on
	return regOpsRun(t, src, true)
}

// Every script must give the same result with and without the built-in
// object cache and the string length fast path.
func TestTmplICDifferential(t *testing.T) {
	for i, src := range tmplICScripts {
		off, on := tmplICRun(t, src, false), tmplICRun(t, src, true)
		if off != on {
			line, a, b := firstDiffLine(off, on)
			t.Errorf("script %d differs at line %d:\noff: %s\non:  %s\nscript:\n%s", i, line, a, b, src)
		}
	}
}

// A Program is shared between Runtimes: an entry recorded for the Math of
// one Runtime must never serve another, even when both have made the same
// number of changes (and so have the same propGen).
func TestTmplICSharedProgram(t *testing.T) {
	p, err := Compile("shared.js", `
		var s = 0;
		for (var i = 0; i < 10; i++) { s += Math.sqrt(16); }
		s;`, false)
	if err != nil {
		t.Fatal(err)
	}
	r1, r2 := New(), New()
	if _, err := r1.RunString(`Math.sqrt = function () { return 4; };`); err != nil {
		t.Fatal(err)
	}
	if _, err := r2.RunString(`Math.sqrt = function () { return 1; };`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		r    *Runtime
		want int64
	}{{r1, 40}, {r2, 10}, {r1, 40}} {
		if v, err := c.r.RunProgram(p); err != nil || v.ToInteger() != c.want {
			t.Fatalf("got %v, %v; want %d", v, err, c.want)
		}
	}
}

// The cache of a warm Math.sqrt call site holds Math at its current
// propGen, so the reads after the first one are hits.
func TestTmplICRecorded(t *testing.T) {
	p, err := Compile("rec.js", `for (var i = 0, s = 0; i < 5; i++) { s += Math.sqrt(i) + Math.PI; }`, false)
	if err != nil {
		t.Fatal(err)
	}
	r := New()
	if _, err := r.RunProgram(p); err != nil {
		t.Fatal(err)
	}
	math := templatedOf(r.Get("Math").ToObject(r))
	found := 0
	for _, ins := range p.code {
		var ic *propIC
		if g, ok := ins.(*getPropCallee); ok {
			ic = &g.propIC
		} else if g, ok := ins.(*getProp); ok {
			ic = &g.propIC
		} else {
			continue
		}
		e := ic.tcache.Load()
		if e == nil || e.obj != math || e.gen != math.propGen {
			t.Fatalf("%s: entry %+v does not hold Math at propGen %d", ic.name, e, math.propGen)
		}
		found++
	}
	if found != 2 {
		t.Fatalf("found %d Math reads, want 2", found)
	}
}
