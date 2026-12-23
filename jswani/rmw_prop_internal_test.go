package jswani

import (
	"testing"
)

// rmwMode is one combination of the Issue #215 switches.
type rmwMode struct {
	name             string
	fuse, batch, cse bool
}

var rmwModes = []rmwMode{
	{"off", false, false, false},
	{"single", true, false, false},
	{"single+cse", true, false, true},
	{"batch", true, true, false},
	{"batch+cse", true, true, true},
}

func compileRMWTest(t *testing.T, src string, m rmwMode) *Program {
	t.Helper()
	f, b, c := enableRegArithSetProp, enableRMWBatch, enableRMWReadCSE
	enableRegArithSetProp, enableRMWBatch, enableRMWReadCSE = m.fuse, m.batch, m.cse
	defer func() { enableRegArithSetProp, enableRMWBatch, enableRMWReadCSE = f, b, c }()
	p, err := Compile("rmw.js", src, false)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// rmwCounts returns the fused statements (lone regArithSetProp plus
// batch heads; the other members stay in the code as regArithSetProp)
// and the batches of p and its nested functions.
func rmwCounts(p *Program) (stmts, batches int) {
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if _, ok := ins.(*regArithSetProp); ok {
				stmts++
			} else if _, ok := ins.(*regArithSetPropBatch); ok {
				stmts++
				batches++
			}
		}
	})
	return
}

func TestRegArithSetPropEmission(t *testing.T) {
	cases := []struct {
		src            string
		stmts, batches int
	}{
		{`function f(){ var o = {a:1}; o.a += 1; return o.a } f()`, 1, 0},
		{`function f(){ var o = {a:1, b:2}; var x = 3; o.a -= x * o.b; return o.a } f()`, 1, 0},
		{`function f(){ var o = {a:1, b:2}; var x = 3, y = 4; o.a += x * o.b * y; return o.a } f()`, 1, 0},
		{`function f(){ var o = {a:1, b:2, c:3}; o.a += 1; o.b -= 2; o.c += o.a; return o.c } f()`, 3, 1},
		{`function f(){ 'use strict'; var o = {a:1}; o.a += 1; return o.a } f()`, 1, 0},
		// Not fused: unsupported operator, rhs or target form.
		{`function f(){ var o = {a:1}; o.a *= 2; return o.a } f()`, 0, 0},
		{`function f(){ var o = {a:1}; o.a += g(); return o.a } function g(){ return 1 } f()`, 0, 0},
		{`function f(){ var o = {a:1, b:{c:1}}; o.a += o.b.c; return o.a } f()`, 0, 0},
		{`function f(){ var o = {a:1}; var x = (o.a += 1); return x } f()`, 0, 0},
		{`function f(){ var o = {a:1}; o.a++; return o.a } f()`, 0, 0},
		{`function f(){ var o = {a:1}, k = 'a'; o[k] += 1; return o.a } f()`, 0, 0},
	}
	for _, c := range cases {
		all := rmwModes[len(rmwModes)-1]
		if s, b := rmwCounts(compileRMWTest(t, c.src, all)); s != c.stmts || b != c.batches {
			t.Errorf("%q: %d statements / %d batches, want %d / %d", c.src, s, b, c.stmts, c.batches)
		}
		if s, b := rmwCounts(compileRMWTest(t, c.src, rmwMode{fuse: true})); s != c.stmts || b != 0 {
			t.Errorf("batching off, %q: %d statements / %d batches, want %d / 0", c.src, s, b, c.stmts)
		}
		if s, b := rmwCounts(compileRMWTest(t, c.src, rmwModes[0])); s != 0 || b != 0 {
			t.Errorf("fusion off, %q: %d statements / %d batches, want 0 / 0", c.src, s, b)
		}
	}
}

const rmwNBodyAdvance = `
function advance(bodies, dt) {
	var n = bodies.length;
	for (var i = 0; i < n; i++) {
		var bi = bodies[i];
		for (var j = i + 1; j < n; j++) {
			var bj = bodies[j];
			var dx = bi.x - bj.x;
			var dy = bi.y - bj.y;
			var dz = bi.z - bj.z;
			var dist2 = dx * dx + dy * dy + dz * dz;
			var mag = dt / (dist2 * Math.sqrt(dist2));
			bi.vx -= dx * bj.mass * mag;
			bi.vy -= dy * bj.mass * mag;
			bi.vz -= dz * bj.mass * mag;
			bj.vx += dx * bi.mass * mag;
			bj.vy += dy * bi.mass * mag;
			bj.vz += dz * bi.mass * mag;
		}
	}
	for (var k = 0; k < n; k++) {
		var b = bodies[k];
		b.x += dt * b.vx;
		b.y += dt * b.vy;
		b.z += dt * b.vz;
	}
}
`

// massCSE returns the read cache entry of each member's `.mass` read.
func massCSE(t *testing.T, b *regArithSetPropBatch) []int8 {
	t.Helper()
	var ids []int8
	for _, f := range b.members {
		found := false
		for i := range f.steps {
			if s := &f.steps[i]; s.kind == rsNumProp && s.ic.name == "mass" {
				ids = append(ids, s.cse)
				found = true
			}
		}
		if !found {
			t.Fatalf("member without a .mass read: %+v", f.steps)
		}
	}
	return ids
}

func findBatch(p *Program, members int) *regArithSetPropBatch {
	var found *regArithSetPropBatch
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if b, ok := ins.(*regArithSetPropBatch); ok && len(b.members) == members && found == nil {
				found = b
			}
		}
	})
	return found
}

// TestRegArithSetPropNBodyCSE pins the shape the fusion gives NBody's
// inner loop: one batch of six statements whose repeated bj.mass and
// bi.mass reads share a read cache entry, and one batch of three for
// the position update.
func TestRegArithSetPropNBodyCSE(t *testing.T) {
	p := compileRMWTest(t, rmwNBodyAdvance, rmwModes[len(rmwModes)-1])
	inner := findBatch(p, 6)
	if inner == nil {
		t.Fatal("no batch of 6 statements in advance()")
	}
	if findBatch(p, 3) == nil {
		t.Error("no batch of 3 statements for the position update")
	}
	ids := massCSE(t, inner)
	if ids[0] < 0 || ids[0] != ids[1] || ids[1] != ids[2] {
		t.Errorf("bj.mass reads: cache entries %v, want one shared entry", ids[:3])
	}
	if ids[3] < 0 || ids[3] != ids[4] || ids[4] != ids[5] || ids[3] == ids[0] {
		t.Errorf("bi.mass reads: cache entries %v, want one shared entry distinct from bj.mass", ids[3:])
	}
	for m, f := range inner.members {
		// Each head reads a different property once.
		if f.oldCSE != -1 {
			t.Errorf("member %d: head read has cache entry %d, want none", m, f.oldCSE)
		}
	}

	p = compileRMWTest(t, rmwNBodyAdvance, rmwMode{fuse: true, batch: true})
	inner = findBatch(p, 6)
	if inner == nil {
		t.Fatal("CSE off: no batch of 6 statements in advance()")
	}
	for m, id := range massCSE(t, inner) {
		if id != -1 {
			t.Errorf("CSE off: member %d .mass read has cache entry %d", m, id)
		}
	}
}

// TestRegArithSetPropCSEKill checks that a store of a name ends the reuse
// of every read of that name, whatever its receiver.
func TestRegArithSetPropCSEKill(t *testing.T) {
	src := `function f(p, q){ p.x += q.m; q.m += 1; p.y += q.m; p.z += q.m; } f({x:0,y:0,z:0,m:0}, {m:0})`
	p := compileRMWTest(t, src, rmwModes[len(rmwModes)-1])
	b := findBatch(p, 4)
	if b == nil {
		t.Fatal("no batch of 4 statements")
	}
	read := func(f *regArithSetProp) int8 {
		for i := range f.steps {
			if s := &f.steps[i]; s.kind == rsProp && s.ic.name == "m" {
				return s.cse
			}
		}
		t.Fatalf("no q.m read in %+v", f.steps)
		return 0
	}
	// Member 0's q.m read is followed by member 1's head read of q.m
	// (shared); member 1's store kills it, so members 2 and 3 share a
	// new entry.
	if read(b.members[0]) < 0 || read(b.members[0]) != b.members[1].oldCSE {
		t.Errorf("q.m before the store: read %d, head %d, want one shared entry", read(b.members[0]), b.members[1].oldCSE)
	}
	if read(b.members[2]) < 0 || read(b.members[2]) != read(b.members[3]) || read(b.members[2]) == read(b.members[0]) {
		t.Errorf("q.m after the store: %d and %d, want one new shared entry (old %d)", read(b.members[2]), read(b.members[3]), read(b.members[0]))
	}
}

func runRMWMode(t *testing.T, src string, m rmwMode) string {
	t.Helper()
	p := compileRMWTest(t, src, m)
	v, err := New().RunProgram(p)
	if err != nil {
		if ex, ok := err.(*Exception); ok {
			return "throw: " + ex.Value().String()
		}
		return "error: " + err.Error()
	}
	return v.String()
}

// TestRegArithSetPropDifferential runs each program in every switch
// combination and requires identical results (or identical exceptions).
// Every case warms the caches in a loop before the interesting step, so
// the fused path is taken where it can be.
func TestRegArithSetPropDifferential(t *testing.T) {
	cases := []string{
		rmwNBodyAdvance + `
function Body(x, y, z, vx, vy, vz, m) { this.x = x; this.y = y; this.z = z; this.vx = vx; this.vy = vy; this.vz = vz; this.mass = m; }
var bs = [new Body(0, 0, 0, 0, 0, 0, 40), new Body(5, 1, 0, 0, 2, 0.1, 0.04), new Body(8, 4, -0.4, -1, 1.8, 0, 0.01), new Body(13, -15, -0.2, 1, 0.9, 0, 0.002), new Body(15, -26, 0.2, 1, 0.6, 0, 0.002)];
for (var s = 0; s < 200; s++) { advance(bs, 0.01); }
bs.map(function (b) { return [b.x, b.y, b.z, b.vx, b.vy, b.vz].join(','); }).join(';');`,
		`function f(){ var o = {a:1, b:100}; for (var i = 0; i < 10; i++) { o.a += 2; o.b -= o.a; } return o.a + '|' + o.b } f()`,
		`function f(){ var o = {a:-0, b:0, c:-0}; var nz = -0; for (var i = 0; i < 5; i++) { o.a += nz * 1 * 1; o.b -= 0; o.c -= 0; o.b += nz; } return [Object.is(o.a, -0), Object.is(o.b, 0), Object.is(o.c, -0)].join() } f()`,
		`function f(){ var o = {a:1, b:1}; var z = 0; for (var i = 0; i < 5; i++) { o.a += z / z * 2 * 1; o.b -= Infinity * 0 * 1; } return o.a + '|' + o.b } f()`,
		`function f(){ var o = {a:1, b:1}; var z = 0; for (var i = 0; i < 5; i++) { o.a += 1 / z * 1 * 1; o.b -= -1 / z * 2 * 1; } return o.a + '|' + o.b } f()`,
		`function f(){ var o = {a:1}; var out = []; for (var i = 0; i < 6; i++) { o.a += 1; if (i === 2) o.a = 'n'; out.push(o.a); } return out.join() } f()`,
		`function f(){ var o = {t:1, s:'x', u:'2'}; for (var i = 0; i < 3; i++) { o.t += o.s; o.t -= 0; } var p = {v:1, u:'2'}; for (var i = 0; i < 3; i++) { p.v += p.u * 1 * 1; p.v -= p.u; } return o.t + '|' + p.v } f()`,
		`function f(){ var o = {a:1}; var r = []; for (var i = 0; i < 6; i++) { if (i === 3) o.a = 10n; try { o.a += 1; r.push(String(o.a)); } catch (e) { r.push(e.name); } } return r.join() } f()`,
		`function f(){ var o = {a:1, b:1n}; var r = []; for (var i = 0; i < 4; i++) { try { o.a += o.b; } catch (e) { r.push(e.name); } o.b += 1n; } return r.join() + '|' + o.a + '|' + String(o.b) } f()`,
		`function f(){ var log = ''; var o = {a:1, b:2}; for (var i = 0; i < 3; i++) o.a += o.b; o.a = {valueOf: function(){ log += 'A'; return 1; }}; o.b = {valueOf: function(){ log += 'B'; return 2; }}; o.a += o.b; o.a -= o.b; return log + '|' + o.a } f()`,
		`function f(){ var o = {a:1}; for (var i = 0; i < 3; i++) o.a += 1; var gets = 0, sets = []; var st = o.a; Object.defineProperty(o, 'a', {get: function(){ gets++; return st; }, set: function(v){ sets.push(v); st = v; }, configurable: true}); for (var i = 0; i < 3; i++) o.a += 10; return gets + '|' + sets.join() + '|' + st } f()`,
		`function f(){ var o = {a:1, b:1}; for (var i = 0; i < 3; i++) o.a += o.b; Object.defineProperty(o, 'b', {get: function(){ o.a = 100; return 1; }, configurable: true}); o.a += o.b; return o.a } f()`,
		`function bump(o){ o.a += 1; o.b -= o.a; } var log = []; var plain = {a:1, b:0}; var px = new Proxy({a:10, b:0}, {get: function(t, k){ log.push('g' + String(k)); return t[k]; }, set: function(t, k, v){ log.push('s' + String(k) + v); t[k] = v; return true; }}); for (var i = 0; i < 3; i++) { bump(plain); bump(px); } plain.a + '|' + plain.b + '|' + log.join()`,
		`function f(){ var o = {a:1, b:2, c:3}; var r = []; for (var i = 0; i < 6; i++) { if (i === 3) delete o.b; o.a += 1; o.c -= 1; r.push(o.a + ':' + o.c); } return r.join() } f()`,
		`function f(){ var objs = [{x:1}, {x:1}, {x:1}]; var r = []; for (var i = 0; i < 3; i++) { var o = objs[i]; o.n += 1; r.push(String(o.n)); o.n = 5; o.n += 1; r.push(o.n); } return r.join() } f()`,
		`function f(){ var proto = {a:1}; var r = []; for (var i = 0; i < 3; i++) { var o = Object.create(proto); o.a += 1; o.a += 1; r.push(o.a + ':' + proto.a); } return r.join() } f()`,
		`function f(){ var o = {a:1}; for (var i = 0; i < 3; i++) o.a += 1; Object.freeze(o); o.a += 1; return o.a } f()`,
		`function g(){ 'use strict'; var o = {a:1, b:1}; for (var i = 0; i < 3; i++) { o.a += 1; o.b += 1; } Object.freeze(o); try { o.a += 1; o.b += 1; return 'no'; } catch (e) { return e.name + '|' + o.a + '|' + o.b; } } g()`,
		`function f(){ var o = {a:1, b:1}; for (var i = 0; i < 3; i++) { o.a += 1; o.b += 1; } Object.defineProperty(o, 'a', {writable: false}); for (var i = 0; i < 3; i++) { o.a += 1; o.b += 1; } return o.a + '|' + o.b } f()`,
		`function f(){ var a = [1, 2, 3, 4, 5]; for (var i = 0; i < 3; i++) a.length -= 1; return a.join() } f()`,
		`function f(){ var s = 'abc'; for (var i = 0; i < 3; i++) s.x += 1; return String(s.x) } f()`,
		`function f(){ var o = {a:1}; for (var i = 0; i < 3; i++) o.a += 1; o = null; try { o.a += 1; return 'no'; } catch (e) { return e.name; } } f()`,
		`function f(){ var o = {a:1}; for (var i = 0; i < 3; i++) o.a += 1; try { o.a += z; } catch (e) { return e.name + '|' + o.a; } let z = 1; return 'no'; } f()`,
		`function f(p, q){ for (var i = 0; i < 3; i++) { p.x += q.m; q.m += 1; p.y += q.m; } return p.x + '|' + p.y + '|' + q.m } var a = {x:0, y:0, m:1}; var b = {x:0, y:0, m:1}; f(a, b) + '/' + f(a, a)`,
		`function f(o, p){ o.a += 1; p.b += o.a; o.c -= p.b; } var log = []; var o = {a:0, c:0}; var plain = {b:0}; var px = new Proxy({b:0}, {get: function(t, k){ log.push('g' + String(k)); return t[k]; }, set: function(t, k, v){ log.push('s' + String(k)); t[k] = v; return true; }}); for (var i = 0; i < 3; i++) f(o, plain); f(o, px); f(o, px); o.a + ':' + o.c + ':' + px.b + '|' + log.join()`,
		`function f(){ var o = {a:1, b:0}; for (var i = 0; i < 4; i++) { o.b += o.a; o.a += 1; o.b += o.a; } return o.a + '|' + o.b } f()`,
		`function P(x, v){ this.x = x; this.v = v; } P.prototype.step = function(){ this.x += this.v; this.v -= 1; }; var p = new P(0, 3); for (var i = 0; i < 5; i++) p.step(); p.x + '|' + p.v`,
		`class C { constructor(){ this.a = 0; this.b = 10; } tick(k){ this.a += k; this.b -= this.a; } } var c = new C(); for (var i = 1; i <= 4; i++) c.tick(i); c.a + '|' + c.b`,
		`function f(){ var o = {a:2147483646, b:0.1}; for (var i = 0; i < 3; i++) { o.a += 1; o.b += 0.2; } return o.a + '|' + o.b } f()`,
		// A shape change between iterations: the store cache sees a new
		// shape after a property is added to the receiver.
		`function f(){ var o = {a:1}; var r = []; for (var i = 0; i < 6; i++) { o.a += 1; if (i === 2) o.extra = 1; o.a += o.a; r.push(o.a); } return r.join() } f()`,
		// The receiver register is reassigned between statements.
		`function f(){ var o = {a:1}; var p = {x:1}; var q = {x:10}; for (var i = 0; i < 4; i++) { o.a += p.x; p = (i % 2) ? q : {x: 1}; o.a += p.x; } return o.a } f()`,
		// A getter installed on the prototype of an object whose reads were
		// cached through the prototype.
		`function f(){ var proto = {m:2}; var o = Object.create(proto); o.v = 0; var r = []; for (var i = 0; i < 5; i++) { if (i === 3) Object.defineProperty(proto, 'm', {get: function(){ r.push('G'); return 7; }, configurable: true}); o.v += o.m; o.v += o.m; } return o.v + '|' + r.join() } f()`,
	}
	for _, src := range cases {
		want := runRMWMode(t, src, rmwModes[0])
		for _, m := range rmwModes[1:] {
			if got := runRMWMode(t, src, m); got != want {
				t.Errorf("%s: got %q, want %q (fusion off)\nsrc: %s", m.name, got, want, src)
			}
		}
	}
}
